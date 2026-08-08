package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/signal"
	"syscall"

	"golang.org/x/sync/errgroup"

	httpcomm "github.com/game-alerts/external-trigger/internal/communication/http"
	"github.com/game-alerts/external-trigger/internal/communication/kafka"
	"github.com/game-alerts/external-trigger/internal/configuration"
	"github.com/game-alerts/external-trigger/internal/database"
	"github.com/game-alerts/external-trigger/internal/logging"
	"github.com/game-alerts/external-trigger/internal/service"
)

// App объединяет все компоненты сервиса.
type App struct {
	log *slog.Logger

	httpServer *httpcomm.Server
	consumer   *kafka.Consumer
	producer   *kafka.Producer
	repo       *database.Repository
	svc        *service.Service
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
	consumer := kafka.NewConsumer(cfg.Kafka, log)

	svc := service.New(log, repo, producer)

	httpServer := httpcomm.New(cfg.HTTP, log)

	return &App{
		log:        log,
		httpServer: httpServer,
		consumer:   consumer,
		producer:   producer,
		repo:       repo,
		svc:        svc,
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
		return a.consumer.Run(ctx)
	})

	g.Go(func() error {
		<-ctx.Done()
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
