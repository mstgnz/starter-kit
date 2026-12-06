package middleware

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"
	"uuid"

	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/mstgnz/starter-kit/api/internal/platform/clientip"
)

// RequestID gives every request a fresh uuid v7 id, in the context and in the
// X-Request-Id response header. An incoming X-Request-Id is ignored: a client-chosen id
// could collide with another request's in the logs.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := uuid.NewV7().String()
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), keyRequestID, id)))
	})
}

// ClientIP resolves the client address once, with the one helper every caller shares.
func ClientIP(res clientip.Resolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), keyClientIP, res.IP(r))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// PanicLogger keeps a panic and its stack, then panics again for chi's Recoverer to write
// the 500. It must be mounted INSIDE Recoverer, after it in r.Use order; a test pins that
// (security.md §16).
func PanicLogger(log eventLog) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				if rec != http.ErrAbortHandler { //nolint:errorlint // the panic value is compared, as net/http does
					log.Error(r.Context(), "http.panic", "handler panicked",
						slog.String("panic", fmt.Sprint(rec)), slog.String("method", r.Method),
						slog.String("path", r.URL.Path), slog.String("stack", string(debug.Stack())))
				}
				panic(rec)
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// RequestLogger writes one line per request: method, path, status, size, duration. No
// query string, body or header is logged, so no token reaches a log.
func RequestLogger(out *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			out.LogAttrs(r.Context(), slog.LevelInfo, "request",
				slog.String("request_id", RequestIDFrom(r.Context())),
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", ww.Status()),
				slog.Int("bytes", ww.BytesWritten()),
				slog.Int64("duration_ms", time.Since(start).Milliseconds()),
				slog.String("ip", ClientIPFrom(r.Context())),
			)
		})
	}
}

// SecurityHeaders sets the headers every API response carries. The API serves JSON only,
// so its CSP allows nothing. HSTS is sent in production, where the API is reached over
// https.
func SecurityHeaders(production bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Cache-Control", "no-store")
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			if production {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}
