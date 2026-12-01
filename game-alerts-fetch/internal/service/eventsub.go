package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/Its-donkey/kappopher/helix"
)

// eventSubProcessTimeout ограничивает обработку одного уведомления. Twitch
// ждёт ответа считанные секунды и считает медленный вебхук недоступным, а
// обработка укладывается в запрос к MongoDB, запрос схемы событий модуля и
// запись в Kafka.
const eventSubProcessTimeout = 10 * time.Second

// NewTwitchWebhookHandler связывает вебхук EventSub с шиной событий: проверяет
// подпись Twitch (это делает обработчик из SubscriptionProvider), разбирает
// полезную нагрузку уведомления и передаёт её в EventBus.
//
// Обработка синхронная: так ошибка попадает в лог до ответа Twitch, а очередь
// уведомлений создаёт естественное обратное давление вместо россыпи горутин.
// Повторить неудачное уведомление всё равно нельзя — библиотека не даёт
// обработчику вернуть ошибку, и Twitch в любом случае получит 2xx, — поэтому
// сбой здесь означает потерянное событие и логируется как ошибка.
func NewTwitchWebhookHandler(log *slog.Logger, provider *SubscriptionProvider, bus *EventBus) http.Handler {
	return provider.CreateWebhookHandler(func(msg *helix.EventSubWebhookMessage) {
		if msg.SubscriptionType != helix.EventSubTypeChannelPointsRedemptionAdd {
			log.Warn("ignoring unsupported eventsub notification",
				slog.String("message_id", msg.MessageID),
				slog.String("subscription_type", msg.SubscriptionType),
			)
			return
		}

		var event helix.ChannelPointsRedemptionAddEvent
		if err := json.Unmarshal(msg.Event, &event); err != nil {
			log.Error("failed to decode channel points redemption event",
				slog.String("message_id", msg.MessageID),
				slog.Any("error", err),
			)
			return
		}

		ctx, cancel := context.WithTimeout(context.Background(), eventSubProcessTimeout)
		defer cancel()

		if err := bus.HandleChannelPointsRedemption(ctx, &event); err != nil {
			log.Error("failed to handle channel points redemption",
				slog.String("message_id", msg.MessageID),
				slog.String("twitch_channel_id", event.BroadcasterUserID),
				slog.String("twitch_reward_id", event.Reward.ID),
				slog.Any("error", err),
			)
		}
	})
}
