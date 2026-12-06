package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mstgnz/starter-kit/api/internal/platform/logger"
)

// WriteLog stores one kept log entry. It implements logger.Sink.
func (s *Store) WriteLog(ctx context.Context, e logger.Entry) error {
	var attrs any
	if len(e.Attrs) > 0 {
		b, err := json.Marshal(e.Attrs)
		if err != nil {
			return fmt.Errorf("encode log attrs: %w", err)
		}
		attrs = b
	}
	var reqID any
	if e.RequestID != "" {
		reqID = e.RequestID
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO system_logs (level, event, message, request_id, attrs) VALUES ($1, $2, $3, $4, $5)`,
		string(e.Level), e.Event, e.Message, reqID, attrs); err != nil {
		return mapErr("write log", err)
	}
	return nil
}

// The cleanup deletes run in batches so one run never holds a long lock; each returns the
// rows it removed and the scheduler repeats it until zero.

// DeleteExpiredRefreshTokens removes refresh tokens a day past their family's absolute
// expiry.
func (s *Store) DeleteExpiredRefreshTokens(ctx context.Context, batch int) (int64, error) {
	return s.deleteBatch(ctx, "delete expired refresh tokens",
		`DELETE FROM refresh_tokens WHERE id IN (
		   SELECT id FROM refresh_tokens WHERE absolute_expires_at < now() - interval '1 day' LIMIT $1)`, batch)
}

// DeleteExpiredActionTokens removes invite and reset tokens a day past their expiry.
func (s *Store) DeleteExpiredActionTokens(ctx context.Context, batch int) (int64, error) {
	return s.deleteBatch(ctx, "delete expired action tokens",
		`DELETE FROM action_tokens WHERE id IN (
		   SELECT id FROM action_tokens WHERE expires_at < now() - interval '1 day' LIMIT $1)`, batch)
}

// DeleteOldLogs removes kept logs older than days.
func (s *Store) DeleteOldLogs(ctx context.Context, days, batch int) (int64, error) {
	return s.deleteBatch(ctx, "delete old logs",
		`DELETE FROM system_logs WHERE id IN (
		   SELECT id FROM system_logs WHERE created_at < now() - make_interval(days => $2) LIMIT $1)`, batch, days)
}

func (s *Store) deleteBatch(ctx context.Context, op, query string, args ...any) (int64, error) {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, mapErr(op, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("%s: rows affected: %w", op, err)
	}
	return n, nil
}
