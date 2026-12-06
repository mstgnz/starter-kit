// Package repository is the only package that speaks SQL. It uses sqlx over the pgx
// stdlib driver and turns driver errors into domain sentinels.
package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"

	"github.com/mstgnz/starter-kit/api/internal/domain"
)

// Options is the pool and the session timeouts sent as startup parameters, so a
// connection an abandoned transaction holds is taken back by the server.
type Options struct {
	MaxOpenConns     int
	MaxIdleConns     int
	ConnMaxLifetime  time.Duration
	ConnMaxIdleTime  time.Duration
	StatementTimeout time.Duration
	IdleInTxTimeout  time.Duration
	LockTimeout      time.Duration
}

// Store holds the pool. Its methods are grouped by table in the files of this package.
type Store struct {
	db *sqlx.DB
}

// Open connects, sets the pool and pings once.
func Open(ctx context.Context, dsn string, o Options) (*Store, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	cfg.RuntimeParams["statement_timeout"] = millis(o.StatementTimeout)
	cfg.RuntimeParams["idle_in_transaction_session_timeout"] = millis(o.IdleInTxTimeout)
	cfg.RuntimeParams["lock_timeout"] = millis(o.LockTimeout)
	cfg.RuntimeParams["timezone"] = "UTC"

	db := sqlx.NewDb(stdlib.OpenDB(*cfg), "pgx")
	db.SetMaxOpenConns(o.MaxOpenConns)
	db.SetMaxIdleConns(o.MaxIdleConns)
	db.SetConnMaxLifetime(o.ConnMaxLifetime)
	db.SetConnMaxIdleTime(o.ConnMaxIdleTime)
	if err := db.PingContext(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("ping database: %w", err), db.Close())
	}
	return &Store{db: db}, nil
}

func millis(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) }

// Close closes the pool.
func (s *Store) Close() error { return s.db.Close() }

// DB is the pool as database/sql sees it, for grantz's sqlstore.
func (s *Store) DB() *sql.DB { return s.db.DB }

// Ping checks the database for readiness.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping: %w", err)
	}
	return nil
}

// SessionSettings reads the timeouts the server applied, for the boot log.
func (s *Store) SessionSettings(ctx context.Context) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range []string{"statement_timeout", "idle_in_transaction_session_timeout", "lock_timeout"} {
		var v string
		if err := s.db.GetContext(ctx, &v, "SELECT current_setting($1)", name); err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		out[name] = v
	}
	return out, nil
}

// CanCreateInPublic reports whether the connected role may create objects in schema
// public. The API refuses to boot in production when it can: it must run as <db>_app.
func (s *Store) CanCreateInPublic(ctx context.Context) (bool, error) {
	var ok bool
	err := s.db.GetContext(ctx, &ok,
		"SELECT has_schema_privilege(current_user, 'public', 'CREATE') OR has_database_privilege(current_user, current_database(), 'CREATE')")
	if err != nil {
		return false, fmt.Errorf("check create privilege: %w", err)
	}
	return ok, nil
}

// inTx runs fn in one transaction, rolling back on an error and on a panic. It is the
// only place that begins a transaction (security.md §15).
func (s *Store) inTx(ctx context.Context, fn func(tx *sqlx.Tx) error) (err error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
				panic(fmt.Sprintf("%v (rollback failed: %v)", p, rbErr))
			}
			panic(p)
		}
		if err != nil {
			if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
				err = errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
			}
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// SQLSTATE codes the repository maps.
const (
	codeUniqueViolation = "23505"
)

// mapErr turns driver errors a service branches on into domain sentinels and wraps the
// rest with what was being done.
func mapErr(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s: %w", op, domain.ErrNotFound)
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == codeUniqueViolation {
		return fmt.Errorf("%s: %w", op, domain.ErrDuplicate)
	}
	return fmt.Errorf("%s: %w", op, err)
}
