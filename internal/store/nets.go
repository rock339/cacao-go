package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Nets returns every active network.
func (s *Store) Nets(ctx context.Context) ([]Net, error) {
	return s.queryNets(ctx, `SELECT id, created_at, updated_at, user_id, name, password, dhcp, broadcast, lease
		FROM nets WHERE deleted_at IS NULL ORDER BY id`)
}

// NetsByUser returns the active networks owned by a user.
func (s *Store) NetsByUser(ctx context.Context, userID int64) ([]Net, error) {
	return s.queryNets(ctx, `SELECT id, created_at, updated_at, user_id, name, password, dhcp, broadcast, lease
		FROM nets WHERE user_id = ? AND deleted_at IS NULL ORDER BY id`, userID)
}

// NetByID returns one active network.
func (s *Store) NetByID(ctx context.Context, id int64) (Net, error) {
	if id == 0 {
		return Net{}, ErrNotFound
	}
	var (
		n                Net
		created, updated sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, created_at, updated_at, user_id, name, password, dhcp, broadcast, lease
		FROM nets WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&n.ID, &created, &updated, &n.UserID, &n.Name, &n.Password, &n.DHCP, &n.Broadcast, &n.Lease)
	if errors.Is(err, sql.ErrNoRows) {
		return Net{}, ErrNotFound
	}
	n.CreatedAt, n.UpdatedAt = scanTime(created), scanTime(updated)
	return n, err
}

// NetIDByName resolves username/network-name, rejecting duplicates.
func (s *Store) NetIDByName(ctx context.Context, username, network string) (int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT nets.id FROM nets
		JOIN users ON users.id = nets.user_id AND users.deleted_at IS NULL
		WHERE users.name = ? AND nets.name = ? AND nets.deleted_at IS NULL LIMIT 2`, username, network)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	switch len(ids) {
	case 0:
		return 0, ErrNotFound
	case 1:
		return ids[0], nil
	default:
		return 0, ErrAmbiguousData
	}
}

// CreateNet inserts a network after checking ownership and name uniqueness.
func (s *Store) CreateNet(ctx context.Context, n *Net) error {
	original := *n
	err := s.WithTx(ctx, func(tx *Tx) error {
		saved := original
		var exists int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE id = ? AND deleted_at IS NULL`, saved.UserID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		if err := checkNetworkNameTx(ctx, tx, saved.UserID, saved.Name, 0); err != nil {
			return err
		}
		now := time.Now()
		nowValue := databaseTime(now)
		result, err := tx.Exec(ctx, `INSERT INTO nets (created_at, updated_at, user_id, name, password, dhcp, broadcast, lease)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, nowValue, nowValue, saved.UserID, saved.Name, saved.Password, saved.DHCP, saved.Broadcast, saved.Lease)
		if err != nil {
			if IsUnique(err) {
				return ErrNetworkExists
			}
			return err
		}
		saved.ID, _ = result.LastInsertId()
		saved.CreatedAt, saved.UpdatedAt = now, now
		*n = saved
		return nil
	})
	return err
}

// UpdateNet updates the mutable fields of a network owned by the user.
func (s *Store) UpdateNet(ctx context.Context, n *Net) error {
	err := s.WithTx(ctx, func(tx *Tx) error {
		if err := checkNetworkNameTx(ctx, tx, n.UserID, n.Name, n.ID); err != nil {
			return err
		}
		result, err := tx.Exec(ctx, `UPDATE nets SET name = ?, password = ?, dhcp = ?, broadcast = ?, lease = ?, updated_at = ?
			WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
			n.Name, n.Password, n.DHCP, n.Broadcast, n.Lease, databaseTime(time.Now()), n.ID, n.UserID)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrNotFound
		}
		return nil
	})
	if IsUnique(err) {
		return ErrNetworkExists
	}
	return err
}

// DeleteNet soft-deletes a network, its devices and routes.
func (s *Store) DeleteNet(ctx context.Context, id, userID int64) error {
	err := s.WithTx(ctx, func(tx *Tx) error {
		now := databaseTime(time.Now())
		result, err := tx.Exec(ctx, `UPDATE nets SET deleted_at = ? WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
			now, id, userID)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `UPDATE devices SET deleted_at = ? WHERE net_id = ? AND deleted_at IS NULL`, now, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE routes SET deleted_at = ? WHERE net_id = ? AND deleted_at IS NULL`, now, id)
		return err
	})
	if err == nil {
		forgetNetDeviceSessions(id)
	}
	return err
}

func checkNetworkNameTx(ctx context.Context, tx *Tx, userID int64, name string, except int64) error {
	var count int64
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM nets WHERE user_id = ? AND name = ? AND id <> ? AND deleted_at IS NULL`,
		userID, name, except).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return ErrNetworkExists
	}
	return nil
}

func (s *Store) queryNets(ctx context.Context, query string, args ...any) ([]Net, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var nets []Net
	for rows.Next() {
		var (
			n                Net
			created, updated sql.NullTime
		)
		if err := rows.Scan(&n.ID, &created, &updated, &n.UserID, &n.Name, &n.Password, &n.DHCP, &n.Broadcast, &n.Lease); err != nil {
			return nil, err
		}
		n.CreatedAt, n.UpdatedAt = scanTime(created), scanTime(updated)
		nets = append(nets, n)
	}
	return nets, rows.Err()
}
