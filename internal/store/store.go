// Package store persists Cacao's data in SQLite.
//
// The schema is kept byte-compatible with the original Cacao releases: the same
// table and column names, soft-delete timestamps and configuration keys are used
// so an existing sqlite.db keeps working. The package uses database/sql directly
// instead of an ORM, and serializes writes with BEGIN IMMEDIATE transactions.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	sqlite "modernc.org/sqlite"
)

// Sentinel errors shared by the store and the HTTP layer.
var (
	ErrNotFound          = errors.New("record not found")
	ErrAmbiguousData     = errors.New("existing duplicate records require review")
	ErrUsernameTaken     = errors.New("username already taken")
	ErrNetworkExists     = errors.New("network already exists")
	ErrRegistrationOff   = errors.New("registration disabled")
	ErrRegisterTooOften  = errors.New("register too often")
	ErrCredentialsStale  = errors.New("credentials changed; authenticate again")
	ErrInvalidDeviceIP   = errors.New("invalid device ip")
	ErrDeviceIPConflict  = errors.New("device ip already in use")
	ErrDeviceOnline      = errors.New("device is online")
	ErrUnsupportedSchema = errors.New("existing database is missing required columns")
)

// Store owns a SQLite database handle.
type Store struct {
	db *sql.DB
}

// Open opens (and creates if needed) the sqlite.db inside dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}
	filename, err := filepath.Abs(filepath.Join(dir, "sqlite.db"))
	if err != nil {
		return nil, err
	}
	normalized := filepath.ToSlash(filename)
	if filepath.VolumeName(filename) != "" && !strings.HasPrefix(normalized, "/") {
		normalized = "/" + normalized
	}
	// Do not set journal_mode here: an existing database keeps the journal mode
	// chosen by its operator (the original Cacao defaults to DELETE and leaves WAL
	// opt-in). BEGIN IMMEDIATE below provides the write serialization instead.
	dsn := (&url.URL{Scheme: "file", Path: normalized}).String() + "?_pragma=busy_timeout(100)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// A single connection serializes this process. External processes are
	// protected by busy timeouts and IMMEDIATE transactions.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	// The database holds password hashes, session tokens and network secrets.
	_ = os.Chmod(filename, 0o600)
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// DB exposes the raw handle for tests only.
func (s *Store) DB() *sql.DB { return s.db }

