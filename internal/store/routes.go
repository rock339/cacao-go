package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// RoutesByUser returns routes of all active networks owned by a user.
func (s *Store) RoutesByUser(ctx context.Context, userID int64) ([]Route, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT routes.id, routes.created_at, routes.updated_at, routes.net_id,
		routes.dev_addr, routes.dev_mask, routes.dst_addr, routes.dst_mask, routes.next_hop, routes.priority
		FROM routes JOIN nets ON nets.id = routes.net_id AND nets.deleted_at IS NULL
		WHERE nets.user_id = ? AND routes.deleted_at IS NULL
		ORDER BY routes.net_id, routes.priority`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var routes []Route
	for rows.Next() {
		var (
			r                Route
			created, updated sql.NullTime
		)
		if err := rows.Scan(&r.ID, &created, &updated, &r.NetID, &r.DevAddr, &r.DevMask, &r.DstAddr, &r.DstMask, &r.NextHop, &r.Priority); err != nil {
			return nil, err
		}
		r.CreatedAt, r.UpdatedAt = scanTime(created), scanTime(updated)
		routes = append(routes, r)
	}
	return routes, rows.Err()
}

// RoutesByNet returns all active routes of one network ordered by priority.
func (s *Store) RoutesByNet(ctx context.Context, netID int64) ([]Route, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, created_at, updated_at, net_id, dev_addr, dev_mask,
		dst_addr, dst_mask, next_hop, priority FROM routes
		WHERE net_id = ? AND deleted_at IS NULL ORDER BY priority`, netID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var routes []Route
	for rows.Next() {
		var (
			r                Route
			created, updated sql.NullTime
		)
		if err := rows.Scan(&r.ID, &created, &updated, &r.NetID, &r.DevAddr, &r.DevMask, &r.DstAddr, &r.DstMask, &r.NextHop, &r.Priority); err != nil {
			return nil, err
		}
		r.CreatedAt, r.UpdatedAt = scanTime(created), scanTime(updated)
		routes = append(routes, r)
	}
	return routes, rows.Err()
}

// RouteByID returns one active route.
func (s *Store) RouteByID(ctx context.Context, id int64) (Route, error) {
	if id == 0 {
		return Route{}, ErrNotFound
	}
	var (
		r                Route
		created, updated sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, created_at, updated_at, net_id, dev_addr, dev_mask,
		dst_addr, dst_mask, next_hop, priority FROM routes WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&r.ID, &created, &updated, &r.NetID, &r.DevAddr, &r.DevMask, &r.DstAddr, &r.DstMask, &r.NextHop, &r.Priority)
	if errors.Is(err, sql.ErrNoRows) {
		return Route{}, ErrNotFound
	}
	r.CreatedAt, r.UpdatedAt = scanTime(created), scanTime(updated)
	return r, err
}

// CreateRoute inserts a route after verifying its network.
func (s *Store) CreateRoute(ctx context.Context, r *Route) error {
	original := *r
	err := s.WithTx(ctx, func(tx *Tx) error {
		saved := original
		var exists int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM nets WHERE id = ? AND deleted_at IS NULL`, saved.NetID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		now := time.Now()
		nowValue := databaseTime(now)
		result, err := tx.Exec(ctx, `INSERT INTO routes (created_at, updated_at, net_id, dev_addr, dev_mask,
			dst_addr, dst_mask, next_hop, priority) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			nowValue, nowValue, saved.NetID, saved.DevAddr, saved.DevMask, saved.DstAddr, saved.DstMask, saved.NextHop, saved.Priority)
		if err != nil {
			return err
		}
		saved.ID, _ = result.LastInsertId()
		saved.CreatedAt, saved.UpdatedAt = now, now
		*r = saved
		return nil
	})
	return err
}

// DeleteRoute soft-deletes a route.
func (s *Store) DeleteRoute(ctx context.Context, id int64) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		now := databaseTime(time.Now())
		result, err := tx.Exec(ctx, `UPDATE routes SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`, now, id)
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
}
