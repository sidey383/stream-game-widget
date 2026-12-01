// Package app связывает зависимости identity-сервиса и владеет жизненным
// циклом HTTP-сервера, оставляя main() только конфигурацию и логирование.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/game-alerts/identity-service/internal/cleanup"
	"github.com/game-alerts/identity-service/internal/config"
	"github.com/game-alerts/identity-service/internal/db"
	"github.com/game-alerts/identity-service/internal/httpapi"
	"github.com/game-alerts/identity-service/internal/jwtutil"
	"github.com/game-alerts/identity-service/internal/migrate"
	"github.com/game-alerts/identity-service/internal/repository"
	"github.com/game-alerts/identity-service/internal/security"
	"github.com/game-alerts/identity-service/internal/service"
	"github.com/game-alerts/identity-service/internal/twitch"
)

// cleanupInterval — период фоновой уборки протухших state и refresh-токенов.
const cleanupInterval = time.Minute

// App хранит связанные зависимости сервиса и HTTP-сервер.
type App struct {
	cfg         config.Config
	log         *slog.Logger
	db          *pgxpool.Pool
	server      *http.Server
	authService *service.AuthService
}

// New подключается к БД, применяет миграции и связывает репозитории, сервисы
// и HTTP-роутер в готовое к запуску приложение.
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	pool, err := db.Open(ctx, cfg.DBDSN)
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	log.Info("database connection established")

	if err := migrate.Run(cfg.DBDSN, log); err != nil {
		pool.Close()
		return nil, fmt.Errorf("apply migrations: %w", err)
	}

	cipher, err := security.NewCipher(cfg.TokenEncryptionKey)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("init token cipher: %w", err)
	}

	jwtManager, err := jwtutil.NewManager(cfg.JWTPrivateKeyPath, cfg.JWTPublicKeyPath, cfg.JWTAccessTTL)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("load jwt keys: %w", err)
	}

	userRepo := repository.NewUserRepo(pool)
	identityRepo := repository.NewIdentityRepo(pool, cipher)
	accountRepo := repository.NewAccountRepo(pool, cipher)
	refreshTokenRepo := repository.NewRefreshTokenRepo(pool)
	oauthStateRepo := repository.NewOAuthStateRepo(pool)
	groupRepo := repository.NewGroupRepo(pool)

	twitchClient := twitch.NewClient(cfg.TwitchClientID, cfg.TwitchClientSecret, cfg.TwitchRedirectURL, cfg.TwitchScopes)

	authService := service.NewAuthService(
		userRepo, identityRepo, accountRepo, refreshTokenRepo, oauthStateRepo, groupRepo,
		twitchClient, jwtManager, cfg.JWTRefreshTTL, cfg.OAuthStateTTL, log,
	)
	identityService := service.NewIdentityService(userRepo, identityRepo, twitchClient, log)
	accessService := service.NewAccessService(groupRepo, userRepo, log)

	router := httpapi.NewRouter(httpapi.RouterDeps{
		Server: httpapi.NewServer(httpapi.ServerDeps{
			DB:               pool,
			Auth:             authService,
			Identity:         identityService,
			Access:           accessService,
			SiteBaseURL:      cfg.SiteBaseURL,
			LoginSuccessPath: cfg.LoginSuccessURL,
			Log:              log,
		}),
		JWTManager:        jwtManager,
		PermissionChecker: accessService,
		InternalToken:     cfg.InternalToken,
		Log:               log,
	})

	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	return &App{
		cfg:         cfg,
		log:         log,
		db:          pool,
		server:      server,
		authService: authService,
	}, nil
}

// Run запускает фоновую уборку и HTTP-сервер, затем блокируется до отмены ctx
// и корректно всё останавливает.
func (a *App) Run(ctx context.Context) error {
	defer a.db.Close()

	go cleanup.Run(ctx, a.authService, cleanupInterval, a.log)

	errCh := make(chan error, 1)
	go func() {
		a.log.Info("starting identity service", "addr", a.cfg.ListenAddr)
		if err := a.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	var runErr error
	select {
	case <-ctx.Done():
		a.log.Info("shutting down")
	case err := <-errCh:
		if err != nil {
			runErr = fmt.Errorf("http server: %w", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.server.Shutdown(shutdownCtx); err != nil {
		a.log.Error("graceful shutdown failed", "err", err)
	}

	return runErr
}
