package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/signal"
	"syscall"

	"golang.org/x/sync/errgroup"

	"github.com/game-alerts/external-trigger/internal/communication/http/module"
	"github.com/game-alerts/external-trigger/internal/communication/http/server"
	"github.com/game-alerts/external-trigger/internal/communication/kafka"
	"github.com/game-alerts/external-trigger/internal/configuration"
	"github.com/game-alerts/external-trigger/internal/database"
	"github.com/game-alerts/external-trigger/internal/logging"
	"github.com/game-alerts/external-trigger/internal/service"
)

// App объединяет все компоненты сервиса.
//
// Сервис только производит события: внешние источники приходят к нему по HTTP
// (вебхук EventSub), а результат уходит в Kafka. Потребителя Kafka здесь нет —
// его читают модули игры.
type App struct {
	log *slog.Logger

	httpServer *server.Server
	producer   *kafka.Producer
	repo       *database.Repository
}

// New инициализирует все зависимости приложения.
func New(ctx context.Context) (*App, error) {
	cfg, err := configuration.Load("")
	if err != nil {
		return nil, fmt.Errorf("load configuration: %w", err)
	}

	log := logging.New(cfg.Logging)

	repo, err := database.New(ctx, cfg.Database, log)
	if err != nil {
		return nil, fmt.Errorf("init database: %w", err)
	}

	producer := kafka.NewProducer(cfg.Kafka, log)

	// Дальше любая ошибка означает, что соединения уже открыты, а приложение
	// не поднимется: закрываем их, чтобы не оставить висеть сокеты.
	closeOpened := func() {
		if closeErr := producer.Close(); closeErr != nil {
			log.Error("failed to close kafka producer", slog.Any("error", closeErr))
		}
		if closeErr := repo.Close(context.Background()); closeErr != nil {
			log.Error("failed to close database", slog.Any("error", closeErr))
		}
	}

	subscriptionProvider, err := service.NewSubscriptionProvider(log, cfg.Twitch)
	if err != nil {
		closeOpened()
		return nil, fmt.Errorf("init twitch subscription provider: %w", err)
	}

	moduleClient := module.NewClient(log, cfg.Module, nil)
	eventBus := service.NewEventBus(log, repo, producer, moduleClient)
	twitchWebhook := service.NewTwitchWebhookHandler(log, subscriptionProvider, eventBus)

	httpServer := server.New(cfg.HTTP, log, subscriptionProvider, repo, moduleClient, twitchWebhook)

	return &App{
		log:        log,
		httpServer: httpServer,
		producer:   producer,
		repo:       repo,
	}, nil
}

// Run запускает все компоненты приложения и блокируется до завершения.
func (a *App) Run(ctx context.Context) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	g, ctx := errgroup.WithContext(ctx)

	g.Go(func() error {
		return a.httpServer.Start()
	})

	g.Go(func() error {
		<-ctx.Done()
		// Собственный контекст: ctx уже отменён, и остановка по нему
		// оборвала бы обработку запросов вместо того, чтобы её дождаться.
		return a.httpServer.Shutdown(context.Background())
	})

	err := g.Wait()

	if closeErr := a.shutdown(); closeErr != nil {
		err = errors.Join(err, closeErr)
	}

	return err
}

func (a *App) shutdown() error {
	var err error

	if closeErr := a.producer.Close(); closeErr != nil {
		err = errors.Join(err, closeErr)
	}

	if closeErr := a.repo.Close(context.Background()); closeErr != nil {
		err = errors.Join(err, closeErr)
	}

	return err
}
