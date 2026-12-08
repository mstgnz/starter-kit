// Package config reads the environment once at boot into a typed, validated Config.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Environments the API knows. APP_ENV has no default: a deploy that forgot it must not
// boot as development.
const (
	EnvDevelopment = "development"
	EnvTest        = "test"
	EnvProduction  = "production"
)

// SMTP TLS modes.
const (
	SMTPTLSNone     = "none"
	SMTPTLSStartTLS = "starttls"
	SMTPTLSImplicit = "tls"
)

// MinLogRetentionDays is the floor for LOG_RETENTION_DAYS: kept logs, security events
// included, stay at least this many days (docs/project/charter.md §6).
const MinLogRetentionDays = 90

// DB is the connection pool and the session timeouts sent as startup parameters.
type DB struct {
	URL              string
	MaxOpenConns     int
	MaxIdleConns     int
	ConnMaxLifetime  time.Duration
	ConnMaxIdleTime  time.Duration
	StatementTimeout time.Duration
	IdleInTxTimeout  time.Duration
	LockTimeout      time.Duration
}

// JWT signs the access tokens.
type JWT struct {
	Secret   []byte
	Issuer   string
	Audience string
}

// SMTP is the mail server.
type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	TLS      string
}

// Config is everything the API reads from the environment.
type Config struct {
	Env              string
	HTTPAddr         string
	DB               DB
	JWT              JWT
	TrustedProxyHops int
	SMTP             SMTP
	PanelBaseURL     string
	LogLevel         slog.Level
	LogRetentionDays int
}

// IsProduction reports APP_ENV=production.
func (c Config) IsProduction() bool { return c.Env == EnvProduction }

// Load reads and validates the configuration. It reports every problem at once.
func Load(getenv func(string) string) (Config, error) {
	r := reader{getenv: getenv}
	c := Config{
		Env:      r.required("APP_ENV"),
		HTTPAddr: r.str("HTTP_ADDR", ":8080"),
		DB: DB{
			URL:              r.required("DATABASE_APP_URL"),
			MaxOpenConns:     r.int("DB_MAX_OPEN_CONNS", 10),
			MaxIdleConns:     r.int("DB_MAX_IDLE_CONNS", 5),
			ConnMaxLifetime:  60 * time.Minute,
			ConnMaxIdleTime:  5 * time.Minute,
			StatementTimeout: r.duration("DB_STATEMENT_TIMEOUT", 30*time.Second),
			IdleInTxTimeout:  r.duration("DB_IDLE_IN_TX_TIMEOUT", 60*time.Second),
			LockTimeout:      r.duration("DB_LOCK_TIMEOUT", 5*time.Second),
		},
		JWT: JWT{
			Secret:   []byte(r.required("JWT_SECRET")),
			Issuer:   r.str("JWT_ISSUER", "starter-api"),
			Audience: r.str("JWT_AUDIENCE", "starter-panel"),
		},
		TrustedProxyHops: r.int("TRUSTED_PROXY_HOPS", 0),
		SMTP: SMTP{
			Host:     r.required("SMTP_HOST"),
			Port:     r.int("SMTP_PORT", 587),
			Username: r.str("SMTP_USERNAME", ""),
			Password: r.str("SMTP_PASSWORD", ""),
			From:     r.required("SMTP_FROM"),
			TLS:      r.str("SMTP_TLS", SMTPTLSStartTLS),
		},
		PanelBaseURL:     strings.TrimRight(r.required("PANEL_BASE_URL"), "/"),
		LogLevel:         r.level("LOG_LEVEL", slog.LevelInfo),
		LogRetentionDays: r.int("LOG_RETENTION_DAYS", MinLogRetentionDays),
	}
	r.errs = append(r.errs, c.validate()...)
	if len(r.errs) > 0 {
		return Config{}, fmt.Errorf("config: %w", errors.Join(r.errs...))
	}
	return c, nil
}

