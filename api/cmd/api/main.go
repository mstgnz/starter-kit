// Command api serves the starter API. Wiring only: every rule lives in internal/.
//
//	api [serve]                        run the HTTP server
//	api invite-admin -email E -name N  create a superuser and mail its set-password link
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"uuid"

	"github.com/mstgnz/grantz"
	"github.com/mstgnz/grantz/sqlstore"

	"github.com/mstgnz/starter-kit/api/internal/config"
	"github.com/mstgnz/starter-kit/api/internal/handler"
	"github.com/mstgnz/starter-kit/api/internal/middleware"
	"github.com/mstgnz/starter-kit/api/internal/platform/accesstoken"
	"github.com/mstgnz/starter-kit/api/internal/platform/clientip"
	"github.com/mstgnz/starter-kit/api/internal/platform/logger"
	"github.com/mstgnz/starter-kit/api/internal/platform/mail"
	"github.com/mstgnz/starter-kit/api/internal/platform/ratelimit"
	"github.com/mstgnz/starter-kit/api/internal/platform/worker"
	"github.com/mstgnz/starter-kit/api/internal/repository"
	"github.com/mstgnz/starter-kit/api/internal/router"
	"github.com/mstgnz/starter-kit/api/internal/scheduler"
	"github.com/mstgnz/starter-kit/api/internal/service"
)

// commit is stamped at build time with -ldflags "-X main.commit=<sha>".
var commit = "dev"

// Sizes of the process.
const (
	logQueueSize      = 1024
	workerConcurrency = 4
	workerQueueSize   = 256
	workerTaskTimeout = 45 * time.Second
	rateLimitIdleTTL  = 2 * time.Hour
	bootTimeout       = 30 * time.Second
	shutdownTimeout   = 25 * time.Second
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	out := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		out.Error("config", "error", err)
		return 1
	}
	out = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))

	switch cmd {
	case "serve":
		err = serve(cfg, out)
	case "invite-admin":
		err = inviteAdmin(cfg, out, args)
	default:
		err = fmt.Errorf("unknown command %q: use serve or invite-admin", cmd)
	}
	if err != nil {
		out.Error("exit", "error", err)
		return 1
	}
	return 0
}

// app is the wired process.
type app struct {
	log       *logger.Logger
	store     *repository.Store
	authz     *grantz.AuthorizerOf[uuid.UUID]
	pool      *worker.Pool
	buckets   *ratelimit.Memory
	limits    *ratelimit.Limiter
	auth      *service.AuthService
	passwords *service.PasswordService
	users     *service.UserService
}

func newApp(ctx context.Context, cfg config.Config, out *slog.Logger) (a *app, err error) {
	a = &app{log: logger.New(out, middleware.RequestIDFrom, logQueueSize)}
	defer func() {
		if err != nil {
			err = errors.Join(err, a.close(context.Background()))
		}
	}()

	a.store, err = repository.Open(ctx, cfg.DB.URL, repository.Options{
		MaxOpenConns: cfg.DB.MaxOpenConns, MaxIdleConns: cfg.DB.MaxIdleConns,
		ConnMaxLifetime: cfg.DB.ConnMaxLifetime, ConnMaxIdleTime: cfg.DB.ConnMaxIdleTime,
		StatementTimeout: cfg.DB.StatementTimeout, IdleInTxTimeout: cfg.DB.IdleInTxTimeout,
		LockTimeout: cfg.DB.LockTimeout,
	})
	if err != nil {
		return a, err
	}
	canCreate, err := a.store.CanCreateInPublic(ctx)
	if err != nil {
		return a, err
	}
	if canCreate && cfg.IsProduction() {
		return a, errors.New("the database role can create objects: production runs as the <db>_app role")
	}
	settings, err := a.store.SessionSettings(ctx)
	if err != nil {
		return a, err
	}
	out.Info("database", "can_create", canCreate, "settings", settings)
	a.log.Start(a.store)

	a.authz, err = grantz.NewOf(grantz.ConfigOf[uuid.UUID]{
		Store:     sqlstore.NewOf[uuid.UUID](a.store.DB()),
		UserID:    middleware.PrincipalUserID,
		Superuser: middleware.PrincipalIsSuperuser,
		CacheTTL:  0, // no cache: a role change applies on the next request on every instance
	})
	if err != nil {
		return a, fmt.Errorf("authorizer: %w", err)
	}
	orphans, err := a.authz.Sync(ctx, service.Catalogue)
	if err != nil {
		return a, fmt.Errorf("sync permissions: %w", err)
	}
	if len(orphans) > 0 {
		a.log.Warn(ctx, "authz.orphans", "permissions in the database that the code no longer declares", slog.Any("keys", orphans))
	}
	seeded, err := a.store.SeedRoles(ctx, service.DefaultRoles)
	if err != nil {
		return a, fmt.Errorf("seed roles: %w", err)
	}
	if seeded {
		out.Info("default roles seeded")
	}

	signer, err := accesstoken.New(cfg.JWT.Secret, cfg.JWT.Issuer, cfg.JWT.Audience)
	if err != nil {
		return a, fmt.Errorf("access tokens: %w", err)
	}
	sender, err := mail.NewSMTP(mail.SMTPConfig{
		Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, Username: cfg.SMTP.Username,
		Password: cfg.SMTP.Password, From: cfg.SMTP.From, TLS: cfg.SMTP.TLS,
	})
	if err != nil {
		return a, err
	}
	a.pool, err = worker.New(worker.Config{
		Concurrency: workerConcurrency, QueueSize: workerQueueSize, TaskTimeout: workerTaskTimeout,
		OnPanic: func(name string, rec any, stack []byte) {
			a.log.Error(context.Background(), "worker.panic", "background task panicked",
				slog.String("task", name), slog.String("panic", fmt.Sprint(rec)), slog.String("stack", string(stack)))
		},
	})
	if err != nil {
		return a, err
	}
	a.buckets = ratelimit.NewMemory(rateLimitIdleTTL)
	a.limits, err = ratelimit.NewLimiter(a.buckets, service.RateLimits)
	if err != nil {
		return a, err
	}

	links := &service.Links{PanelBaseURL: cfg.PanelBaseURL}
	a.auth, err = service.NewAuthService(a.store, a.authz, signer, a.limits, a.log)
	if err != nil {
		return a, err
	}
	a.passwords = service.NewPasswordService(a.store, links, a.pool, sender, a.limits, a.log)
	a.users = service.NewUserService(a.store, a.authz, links, a.pool, sender, a.limits, a.log)
	return a, nil
}

