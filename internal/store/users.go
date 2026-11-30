package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Users returns all active users ordered by id.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, created_at, updated_at, name, password, token, role, ip
		FROM users WHERE deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []User
	for rows.Next() {
		var (
			u                User
			created, updated sql.NullTime
		)
		if err := rows.Scan(&u.ID, &created, &updated, &u.Name, &u.Password, &u.Token, &u.Role, &u.IP); err != nil {
			return nil, err
		}
		u.CreatedAt, u.UpdatedAt = scanTime(created), scanTime(updated)
		users = append(users, u)
	}
	return users, rows.Err()
}

// FindUserByName returns exactly one active user with the given name.
func (s *Store) FindUserByName(ctx context.Context, name string) (User, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, created_at, updated_at, name, password, token, role, ip
		FROM users WHERE name = ? AND deleted_at IS NULL LIMIT 2`, name)
	if err != nil {
		return User{}, err
	}
	defer rows.Close()
	var users []User
	for rows.Next() {
		var (
			u                User
			created, updated sql.NullTime
		)
		if err := rows.Scan(&u.ID, &created, &updated, &u.Name, &u.Password, &u.Token, &u.Role, &u.IP); err != nil {
			return User{}, err
		}
		u.CreatedAt, u.UpdatedAt = scanTime(created), scanTime(updated)
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return User{}, err
	}
	switch len(users) {
	case 0:
		return User{}, ErrNotFound
	case 1:
		return users[0], nil
	default:
		return User{}, ErrAmbiguousData
	}
}

// Authenticate returns the user identified by id and token.
func (s *Store) Authenticate(ctx context.Context, id int64, token string) (User, error) {
	var (
		u                User
		created, updated sql.NullTime
	)
	err := s.db.QueryRowContext(ctx, `SELECT id, created_at, updated_at, name, password, token, role, ip
		FROM users WHERE id = ? AND token = ? AND deleted_at IS NULL`, id, token).
		Scan(&u.ID, &created, &updated, &u.Name, &u.Password, &u.Token, &u.Role, &u.IP)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.CreatedAt, u.UpdatedAt = scanTime(created), scanTime(updated)
	if !loginSessions.valid(token, time.Now()) {
		return User{}, ErrNotFound
	}
	return u, nil
}

// RegisterUser applies registration policy, uniqueness checks and default network
// creation in one IMMEDIATE transaction.
func (s *Store) RegisterUser(ctx context.Context, input User, defaultNet Net, adminCreated bool) (User, *Net, error) {
	var user User
	var network *Net
	err := s.WithTx(ctx, func(tx *Tx) error {
		user = input
		network = nil
		now := time.Now()
		nowValue := databaseTime(now)
		if !adminCreated {
			open, err := GetConfigTx(ctx, tx, "openreg", "true")
			if err != nil {
				return err
			}
			if open != "true" {
				return ErrRegistrationOff
			}
			intervalText, err := GetConfigTx(ctx, tx, "reginterval", "1440")
			if err != nil {
				return err
			}
			minutes, err := strconv.ParseUint(intervalText, 10, 32)
			if err != nil || minutes > uint64((1<<63-1)/int64(time.Minute)) {
				return fmt.Errorf("invalid register interval %q", intervalText)
			}
			var recent int64
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM users
				WHERE ip = ? AND role = ? AND deleted_at IS NULL AND created_at > ?`,
				input.IP, "normal", databaseTime(now.Add(-time.Duration(minutes)*time.Minute))).Scan(&recent); err != nil {
				return err
			}
			if recent > 0 {
				return ErrRegisterTooOften
			}
			var count int64
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE deleted_at IS NULL`).Scan(&count); err != nil {
				return err
			}
			user.Role = "normal"
			if count == 0 {
				user.Role = "admin"
			}
		} else {
			user.Role = "normal"
		}
		var duplicates int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE name = ? AND deleted_at IS NULL`, user.Name).Scan(&duplicates); err != nil {
			return err
		}
		if duplicates > 0 {
			return ErrUsernameTaken
		}
		result, err := tx.Exec(ctx, `INSERT INTO users (created_at, updated_at, name, password, token, role, ip)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, nowValue, nowValue, user.Name, user.Password, user.Token, user.Role, user.IP)
		if err != nil {
			if IsUnique(err) {
				return ErrUsernameTaken
			}
			return err
		}
		user.ID, _ = result.LastInsertId()
		user.CreatedAt, user.UpdatedAt = now, now
		if user.Role == "admin" {
			return SetConfigTx(ctx, tx, "openreg", "false")
		}
		n := defaultNet
		n.UserID = user.ID
		n.CreatedAt, n.UpdatedAt = now, now
		result, err = tx.Exec(ctx, `INSERT INTO nets (created_at, updated_at, user_id, name, password, dhcp, broadcast, lease)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, nowValue, nowValue, n.UserID, n.Name, n.Password, n.DHCP, n.Broadcast, n.Lease)
		if err != nil {
			return err
		}
		n.ID, _ = result.LastInsertId()
		network = &n
		return nil
	})
	if err != nil {
		return User{}, nil, err
	}
	s.RememberSession(user.Token)
	return user, network, nil
}

