// Package model содержит представления доменных сущностей проекта,
// используемые на границе HTTP API — без деталей хранения (БД) или
// внешних протоколов (Kafka, Twitch).
package model

import "encoding/json"

// Binding — публичное представление связи источника внешнего события
// с целевым событием игрового модуля.
type Binding struct {
	ID         string     `json:"id"`
	SourceType SourceType `json:"source_type"`
	Source     Source     `json:"source"`
	Target     Target     `json:"target"`
}

// SourceType определяет тип внешнего источника события.
type SourceType string

const (
	SourceTypeDonationAlerts SourceType = "donation_alerts"
	SourceTypeTwitchReward   SourceType = "twitch_reward"
)

// Source — обёртка над source-специфичными данными. Ровно одно из полей
// заполнено, конкретное поле определяется Binding.SourceType.
type Source struct {
	DonationAlerts *DonationAlertsSource `json:"donation_alerts,omitempty"`
	TwitchReward   *TwitchRewardSource   `json:"twitch_reward,omitempty"`
}

// DonationAlertsSource идентифицирует конкретный аккаунт DonationAlerts,
// с которого приходят донаты.
type DonationAlertsSource struct {
	DonationAlertsUserID string `json:"donation_alerts_user_id"`
}

// TwitchRewardSource идентифицирует конкретную награду за баллы канала Twitch.
type TwitchRewardSource struct {
	TwitchChannelID string `json:"twitch_channel_id"`
	TwitchRewardID  string `json:"twitch_reward_id"`
}

// ContextField соответствует полю kafka.EventContext, которое должно быть
// заполнено в отправляемом событии.
type ContextField string

const (
	ContextFieldNickname    ContextField = "nickname"
	ContextFieldAccount     ContextField = "account"
	ContextFieldDonationSum ContextField = "donation_sum"
	ContextFieldMessage     ContextField = "message"
)

// Target описывает целевое событие игрового модуля и статичные данные,
// с которыми оно должно быть отправлено в Kafka. Обязательные поля контекста
// в Target не хранятся: они выводятся из ContextParams актуальной версии
// события в module.EventSchema в момент валидации/публикации.
type Target struct {
	Module           string `json:"module"`
	Type             string `json:"type"`
	Version          int    `json:"version"`
	ModuleInstanceID string `json:"module_instance_id"`

	// Params — статичные значения параметров события модуля, заданные
	// при настройке биндинга (например, размер награды в игре).
	Params json.RawMessage `json:"params"`
}

// Reward — публичное представление награды за баллы канала Twitch,
// доступной для использования в качестве источника биндинга.
type Reward struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Cost  int    `json:"cost"`
}
