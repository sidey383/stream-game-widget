package database

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// SourceType определяет тип внешнего источника события.
type SourceType string

const (
	SourceTypeDonationAlerts SourceType = "donation_alerts"
	SourceTypeTwitchReward   SourceType = "twitch_reward"
)

// EventMapping описывает связь одного внешнего источника событий
// с целевым событием игрового модуля: какой module/type/version/instance
// получит событие, какие статичные params ему передать и какие поля
// контекста обязательны.
type EventMapping struct {
	ID bson.ObjectID `bson:"_id,omitempty" json:"id"`

	SourceType SourceType `bson:"source_type" json:"source_type"`
	Source     Source     `bson:"source" json:"source"`

	Target Target `bson:"target" json:"target"`

	Enabled bool `bson:"enabled" json:"enabled"`

	CreatedAt time.Time `bson:"created_at" json:"created_at"`
	UpdatedAt time.Time `bson:"updated_at" json:"updated_at"`
}

// Source — обёртка над source-специфичными данными. Ровно одно из полей
// заполнено, конкретное поле определяется EventMapping.SourceType.
type Source struct {
	DonationAlerts *DonationAlertsSource `bson:"donation_alerts,omitempty" json:"donation_alerts,omitempty"`
	TwitchReward   *TwitchRewardSource   `bson:"twitch_reward,omitempty" json:"twitch_reward,omitempty"`
}

// DonationAlertsSource идентифицирует конкретный аккаунт DonationAlerts,
// с которого приходят донаты.
type DonationAlertsSource struct {
	DonationAlertsUserID string `bson:"donation_alerts_user_id" json:"donation_alerts_user_id"`
}

// TwitchRewardSource идентифицирует конкретную награду за баллы канала Twitch.
type TwitchRewardSource struct {
	TwitchChannelID string `bson:"twitch_channel_id" json:"twitch_channel_id"`
	TwitchRewardID  string `bson:"twitch_reward_id" json:"twitch_reward_id"`
}

// Target описывает целевое событие игрового модуля и статичные данные,
// с которыми оно должно быть отправлено в Kafka. Обязательные поля контекста
// здесь не хранятся: они выводятся из ContextParams актуальной версии
// события в module.EventSchema в момент валидации/публикации.
type Target struct {
	Module           string `bson:"module" json:"module"`
	Type             string `bson:"type" json:"type"`
	Version          int    `bson:"version" json:"version"`
	ModuleInstanceID string `bson:"module_instance_id" json:"module_instance_id"`

	// Params — статичные значения параметров события модуля, заданные
	// при настройке маппинга (например, размер награды в игре).
	// Копируются в kafka.Event.Params без изменений.
	Params bson.Raw `bson:"params" json:"params"`
}