// EnsureSchema creates the original Cacao tables for an empty database and
// validates required columns for an existing one. It never migrates or alters an
// existing database.
func (s *Store) EnsureSchema(ctx context.Context) error {
	var tables int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`).Scan(&tables); err != nil {
		return err
	}
	if tables == 0 {
		return s.withTx(ctx, func(tx *Tx) error {
			for _, statement := range schemaStatements {
				if _, err := tx.Exec(ctx, statement); err != nil {
					return err
				}
			}
			return nil
		})
	}
	for table, columns := range requiredColumns {
		rows, err := s.db.QueryContext(ctx, "PRAGMA table_info("+table+")")
		if err != nil {
			return err
		}
		found := make(map[string]bool)
		for rows.Next() {
			var (
				cid       int
				name      string
				ctype     string
				notNull   int
				dfltValue sql.NullString
				pk        int
			)
			if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err != nil {
				rows.Close()
				return err
			}
			found[name] = true
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(found) == 0 {
			return fmt.Errorf("%w: table %s is missing", ErrUnsupportedSchema, table)
		}
		for _, column := range columns {
			if !found[column] {
				return fmt.Errorf("%w: %s.%s", ErrUnsupportedSchema, table, column)
			}
		}
	}
	return nil
}

var schemaStatements = []string{
	`CREATE TABLE configs (
		id integer PRIMARY KEY AUTOINCREMENT,
		created_at datetime,
		updated_at datetime,
		deleted_at datetime,
		key text,
		value text
	)`,
	`CREATE INDEX idx_configs_deleted_at ON configs(deleted_at)`,
	`CREATE INDEX idx_configs_key ON configs(key)`,
	`CREATE TABLE users (
		id integer PRIMARY KEY AUTOINCREMENT,
		created_at datetime,
		updated_at datetime,
		deleted_at datetime,
		name text,
		password text,
		token text,
		role text,
		ip text
	)`,
	`CREATE INDEX idx_users_deleted_at ON users(deleted_at)`,
	`CREATE INDEX idx_users_name ON users(name)`,
	`CREATE TABLE nets (
		id integer PRIMARY KEY AUTOINCREMENT,
		created_at datetime,
		updated_at datetime,
		deleted_at datetime,
		user_id integer,
		name text,
		password text,
		dhcp text,
		broadcast numeric,
		lease integer
	)`,
	`CREATE INDEX idx_nets_deleted_at ON nets(deleted_at)`,
	`CREATE INDEX idx_net ON nets(user_id, name)`,
	`CREATE TABLE devices (
		rx integer,
		tx integer,
		id integer PRIMARY KEY AUTOINCREMENT,
		created_at datetime,
		updated_at datetime,
		deleted_at datetime,
		net_id integer,
		vmac text,
		ip text,
		online numeric,
		os text,
		version text,
		hostname text,
		country text,
		region text
	)`,
	`CREATE INDEX idx_devices_deleted_at ON devices(deleted_at)`,
	`CREATE TABLE routes (
		id integer PRIMARY KEY AUTOINCREMENT,
		created_at datetime,
		updated_at datetime,
		deleted_at datetime,
		net_id integer,
		dev_addr text,
		dev_mask text,
		dst_addr text,
		dst_mask text,
		next_hop text,
		priority integer
	)`,
	`CREATE INDEX idx_routes_deleted_at ON routes(deleted_at)`,
	`CREATE INDEX idx_routes_net_id ON routes(net_id)`,
}

var requiredColumns = map[string][]string{
	"configs": {"id", "created_at", "updated_at", "deleted_at", "key", "value"},
	"users":   {"id", "created_at", "updated_at", "deleted_at", "name", "password", "token", "role", "ip"},
	"nets":    {"id", "created_at", "updated_at", "deleted_at", "user_id", "name", "password", "dhcp", "broadcast", "lease"},
	"devices": {"rx", "tx", "id", "created_at", "updated_at", "deleted_at", "net_id", "vmac", "ip", "online", "os", "version", "hostname", "country", "region"},
	"routes":  {"id", "created_at", "updated_at", "deleted_at", "net_id", "dev_addr", "dev_mask", "dst_addr", "dst_mask", "next_hop", "priority"},
}

// Tx is a transaction bound to one physical SQLite connection. Callers must use
// only tx for database work inside WithTx callbacks; callbacks may be replayed on
// SQLITE_BUSY and must not perform external side effects.
type Tx struct {
	conn *sql.Conn
}

func (tx *Tx) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return tx.conn.ExecContext(ctx, query, args...)
}

func (tx *Tx) Query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return tx.conn.QueryContext(ctx, query, args...)
}

func (tx *Tx) QueryRow(ctx context.Context, query string, args ...any) *sql.Row {
	return tx.conn.QueryRowContext(ctx, query, args...)
}

// WithTx runs fn inside BEGIN IMMEDIATE, retrying only SQLITE_BUSY failures.
func (s *Store) WithTx(ctx context.Context, fn func(*Tx) error) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return s.withTx(ctx, fn)
}

func (s *Store) withTx(ctx context.Context, fn func(*Tx) error) error {
	var lastErr error
	for attempt := 0; attempt < 8; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		lastErr = s.transactionAttempt(ctx, fn)
		if !isBusy(lastErr) {
			return lastErr
		}
		delay := time.Duration(10*(1<<min(attempt, 5))) * time.Millisecond
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return fmt.Errorf("database busy after bounded retries: %w", lastErr)
}

func (s *Store) transactionAttempt(ctx context.Context, fn func(*Tx) error) (err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if _, rollbackErr := conn.ExecContext(cleanup, "ROLLBACK"); rollbackErr != nil {
			err = fmt.Errorf("transaction failed (%v); rollback failed: %w", err, rollbackErr)
			// Never return a connection with an open transaction to the pool.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	if err = fn(&Tx{conn: conn}); err != nil {
		return err
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}

func isBusy(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == 5
}

// IsUnique reports whether err is a SQLite uniqueness violation. The current
// schema has no unique indexes, so this only helps drivers with constraints.
func IsUnique(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && (sqliteErr.Code() == 2067 || sqliteErr.Code() == 1555)
}

func scanTime(value sql.NullTime) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	return value.Time
}

// timeLayout matches the format written by the original GORM-based Cacao, so a
// database can move between the two implementations without reinterpretation.
const timeLayout = "2006-01-02 15:04:05.999999999-07:00"

func databaseTime(value time.Time) string { return value.Format(timeLayout) }
