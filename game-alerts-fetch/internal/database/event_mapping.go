package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// ErrEventMappingNotFound возвращается, если запрошенного маппинга не существует.
var ErrEventMappingNotFound = errors.New("event mapping not found")

// FindDonationAlertsMappings ищет все маппинги для конкретного аккаунта
// DonationAlerts. Один источник может быть смаплен на несколько целевых
// событий модуля, поэтому возвращается список.
func (r *Repository) FindDonationAlertsMappings(ctx context.Context, donationAlertsUserID string) ([]EventMapping, error) {
	return r.findEnabled(ctx, bson.D{
		{Key: "source_type", Value: SourceTypeDonationAlerts},
		{Key: "source.donation_alerts.donation_alerts_user_id", Value: donationAlertsUserID},
	})
}

// FindTwitchRewardMappings ищет все маппинги для конкретной награды канала Twitch.
func (r *Repository) FindTwitchRewardMappings(ctx context.Context, twitchChannelID, twitchRewardID string) ([]EventMapping, error) {
	return r.findEnabled(ctx, bson.D{
		{Key: "source_type", Value: SourceTypeTwitchReward},
		{Key: "source.twitch_reward.twitch_channel_id", Value: twitchChannelID},
		{Key: "source.twitch_reward.twitch_reward_id", Value: twitchRewardID},
	})
}

// FindTwitchRewardMappingsByChannel ищет все маппинги, привязанные к любой
// награде указанного канала Twitch. Используется в пользовательском API
// для отображения всех биндингов стримера.
func (r *Repository) FindTwitchRewardMappingsByChannel(ctx context.Context, twitchChannelID string) ([]EventMapping, error) {
	return r.findEnabled(ctx, bson.D{
		{Key: "source_type", Value: SourceTypeTwitchReward},
		{Key: "source.twitch_reward.twitch_channel_id", Value: twitchChannelID},
	})
}

// FindEventMappingByID возвращает маппинг по его идентификатору.
func (r *Repository) FindEventMappingByID(ctx context.Context, id bson.ObjectID) (*EventMapping, error) {
	var mapping EventMapping
	err := r.eventMapping.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&mapping)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrEventMappingNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find event mapping by id: %w", err)
	}
	return &mapping, nil
}

// UpdateEventMapping заменяет source/target существующего маппинга по id.
func (r *Repository) UpdateEventMapping(ctx context.Context, id bson.ObjectID, mapping *EventMapping) error {
	mapping.UpdatedAt = time.Now().UTC()

	result, err := r.eventMapping.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "source_type", Value: mapping.SourceType},
			{Key: "source", Value: mapping.Source},
			{Key: "target", Value: mapping.Target},
			{Key: "updated_at", Value: mapping.UpdatedAt},
		}}},
	)
	if err != nil {
		return fmt.Errorf("update event mapping: %w", err)
	}
	if result.MatchedCount == 0 {
		return ErrEventMappingNotFound
	}

	return nil
}

func (r *Repository) findEnabled(ctx context.Context, filter bson.D) ([]EventMapping, error) {
	filter = append(filter, bson.E{Key: "enabled", Value: true})

	cursor, err := r.eventMapping.Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("find event mappings: %w", err)
	}

	var mappings []EventMapping
	if err := cursor.All(ctx, &mappings); err != nil {
		return nil, fmt.Errorf("decode event mappings: %w", err)
	}

	return mappings, nil
}

// CreateEventMapping сохраняет новый маппинг источник → целевое событие модуля.
func (r *Repository) CreateEventMapping(ctx context.Context, mapping *EventMapping) error {
	now := time.Now().UTC()
	mapping.CreatedAt = now
	mapping.UpdatedAt = now

	result, err := r.eventMapping.InsertOne(ctx, mapping)
	if err != nil {
		return fmt.Errorf("insert event mapping: %w", err)
	}

	mapping.ID = result.InsertedID.(bson.ObjectID)

	return nil
}

// DeleteEventMapping удаляет маппинг по идентификатору.
func (r *Repository) DeleteEventMapping(ctx context.Context, id bson.ObjectID) error {
	_, err := r.eventMapping.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return fmt.Errorf("delete event mapping: %w", err)
	}

	return nil
}
