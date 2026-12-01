package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/Its-donkey/kappopher/helix"

	"github.com/game-alerts/external-trigger/internal/configuration"
)

// Twitch требует секрет вебхука длиной от 10 до 100 символов и отвергает
// создание подписки с любым другим.
const (
	minWebhookSecretLength = 10
	maxWebhookSecretLength = 100
)

type SubscriptionProvider struct {
	log           *slog.Logger
	client        *helix.Client
	webhookURI    string
	webhookSecret string
}

func NewSubscriptionProvider(log *slog.Logger, cfg configuration.TwitchConfig) (*SubscriptionProvider, error) {
	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errors.New("twitch client id and secret are required")
	}
	if cfg.WebhookURL == "" {
		return nil, errors.New("twitch webhook url is required")
	}
	// Секрет проверяется на старте, а не при создании первой подписки:
	// пустым секретом подписываются пустой подписью, и обработчик принимал бы
	// любое уведомление о погашении награды от кого угодно.
	if n := len(cfg.WebhookSecret); n < minWebhookSecretLength || n > maxWebhookSecretLength {
		return nil, fmt.Errorf("twitch webhook secret must be %d-%d characters, got %d",
			minWebhookSecretLength, maxWebhookSecretLength, n)
	}

	authClient := helix.NewAuthClient(helix.AuthConfig{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
	})
	client := helix.NewClient(cfg.ClientID, authClient)

	return &SubscriptionProvider{
		log:           log,
		client:        client,
		webhookURI:    cfg.WebhookURL,
		webhookSecret: cfg.WebhookSecret,
	}, nil
}

// findChannelPointsCustomRewardRedemptionSubscription ищет существующую
// broadcaster-wide подписку на channel.channel_points_custom_reward_redemption.add
// для указанного пользователя (без привязки к конкретной награде).
func (provider *SubscriptionProvider) findChannelPointsCustomRewardRedemptionSubscription(ctx context.Context, userId string) (*helix.EventSubSubscription, error) {
	var actualSubscription *helix.EventSubSubscription
	requestParams := helix.GetEventSubSubscriptionsParams{
		UserID: userId,
	}

	subscriptionResponse, err := provider.client.GetEventSubSubscriptions(ctx, &requestParams)
	if err != nil {
		return nil, err
	}
	for {
		subscriptions := subscriptionResponse.Data
		if len(subscriptions) == 0 {
			break
		}
		for _, sub := range subscriptions {
			if sub.Type != helix.EventSubTypeChannelPointsRedemptionAdd {
				continue
			}
			_, ok := sub.Condition["reward_id"]
			if ok {
				//TODO: remove reward specific subscription
				continue
			}
			actualSubscription = &sub
		}
		if subscriptionResponse.Pagination.Cursor == "" {
			break
		}
		requestParams.After = subscriptionResponse.Pagination.Cursor
		subscriptionResponse, err = provider.client.GetEventSubSubscriptions(ctx, &requestParams)
		if err != nil {
			return nil, err
		}
	}

	return actualSubscription, nil
}

func (provider *SubscriptionProvider) HasChannelPointsCustomRewardRedemptionSubscription(ctx context.Context, userId string) (bool, error) {
	sub, err := provider.findChannelPointsCustomRewardRedemptionSubscription(ctx, userId)
	if err != nil {
		return false, err
	}
	if sub != nil {
		provider.log.Info(
			"Subscription found",
			subscriptionLogArgs(sub)...,
		)
		return true, nil
	}
	return false, nil
}

// DeleteChannelPointsCustomRewardRedemptionSubscription удаляет существующую
// подписку стримера на погашение наград за баллы канала, если она есть.
// Если подписки нет, возвращает nil.
func (provider *SubscriptionProvider) DeleteChannelPointsCustomRewardRedemptionSubscription(ctx context.Context, userId string) error {
	sub, err := provider.findChannelPointsCustomRewardRedemptionSubscription(ctx, userId)
	if err != nil {
		return err
	}
	if sub == nil {
		return nil
	}

	if err := provider.client.DeleteEventSubSubscription(ctx, sub.ID); err != nil {
		return err
	}

	provider.log.Info(
		"Subscription deleted",
		subscriptionLogArgs(sub)...,
	)
	return nil
}

func (provider *SubscriptionProvider) CreateChannelPointsCustomRewardRedemptionSubscription(ctx context.Context, userId string) error {
	sub, err := provider.client.CreateEventSubSubscription(ctx, &helix.CreateEventSubSubscriptionParams{
		Type: helix.EventSubTypeChannelPointsRedemptionAdd,
		Transport: helix.CreateEventSubTransport{
			Method:   "webhook",
			Callback: provider.webhookURI,
			Secret:   provider.webhookSecret,
		},
		Condition: helix.BroadcasterCondition(userId),
	})
	var conflict *helix.EventSubConflictError
	if errors.As(err, &conflict) {
		provider.log.Info(
			"Subscription already exists",
			slog.String("subscription_id", conflict.ExistingSubscriptionID),
		)
		return nil
	}
	if err != nil {
		return err
	}
	provider.log.Info(
		"Subscription created",
		subscriptionLogArgs(sub)...,
	)
	return nil
}

func (provider *SubscriptionProvider) handleVerification(msg *helix.EventSubWebhookMessage) bool {
	sub := msg.Subscription
	provider.log.Info(
		"Subscription verified",
		subscriptionLogArgs(&sub)...,
	)
	return true
}

func (provider *SubscriptionProvider) handleRevocation(msg *helix.EventSubWebhookMessage) {
	sub := msg.Subscription
	provider.log.Info(
		"Subscription revoked",
		subscriptionLogArgs(&sub)...,
	)
}

func (provider *SubscriptionProvider) CreateWebhookHandler(messageHandler func(*helix.EventSubWebhookMessage)) http.Handler {
	secretOpt := helix.WithWebhookSecret(provider.webhookSecret)
	messageHandlerOpt := helix.WithNotificationHandler(messageHandler)
	verificationHandlerOpt := helix.WithVerificationHandler(provider.handleVerification)
	revocationHandlerOpt := helix.WithRevocationHandler(provider.handleRevocation)
	return helix.NewEventSubWebhookHandler(
		secretOpt,
		messageHandlerOpt,
		verificationHandlerOpt,
		revocationHandlerOpt,
	)
}

func subscriptionLogArgs(sub *helix.EventSubSubscription) []any {
	args := []any{
		slog.String("subscription_id", sub.ID),
		slog.String("type", sub.Type),
		slog.String("status", sub.Status),
		slog.String("version", sub.Version),
	}
	for k, v := range sub.Condition {
		args = append(args, slog.String("condition_"+k, v))
	}
	if sub.Transport.Callback != "" {
		args = append(args, slog.String("callback", sub.Transport.Callback))
	} else {
		args = append(args, slog.String("session_id", sub.Transport.SessionID))
	}
	return args
}
