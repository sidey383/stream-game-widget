package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/game-alerts/identity-service/internal/app"
	"github.com/game-alerts/identity-service/internal/config"
	"github.com/game-alerts/identity-service/internal/logging"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		logging.New("identity-service", slog.LevelInfo, logging.LogFormatJSON).
			Error("failed to load config", "err", err)
		os.Exit(1)
	}

	log := logging.New("identity-service", cfg.LogLevel, cfg.LogFormat)
	slog.SetDefault(log)

	log.Info("config loaded",
		"listen_addr", cfg.ListenAddr,
		"access_ttl", cfg.JWTAccessTTL,
		"refresh_ttl", cfg.JWTRefreshTTL,
		"oauth_state_ttl", cfg.OAuthStateTTL,
		"twitch_scopes", cfg.TwitchScopes,
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	application, err := app.New(ctx, cfg, log)
	if err != nil {
		log.Error("failed to initialize service", "err", err)
		os.Exit(1)
	}

	if err := application.Run(ctx); err != nil {
		log.Error("service exited with error", "err", err)
		os.Exit(1)
	}
}
