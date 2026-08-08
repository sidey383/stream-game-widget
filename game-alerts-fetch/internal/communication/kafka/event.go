package kafka

import (
	"encoding/json"
	"time"
)

// Event описывает событие модуля, отправляемое в Kafka.
type Event struct {
	EventID          string          `json:"event_id"`
	ModuleInstanceID string          `json:"module_instance_id"`
	Module           string          `json:"module"`
	Type             string          `json:"type"`
	Version          int             `json:"version"`
	Params           json.RawMessage `json:"params"`
	Context          EventContext    `json:"context"`
	CreatedAt        time.Time       `json:"created_at"`
}

// EventContext содержит фиксированный набор контекстных полей события.
type EventContext struct {
	Nickname    string       `json:"nickname"`
	Account     EventAccount `json:"account"`
	DonationSum *int64       `json:"donation_sum"`
	Message     *string      `json:"message"`
}

// EventAccount описывает привязанный аккаунт зрителя.
type EventAccount struct {
	TwitchID    string `json:"twitch_id"`
	TwitchLogin string `json:"twitch_login"`
}
