package service

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Its-donkey/kappopher/helix"
)

type SubscriptionProvider struct {
	log           slog.Logger
	client        *helix.Client
	webhookUri    string
	webhookSecret string
}

func NewSubscriptionProvider(log slog.Logger, cleintId string, clientSecret string, webhookUri string) (*SubscriptionProvider, error) {
	authClient := helix.NewAuthClient(helix.AuthConfig{
		ClientID:     cleintId,
		ClientSecret: clientSecret,
	})
	client := helix.NewClient(cleintId, authClient)
	return &SubscriptionProvider{
		log:        log,
		client:     client,
		webhookUri: webhookUri,
	}, nil
}

// findChannelPointsCustomRewardRedemptionSubscription ищет существующую
// broadcaster-wide подписку на channel.channel_points_custom_reward_redemption.add
// для указанного пользователя (без привязки к конкретной награде).
func (proider *SubscriptionProvider) findChannelPointsCustomRewardRedemptionSubscription(ctx context.Context, userId string) (*helix.EventSubSubscription, error) {
	var actualSubctiption *helix.EventSubSubscription
	requestParams := helix.GetEventSubSubscriptionsParams{
		UserID: userId,
	}

	subscriptionResponse, err := proider.client.GetEventSubSubscriptions(ctx, &requestParams)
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
			actualSubctiption = &sub
		}
		if subscriptionResponse.Pagination.Cursor == "" {
			break
		}
		requestParams.After = subscriptionResponse.Pagination.Cursor
		subscriptionResponse, err = proider.client.GetEventSubSubscriptions(ctx, &requestParams)
		if err != nil {
			return nil, err
		}
	}

	return actualSubctiption, nil
}

func (proider *SubscriptionProvider) HasChannelPointsCustomRewardRedemptionSubscription(ctx context.Context, userId string) (bool, error) {
	sub, err := proider.findChannelPointsCustomRewardRedemptionSubscription(ctx, userId)
	if err != nil {
		return false, err
	}
	if sub != nil {
		proider.log.Info(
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
func (proider *SubscriptionProvider) DeleteChannelPointsCustomRewardRedemptionSubscription(ctx context.Context, userId string) error {
	sub, err := proider.findChannelPointsCustomRewardRedemptionSubscription(ctx, userId)
	if err != nil {
		return err
	}
	if sub == nil {
		return nil
	}

	if err := proider.client.DeleteEventSubSubscription(ctx, sub.ID); err != nil {
		return err
	}

	proider.log.Info(
		"Subscription deleted",
		subscriptionLogArgs(sub)...,
	)
	return nil
}

func (proider *SubscriptionProvider) CreateChannelPointsCustomRewardRedemptionSubscription(ctx context.Context, userId string) error {
	sub, err := proider.client.CreateEventSubSubscription(ctx, &helix.CreateEventSubSubscriptionParams{
		Type: helix.EventSubTypeChannelPointsRedemptionAdd,
		Transport: helix.CreateEventSubTransport{
			Method:   "webhook",
			Callback: proider.webhookUri,
			Secret:   proider.webhookSecret,
		},
		Condition: helix.BroadcasterCondition(userId),
	})
	var conflict *helix.EventSubConflictError
	if errors.As(err, &conflict) {
		proider.log.Info(
			"Subscription already exists",
			slog.String("subscription_id", conflict.ExistingSubscriptionID),
		)
		return nil
	}
	if err != nil {
		return err
	}
	proider.log.Info(
		"Subscription created",
		subscriptionLogArgs(sub)...,
	)
	return nil
}

func (provider *SubscriptionProvider) handleVeretification(msg *helix.EventSubWebhookMessage) bool {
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

func (provider *SubscriptionProvider) CreateWewbhookHandler(messageHandler func(*helix.EventSubWebhookMessage)) http.Handler {
	secretOpt := helix.WithWebhookSecret(provider.webhookSecret)
	messageHandlerOpt := helix.WithNotificationHandler(messageHandler)
	veretificationHandlerOpt := helix.WithVerificationHandler(provider.handleVeretification)
	revocationHandlerOpt := helix.WithRevocationHandler(provider.handleRevocation)
	return helix.NewEventSubWebhookHandler(
		secretOpt,
		messageHandlerOpt,
		veretificationHandlerOpt,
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
