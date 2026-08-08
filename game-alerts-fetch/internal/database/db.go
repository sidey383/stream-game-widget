package database

import (
	"context"
	"fmt"
	"log/slog"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/game-alerts/external-trigger/internal/configuration"
)

const eventMappingCollection = "event_mapping"

// Repository оборачивает подключение к MongoDB и предоставляет доступ
// к коллекциям сервиса.
type Repository struct {
	log    *slog.Logger
	client *mongo.Client

	eventMapping *mongo.Collection
}

// New подключается к MongoDB и готовит коллекции (индексы и т.д.).
func New(ctx context.Context, cfg configuration.DatabaseConfig, log *slog.Logger) (*Repository, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(cfg.URI))
	if err != nil {
		return nil, fmt.Errorf("connect to mongo: %w", err)
	}

	if err := client.Ping(ctx, nil); err != nil {
		return nil, fmt.Errorf("ping mongo: %w", err)
	}

	db := client.Database(cfg.Name)

	repo := &Repository{
		log:          log,
		client:       client,
		eventMapping: db.Collection(eventMappingCollection),
	}

	if err := repo.ensureIndexes(ctx); err != nil {
		return nil, fmt.Errorf("ensure indexes: %w", err)
	}

	return repo, nil
}

// ensureIndexes создаёт индексы для быстрого поиска маппингов по источнику.
// Индексы не уникальны: один и тот же источник может быть смапплен на
// несколько целевых событий модуля (например, одна и та же награда Twitch
// должна одновременно начислить очки и отправить алерт в другой модуль).
func (r *Repository) ensureIndexes(ctx context.Context) error {
	_, err := r.eventMapping.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{
				{Key: "source_type", Value: 1},
				{Key: "source.donation_alerts.donation_alerts_user_id", Value: 1},
			},
			Options: options.Index().
				SetPartialFilterExpression(bson.D{{Key: "source_type", Value: SourceTypeDonationAlerts}}),
		},
		{
			Keys: bson.D{
				{Key: "source_type", Value: 1},
				{Key: "source.twitch_reward.twitch_channel_id", Value: 1},
				{Key: "source.twitch_reward.twitch_reward_id", Value: 1},
			},
			Options: options.Index().
				SetPartialFilterExpression(bson.D{{Key: "source_type", Value: SourceTypeTwitchReward}}),
		},
	})
	if err != nil {
		return fmt.Errorf("create event_mapping indexes: %w", err)
	}

	return nil
}

// Close закрывает соединение с MongoDB.
func (r *Repository) Close(ctx context.Context) error {
	if err := r.client.Disconnect(ctx); err != nil {
		r.log.Error("failed to close mongo connection", slog.Any("error", err))
		return err
	}

	r.log.Info("mongo connection closed")

	return nil
}