// close releases in dependency order: background work first, then the log drainer that
// work writes to, then the pool both use.
func (a *app) close(ctx context.Context) error {
	var errs []error
	if a.pool != nil {
		errs = append(errs, a.pool.Shutdown(ctx))
	}
	if a.buckets != nil {
		a.buckets.Close()
	}
	errs = append(errs, a.log.Close(ctx))
	if a.store != nil {
		errs = append(errs, a.store.Close())
	}
	return errors.Join(errs...)
}

func serve(cfg config.Config, out *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	out.Info("boot", slog.String("commit", commit), slog.Group("config", attrsToAny(cfg.Summary())...))
	bootCtx, cancel := context.WithTimeout(ctx, bootTimeout)
	a, err := newApp(bootCtx, cfg, out)
	cancel()
	if err != nil {
		return err
	}

	h := router.New(router.Deps{
		Auth:        handler.NewAuth(a.auth, a.passwords, a.log),
		Me:          handler.NewMe(a.users, a.passwords, a.log),
		Users:       handler.NewUsers(a.users, a.log),
		Health:      handler.NewHealth(a.store, commit, out),
		Authn:       a.auth,
		Permissions: middleware.NewPermissions(a.authz, a.log),
		Limits:      a.limits,
		Log:         a.log,
		Slog:        out,
		ClientIP:    clientip.Resolver{TrustedHops: cfg.TrustedProxyHops},
		Production:  cfg.IsProduction(),
	})
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           h,
		ReadTimeout:       15 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 * 1024,
	}

	// Cleanup runs where the data is kept; a development database keeps its rows for
	// inspection.
	sched := scheduler.New(a.store, a.log, out, cfg.LogRetentionDays)
	if cfg.IsProduction() {
		sched.Start()
	}

	serveErr := make(chan error, 1)
	go func() {
		out.Info("listening", "addr", cfg.HTTPAddr)
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err = <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	case <-ctx.Done():
		out.Info("shutdown signal")
	}

	sctx, scancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer scancel()
	if serr := srv.Shutdown(sctx); serr != nil {
		err = errors.Join(err, fmt.Errorf("http shutdown: %w", serr))
	}
	err = errors.Join(err, sched.Stop(sctx), a.close(sctx))
	out.Info("stopped")
	return err
}

func inviteAdmin(cfg config.Config, out *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("invite-admin", flag.ContinueOnError)
	email := fs.String("email", "", "the superuser's email address")
	name := fs.String("name", "", "the superuser's display name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" || *name == "" {
		return errors.New("invite-admin needs -email and -name")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, bootTimeout+workerTaskTimeout)
	defer cancel()

	a, err := newApp(ctx, cfg, out)
	if err != nil {
		return err
	}
	u, err := a.users.InviteSuperuser(ctx, *email, *name)
	err = errors.Join(err, a.close(ctx))
	if err != nil {
		return err
	}
	out.Info("superuser invited, the set-password link was mailed", "user_id", u.ID.String())
	return nil
}

func attrsToAny(attrs []slog.Attr) []any {
	out := make([]any, len(attrs))
	for i, a := range attrs {
		out[i] = a
	}
	return out
}
