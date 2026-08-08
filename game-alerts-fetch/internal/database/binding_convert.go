package database

import (
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/game-alerts/external-trigger/internal/model"
)

// ToModel строит публичное представление биндинга из хранимого EventMapping.
func (m *EventMapping) ToModel() (*model.Binding, error) {
	params, err := paramsToJSON(m.Target.Params)
	if err != nil {
		return nil, err
	}

	binding := &model.Binding{
		ID:         m.ID.Hex(),
		SourceType: model.SourceType(m.SourceType),
		Target: model.Target{
			Module:           m.Target.Module,
			Type:             m.Target.Type,
			Version:          m.Target.Version,
			ModuleInstanceID: m.Target.ModuleInstanceID,
			Params:           params,
		},
	}

	if m.Source.DonationAlerts != nil {
		binding.Source.DonationAlerts = &model.DonationAlertsSource{
			DonationAlertsUserID: m.Source.DonationAlerts.DonationAlertsUserID,
		}
	}
	if m.Source.TwitchReward != nil {
		binding.Source.TwitchReward = &model.TwitchRewardSource{
			TwitchChannelID: m.Source.TwitchReward.TwitchChannelID,
			TwitchRewardID:  m.Source.TwitchReward.TwitchRewardID,
		}
	}

	return binding, nil
}

// EventMappingFromModel строит EventMapping для сохранения из публичного
// представления биндинга. Enabled всегда устанавливается в true — управление
// включением/выключением биндинга не входит в этот API. ID не переносится:
// вызывающий код сам решает, создаётся новая запись или обновляется существующая.
func EventMappingFromModel(binding *model.Binding) (*EventMapping, error) {
	params, err := paramsFromJSON(binding.Target.Params)
	if err != nil {
		return nil, err
	}

	mapping := &EventMapping{
		SourceType: SourceType(binding.SourceType),
		Enabled:    true,
		Target: Target{
			Module:           binding.Target.Module,
			Type:             binding.Target.Type,
			Version:          binding.Target.Version,
			ModuleInstanceID: binding.Target.ModuleInstanceID,
			Params:           params,
		},
	}

	if binding.Source.DonationAlerts != nil {
		mapping.Source.DonationAlerts = &DonationAlertsSource{
			DonationAlertsUserID: binding.Source.DonationAlerts.DonationAlertsUserID,
		}
	}
	if binding.Source.TwitchReward != nil {
		mapping.Source.TwitchReward = &TwitchRewardSource{
			TwitchChannelID: binding.Source.TwitchReward.TwitchChannelID,
			TwitchRewardID:  binding.Source.TwitchReward.TwitchRewardID,
		}
	}

	return mapping, nil
}

// ParamsJSON сериализует статичные параметры target в обычный JSON,
// пригодный для отправки как kafka.Event.Params или в HTTP-ответе.
func (t Target) ParamsJSON() ([]byte, error) {
	return paramsToJSON(t.Params)
}

func paramsToJSON(params bson.Raw) ([]byte, error) {
	if len(params) == 0 {
		return []byte("{}"), nil
	}

	data, err := bson.MarshalExtJSON(params, false, false)
	if err != nil {
		return nil, fmt.Errorf("marshal target params to json: %w", err)
	}
	return data, nil
}

func paramsFromJSON(data []byte) (bson.Raw, error) {
	if len(data) == 0 {
		return bson.Raw{}, nil
	}

	var doc bson.M
	if err := bson.UnmarshalExtJSON(data, false, &doc); err != nil {
		return nil, fmt.Errorf("unmarshal target params from json: %w", err)
	}

	raw, err := bson.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("marshal target params to bson: %w", err)
	}
	return raw, nil
}