// UpdateCredentials conditionally rotates password/token so stale requests cannot
// overwrite newer credentials.
func (s *Store) UpdateCredentials(ctx context.Context, id int64, oldPassword, oldToken, newPassword, newToken, ip string) error {
	err := s.WithTx(ctx, func(tx *Tx) error {
		result, err := tx.Exec(ctx, `UPDATE users SET password = ?, token = ?, ip = ?, updated_at = ?
			WHERE id = ? AND password = ? AND token = ? AND deleted_at IS NULL`,
			newPassword, newToken, ip, databaseTime(time.Now()), id, oldPassword, oldToken)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrCredentialsStale
		}
		return nil
	})
	if err == nil {
		loginSessions.forget(oldToken)
		loginSessions.remember(newToken, time.Now())
	}
	return err
}

// TouchUser updates a user's last-active timestamp.
func (s *Store) TouchUser(ctx context.Context, id int64) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		result, err := tx.Exec(ctx, `UPDATE users SET updated_at = ? WHERE id = ? AND deleted_at IS NULL`, databaseTime(time.Now()), id)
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

// DeleteUserTree soft-deletes a user, their networks, devices and routes.
// When cutoff is non-nil, a normal user is deleted only if still older than it.
func (s *Store) DeleteUserTree(ctx context.Context, id int64, cutoff *time.Time) ([]int64, error) {
	var netIDs []int64
	var deletedToken string
	deleted := false
	err := s.WithTx(ctx, func(tx *Tx) error {
		netIDs = nil
		deletedToken = ""
		deleted = false
		var (
			role      string
			updatedAt sql.NullTime
			token     string
		)
		err := tx.QueryRow(ctx, `SELECT role, updated_at, token FROM users WHERE id = ? AND deleted_at IS NULL`, id).Scan(&role, &updatedAt, &token)
		deletedToken = token
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if cutoff != nil && (role != "normal" || !scanTime(updatedAt).Before(*cutoff)) {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT id FROM nets WHERE user_id = ? AND deleted_at IS NULL`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var netID int64
			if err := rows.Scan(&netID); err != nil {
				rows.Close()
				return err
			}
			netIDs = append(netIDs, netID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		now := databaseTime(time.Now())
		if len(netIDs) > 0 {
			for _, statement := range []string{
				`UPDATE devices SET deleted_at = ? WHERE net_id = ? AND deleted_at IS NULL`,
				`UPDATE routes SET deleted_at = ? WHERE net_id = ? AND deleted_at IS NULL`,
				`UPDATE nets SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`,
			} {
				for _, netID := range netIDs {
					if _, err := tx.Exec(ctx, statement, now, netID); err != nil {
						return err
					}
				}
			}
		}
		result, err := tx.Exec(ctx, `UPDATE users SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`, now, id)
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
		deleted = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	if deleted {
		loginSessions.forget(deletedToken)
		for _, netID := range netIDs {
			forgetNetDeviceSessions(netID)
		}
	}
	return netIDs, nil
}

// AllUserStats returns per-user aggregates in a single query.
func (s *Store) AllUserStats(ctx context.Context) (map[int64]UserStats, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id,
		(SELECT count(*) FROM nets WHERE nets.user_id = u.id AND nets.deleted_at IS NULL),
		(SELECT count(*) FROM devices JOIN nets ON nets.id = devices.net_id
			WHERE nets.user_id = u.id AND nets.deleted_at IS NULL AND devices.deleted_at IS NULL),
		(SELECT coalesce(sum(devices.rx), 0) FROM devices JOIN nets ON nets.id = devices.net_id
			WHERE nets.user_id = u.id AND nets.deleted_at IS NULL AND devices.deleted_at IS NULL),
		(SELECT coalesce(sum(devices.tx), 0) FROM devices JOIN nets ON nets.id = devices.net_id
			WHERE nets.user_id = u.id AND nets.deleted_at IS NULL AND devices.deleted_at IS NULL)
		FROM users u WHERE u.deleted_at IS NULL ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stats := make(map[int64]UserStats)
	for rows.Next() {
		var id int64
		var value UserStats
		if err := rows.Scan(&id, &value.NetNum, &value.DevNum, &value.RX, &value.TX); err != nil {
			return nil, err
		}
		stats[id] = value
	}
	return stats, rows.Err()
}

// GetUserStats aggregates active networks/devices and their traffic.
func (s *Store) GetUserStats(ctx context.Context, id int64) (UserStats, error) {
	var stats UserStats
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM nets WHERE user_id = ? AND deleted_at IS NULL),
		(SELECT count(*) FROM devices JOIN nets ON nets.id = devices.net_id
			WHERE nets.user_id = ? AND nets.deleted_at IS NULL AND devices.deleted_at IS NULL),
		(SELECT coalesce(sum(devices.rx), 0) FROM devices JOIN nets ON nets.id = devices.net_id
			WHERE nets.user_id = ? AND nets.deleted_at IS NULL AND devices.deleted_at IS NULL),
		(SELECT coalesce(sum(devices.tx), 0) FROM devices JOIN nets ON nets.id = devices.net_id
			WHERE nets.user_id = ? AND nets.deleted_at IS NULL AND devices.deleted_at IS NULL)`,
		id, id, id, id).Scan(&stats.NetNum, &stats.DevNum, &stats.RX, &stats.TX)
	return stats, err
}
