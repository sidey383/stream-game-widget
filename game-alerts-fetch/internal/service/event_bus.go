package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Its-donkey/kappopher/helix"
	"github.com/google/uuid"

	"github.com/game-alerts/external-trigger/internal/communication/http/module"
	"github.com/game-alerts/external-trigger/internal/communication/kafka"
	"github.com/game-alerts/external-trigger/internal/database"
	"github.com/game-alerts/external-trigger/internal/model"
)

// EventBus принимает события от внешних источников, ищет для них
// настроенный маппинг на целевое событие игрового модуля и публикует
// его в Kafka. EventBus не занимается подпиской на события — это
// ответственность SubscriptionProvider.
type EventBus struct {
	log          *slog.Logger
	repo         *database.Repository
	producer     *kafka.Producer
	moduleClient *module.Client
}

// NewEventBus создаёт новый EventBus.
func NewEventBus(log *slog.Logger, repo *database.Repository, producer *kafka.Producer, moduleClient *module.Client) *EventBus {
	return &EventBus{
		log:          log,
		repo:         repo,
		producer:     producer,
		moduleClient: moduleClient,
	}
}

// HandleChannelPointsRedemption обрабатывает событие погашения награды за
// баллы канала Twitch: ищет все маппинги для этой награды и публикует
// соответствующие события модуля в Kafka. Одна и та же награда может быть
// смаплена на несколько целевых событий (разных модулей или инстансов),
// поэтому обработка каждого маппинга независима: ошибка на одном не
// прерывает обработку остальных, а собранные ошибки возвращаются вместе.
func (b *EventBus) HandleChannelPointsRedemption(ctx context.Context, event *helix.ChannelPointsRedemptionAddEvent) error {
	mappings, err := b.repo.FindTwitchRewardMappings(ctx, event.BroadcasterUserID, event.Reward.ID)
	if err != nil {
		return err
	}

	if len(mappings) == 0 {
		b.log.Info("no event mapping for twitch reward",
			slog.String("twitch_channel_id", event.BroadcasterUserID),
			slog.String("twitch_reward_id", event.Reward.ID),
		)
		return nil
	}

	schema, err := b.moduleClient.GetEventSchema(ctx)
	if err != nil {
		return fmt.Errorf("get event schema: %w", err)
	}

	var errs []error
	for _, mapping := range mappings {
		if err := b.publishRedemption(ctx, schema, &mapping, event); err != nil {
			b.log.Error("failed to publish event from twitch reward redemption",
				slog.String("twitch_channel_id", event.BroadcasterUserID),
				slog.String("twitch_reward_id", event.Reward.ID),
				slog.String("event_mapping_id", mapping.ID.Hex()),
				slog.Any("error", err),
			)
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func (b *EventBus) publishRedemption(ctx context.Context, schema *module.EventSchema, mapping *database.EventMapping, event *helix.ChannelPointsRedemptionAddEvent) error {
	kafkaEvent, err := b.buildEvent(schema, mapping, event)
	if err != nil {
		return err
	}

	return b.producer.PublishEvent(ctx, *kafkaEvent)
}

func (b *EventBus) buildEvent(schema *module.EventSchema, mapping *database.EventMapping, event *helix.ChannelPointsRedemptionAddEvent) (*kafka.Event, error) {
	target := mapping.Target

	eventContext := kafka.EventContext{
		Nickname: event.UserLogin,
		Account: kafka.EventAccount{
			TwitchID:    event.UserID,
			TwitchLogin: event.UserLogin,
		},
	}
	if event.UserInput != "" {
		eventContext.Message = &event.UserInput
	}

	err := model.ValidateEventContext(schema, target.Module, target.Type, target.Version, availableContextFields(eventContext))
	if err != nil {
		return nil, err
	}

	params, err := target.ParamsJSON()
	if err != nil {
		return nil, fmt.Errorf("marshal target params: %w", err)
	}

	return &kafka.Event{
		EventID:          uuid.NewString(),
		ModuleInstanceID: target.ModuleInstanceID,
		Module:           target.Module,
		Type:             target.Type,
		Version:          target.Version,
		Params:           params,
		Context:          eventContext,
		CreatedAt:        time.Now().UTC(),
	}, nil
}

// availableContextFields возвращает поля kafka.EventContext, которые были
// фактически заполнены данными исходного внешнего события.
func availableContextFields(ctx kafka.EventContext) []model.ContextField {
	var fields []model.ContextField
	if ctx.Nickname != "" {
		fields = append(fields, model.ContextFieldNickname)
	}
	if ctx.Account.TwitchID != "" {
		fields = append(fields, model.ContextFieldAccount)
	}
	if ctx.DonationSum != nil {
		fields = append(fields, model.ContextFieldDonationSum)
	}
	if ctx.Message != nil {
		fields = append(fields, model.ContextFieldMessage)
	}
	return fields
}