func (c Config) validate() []error {
	var errs []error
	switch c.Env {
	case EnvDevelopment, EnvTest, EnvProduction, "":
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be development, test or production"))
	}
	if len(c.JWT.Secret) > 0 && len(c.JWT.Secret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 bytes"))
	}
	if c.DB.MaxOpenConns < 1 || c.DB.MaxIdleConns < 0 || c.DB.MaxIdleConns > c.DB.MaxOpenConns {
		errs = append(errs, errors.New("DB_MAX_OPEN_CONNS must be at least 1 and DB_MAX_IDLE_CONNS between 0 and it"))
	}
	for name, d := range map[string]time.Duration{
		"DB_STATEMENT_TIMEOUT": c.DB.StatementTimeout, "DB_IDLE_IN_TX_TIMEOUT": c.DB.IdleInTxTimeout, "DB_LOCK_TIMEOUT": c.DB.LockTimeout,
	} {
		if d < time.Millisecond {
			errs = append(errs, fmt.Errorf("%s must be at least 1ms", name))
		}
	}
	if c.TrustedProxyHops < 0 || c.TrustedProxyHops > 5 {
		errs = append(errs, errors.New("TRUSTED_PROXY_HOPS must be between 0 and 5"))
	}
	switch c.SMTP.TLS {
	case SMTPTLSNone, SMTPTLSStartTLS, SMTPTLSImplicit:
	default:
		errs = append(errs, errors.New("SMTP_TLS must be none, starttls or tls"))
	}
	if c.SMTP.Port < 1 || c.SMTP.Port > 65535 {
		errs = append(errs, errors.New("SMTP_PORT must be a port number"))
	}
	if c.LogRetentionDays < MinLogRetentionDays {
		errs = append(errs, fmt.Errorf("LOG_RETENTION_DAYS must be at least %d", MinLogRetentionDays))
	}
	if c.PanelBaseURL != "" {
		u, err := url.Parse(c.PanelBaseURL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" {
			errs = append(errs, errors.New("PANEL_BASE_URL must be an absolute http(s) URL without query or fragment"))
		} else if c.IsProduction() && u.Scheme != "https" {
			errs = append(errs, errors.New("PANEL_BASE_URL must be https in production"))
		}
	}
	if c.IsProduction() && c.SMTP.TLS == SMTPTLSNone {
		errs = append(errs, errors.New("SMTP_TLS must be starttls or tls in production"))
	}
	return errs
}

// Summary is the boot log line: values that are not secret, and presence only for the
// ones that are (R-SECURITY-12).
func (c Config) Summary() []slog.Attr {
	return []slog.Attr{
		slog.String("env", c.Env),
		slog.String("http_addr", c.HTTPAddr),
		slog.String("database_app_url", presence(c.DB.URL)),
		slog.Int("db_max_open_conns", c.DB.MaxOpenConns),
		slog.Int("db_max_idle_conns", c.DB.MaxIdleConns),
		slog.Duration("db_statement_timeout", c.DB.StatementTimeout),
		slog.Duration("db_idle_in_tx_timeout", c.DB.IdleInTxTimeout),
		slog.Duration("db_lock_timeout", c.DB.LockTimeout),
		slog.String("jwt_secret", presence(string(c.JWT.Secret))),
		slog.Int("trusted_proxy_hops", c.TrustedProxyHops),
		slog.String("smtp_host", c.SMTP.Host),
		slog.String("smtp_tls", c.SMTP.TLS),
		slog.String("smtp_password", presence(c.SMTP.Password)),
		slog.String("panel_base_url", c.PanelBaseURL),
		slog.Int("log_retention_days", c.LogRetentionDays),
	}
}

func presence(v string) string {
	if v == "" {
		return "unset"
	}
	return fmt.Sprintf("set(len=%d)", len(v))
}

type reader struct {
	getenv func(string) string
	errs   []error
}

func (r *reader) str(key, def string) string {
	if v := strings.TrimSpace(r.getenv(key)); v != "" {
		return v
	}
	return def
}

func (r *reader) required(key string) string {
	v := strings.TrimSpace(r.getenv(key))
	if v == "" {
		r.errs = append(r.errs, fmt.Errorf("%s is required", key))
	}
	return v
}

func (r *reader) int(key string, def int) int {
	v := strings.TrimSpace(r.getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be an integer", key))
		return def
	}
	return n
}

func (r *reader) duration(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(r.getenv(key))
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be a duration such as 30s", key))
		return def
	}
	return d
}

func (r *reader) level(key string, def slog.Level) slog.Level {
	v := strings.TrimSpace(r.getenv(key))
	if v == "" {
		return def
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(v)); err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be debug, info, warn or error", key))
		return def
	}
	return l
}
