package config

import (
	"log/slog"
	"maps"
	"strings"
	"testing"
	"time"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func env(overrides map[string]string) func(string) string {
	base := map[string]string{
		"APP_ENV":          "development",
		"DATABASE_APP_URL": "postgres://starter_app@127.0.0.1:5432/starter",
		"JWT_SECRET":       testSecret,
		"SMTP_HOST":        "127.0.0.1",
		"SMTP_FROM":        "Starter <no-reply@example.com>",
		"PANEL_BASE_URL":   "http://localhost:3000/",
	}
	maps.Copy(base, overrides)
	return func(k string) string { return base[k] }
}

func TestLoad_Defaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":8080" || c.DB.MaxOpenConns != 10 || c.DB.StatementTimeout != 30*time.Second ||
		c.SMTP.Port != 587 || c.SMTP.TLS != SMTPTLSStartTLS || c.LogRetentionDays != MinLogRetentionDays ||
		c.LogLevel != slog.LevelInfo || c.PanelBaseURL != "http://localhost:3000" || c.IsProduction() {
		t.Fatalf("defaults = %+v", c)
	}
}

func TestLoad_ReadsOverrides(t *testing.T) {
	c, err := Load(env(map[string]string{
		"HTTP_ADDR": ":9000", "DB_MAX_OPEN_CONNS": "20", "DB_MAX_IDLE_CONNS": "20", "DB_LOCK_TIMEOUT": "2s",
		"TRUSTED_PROXY_HOPS": "2", "SMTP_TLS": "none", "SMTP_PORT": "1025", "LOG_LEVEL": "debug", "LOG_RETENTION_DAYS": "365",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPAddr != ":9000" || c.DB.MaxOpenConns != 20 || c.DB.LockTimeout != 2*time.Second || c.TrustedProxyHops != 2 ||
		c.SMTP.TLS != SMTPTLSNone || c.SMTP.Port != 1025 || c.LogLevel != slog.LevelDebug || c.LogRetentionDays != 365 {
		t.Fatalf("config = %+v", c)
	}
}

func TestLoad_ReportsEveryProblemAtOnce(t *testing.T) {
	_, err := Load(env(map[string]string{
		"APP_ENV": "staging", "DATABASE_APP_URL": " ", "JWT_SECRET": "short", "DB_MAX_OPEN_CONNS": "x",
		"DB_MAX_IDLE_CONNS": "50", "DB_STATEMENT_TIMEOUT": "soon", "DB_LOCK_TIMEOUT": "0s", "TRUSTED_PROXY_HOPS": "9",
		"SMTP_TLS": "ssl", "SMTP_PORT": "70000", "LOG_LEVEL": "loud", "LOG_RETENTION_DAYS": "30",
		"PANEL_BASE_URL": "panel.example.com",
	}))
	if err == nil {
		t.Fatal("bad config accepted")
	}
	for _, want := range []string{
		"APP_ENV must be", "DATABASE_APP_URL is required", "JWT_SECRET must be at least 32", "DB_MAX_OPEN_CONNS must be an integer",
		"DB_MAX_IDLE_CONNS between", "DB_STATEMENT_TIMEOUT must be a duration", "DB_LOCK_TIMEOUT must be at least",
		"TRUSTED_PROXY_HOPS must be between", "SMTP_TLS must be none", "SMTP_PORT must be", "LOG_LEVEL must be",
		"LOG_RETENTION_DAYS must be at least", "PANEL_BASE_URL must be an absolute",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
}

func TestLoad_RequiresEveryKeyWithoutADefault(t *testing.T) {
	_, err := Load(func(string) string { return "" })
	if err == nil {
		t.Fatal("empty environment accepted")
	}
	for _, key := range []string{"APP_ENV", "DATABASE_APP_URL", "JWT_SECRET", "SMTP_HOST", "SMTP_FROM", "PANEL_BASE_URL"} {
		if !strings.Contains(err.Error(), key+" is required") {
			t.Errorf("%s not required", key)
		}
	}
}

func TestLoad_ProductionRules(t *testing.T) {
	_, err := Load(env(map[string]string{"APP_ENV": "production", "SMTP_TLS": "none"}))
	if err == nil || !strings.Contains(err.Error(), "https in production") || !strings.Contains(err.Error(), "starttls or tls in production") {
		t.Fatalf("err = %v", err)
	}
	c, err := Load(env(map[string]string{"APP_ENV": "production", "PANEL_BASE_URL": "https://panel.example.com"}))
	if err != nil || !c.IsProduction() {
		t.Fatalf("production config: %v", err)
	}
	if _, err := Load(env(map[string]string{"PANEL_BASE_URL": "https://panel.example.com/?next=x"})); err == nil {
		t.Fatal("panel URL with a query accepted")
	}
}

func TestSummary_CarriesNoSecretValue(t *testing.T) {
	c, err := Load(env(map[string]string{"SMTP_PASSWORD": "smtp-pass-value"})) //nolint:gosec // G101: a marker the test looks for in the output
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	slog.New(slog.NewTextHandler(&b, nil)).LogAttrs(t.Context(), slog.LevelInfo, "boot", c.Summary()...)
	out := b.String()
	for _, secret := range []string{testSecret, "smtp-pass-value", "starter_app@"} {
		if strings.Contains(out, secret) {
			t.Fatalf("summary leaks %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, `jwt_secret="set(len=32)"`) || !strings.Contains(out, `smtp_password="set(len=15)"`) {
		t.Fatalf("summary = %s", out)
	}
	if presence("") != "unset" {
		t.Fatal("presence of empty")
	}
}
