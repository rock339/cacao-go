package store

import (
	"context"
	"fmt"
	"time"
)

type configRow struct {
	ID    int64
	Value string
}

func getConfigTx(ctx context.Context, tx *Tx, key, fallback string) (string, error) {
	rows, err := tx.Query(ctx, `SELECT id, value FROM configs WHERE key = ? AND deleted_at IS NULL LIMIT 2`, key)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var values []configRow
	for rows.Next() {
		var row configRow
		if err := rows.Scan(&row.ID, &row.Value); err != nil {
			return "", err
		}
		values = append(values, row)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	switch len(values) {
	case 0:
		return fallback, nil
	case 1:
		return values[0].Value, nil
	default:
		return "", fmt.Errorf("%w: configuration key %q", ErrAmbiguousData, key)
	}
}

func setConfigTx(ctx context.Context, tx *Tx, key, value string) error {
	rows, err := tx.Query(ctx, `SELECT id FROM configs WHERE key = ? AND deleted_at IS NULL LIMIT 2`, key)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(ids) > 1 {
		return fmt.Errorf("%w: configuration key %q", ErrAmbiguousData, key)
	}
	now := databaseTime(time.Now())
	if len(ids) == 0 {
		_, err := tx.Exec(ctx, `INSERT INTO configs (created_at, updated_at, key, value) VALUES (?, ?, ?, ?)`, now, now, key, value)
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE configs SET value = ?, updated_at = ? WHERE id = ?`, value, now, ids[0])
	return err
}

// GetConfig returns a configuration value or fallback when the key is absent.
func (s *Store) GetConfig(ctx context.Context, key, fallback string) (string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, value FROM configs WHERE key = ? AND deleted_at IS NULL LIMIT 2`, key)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var values []configRow
	for rows.Next() {
		var row configRow
		if err := rows.Scan(&row.ID, &row.Value); err != nil {
			return "", err
		}
		values = append(values, row)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	switch len(values) {
	case 0:
		return fallback, nil
	case 1:
		return values[0].Value, nil
	default:
		return "", fmt.Errorf("%w: configuration key %q", ErrAmbiguousData, key)
	}
}

// SetConfig writes one configuration value atomically.
func (s *Store) SetConfig(ctx context.Context, key, value string) error {
	return s.WithTx(ctx, func(tx *Tx) error { return setConfigTx(ctx, tx, key, value) })
}

// SetConfigs writes several configuration values in one transaction.
func (s *Store) SetConfigs(ctx context.Context, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	return s.WithTx(ctx, func(tx *Tx) error {
		for key, value := range values {
			if err := setConfigTx(ctx, tx, key, value); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetConfigTx reads a config value inside an existing transaction.
func GetConfigTx(ctx context.Context, tx *Tx, key, fallback string) (string, error) {
	return getConfigTx(ctx, tx, key, fallback)
}

// SetConfigTx writes a config value inside an existing transaction.
func SetConfigTx(ctx context.Context, tx *Tx, key, value string) error {
	return setConfigTx(ctx, tx, key, value)
}
