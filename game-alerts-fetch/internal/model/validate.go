package model

import (
	"encoding/json"
	"fmt"

	"github.com/game-alerts/external-trigger/internal/communication/http/module"
)

// ValidateTarget проверяет, что target биндинга согласован с актуальной
// моделью событий модуля: модуль существует, у него есть событие с таким
// типом и версией, а params содержат значения нужного типа и в допустимых
// границах для каждого параметра, объявленного в схеме.
// module_instance_id не валидируется — конкретные инстансы модуля
// сервису событийной схемы неизвестны.
func ValidateTarget(schema *module.EventSchema, target Target) error {
	_, version, err := FindEventVersion(schema, target.Module, target.Type, target.Version)
	if err != nil {
		return err
	}

	return validateParams(version.Params.Items, target.Params)
}

// ValidateEventContext проверяет, что среди provided (полей контекста,
// которые реально удалось заполнить из внешнего события) присутствуют все
// поля, объявленные обязательными (Required) в ContextParams указанной
// версии события модуля.
func ValidateEventContext(schema *module.EventSchema, moduleID, eventType string, version int, provided []ContextField) error {
	_, ver, err := FindEventVersion(schema, moduleID, eventType, version)
	if err != nil {
		return err
	}

	declared := make(map[string]bool, len(provided))
	for _, f := range provided {
		declared[string(f)] = true
	}

	for _, param := range ver.ContextParams {
		if param.Required && !declared[param.Name] {
			return fmt.Errorf("context field %q is required by the module event but not available for this source event", param.Name)
		}
	}

	return nil
}

// FindEventVersion находит модуль, событие и версию события в схеме.
func FindEventVersion(schema *module.EventSchema, moduleID, eventType string, version int) (*module.Module, *module.ModuleEventVersion, error) {
	mod, err := findModule(schema, moduleID)
	if err != nil {
		return nil, nil, err
	}

	ver, err := findEventVersion(mod, eventType, version)
	if err != nil {
		return nil, nil, err
	}

	return mod, ver, nil
}

func findModule(schema *module.EventSchema, moduleID string) (*module.Module, error) {
	for i := range schema.Modules {
		if schema.Modules[i].Id == moduleID {
			return &schema.Modules[i], nil
		}
	}
	return nil, fmt.Errorf("module %q does not exist", moduleID)
}

func findEventVersion(mod *module.Module, eventType string, version int) (*module.ModuleEventVersion, error) {
	for i := range mod.Events {
		if mod.Events[i].Type != eventType {
			continue
		}
		for j := range mod.Events[i].Versions {
			if mod.Events[i].Versions[j].Version == version {
				return &mod.Events[i].Versions[j], nil
			}
		}
		return nil, fmt.Errorf("module %q has no version %d of event %q", mod.Id, version, eventType)
	}
	return nil, fmt.Errorf("module %q has no event %q", mod.Id, eventType)
}

// validateParams проверяет, что target.params содержит значение для
// каждого параметра, объявленного схемой события, и что значение
// соответствует типу и границам, заданным в схеме.
func validateParams(declared []module.Param, params json.RawMessage) error {
	var values map[string]json.RawMessage
	if len(params) > 0 {
		if err := json.Unmarshal(params, &values); err != nil {
			return fmt.Errorf("target.params is not a valid json object: %w", err)
		}
	}

	for _, param := range declared {
		raw, ok := values[param.GetName()]
		if !ok {
			return fmt.Errorf("param %q is required by the module event but missing in target.params", param.GetName())
		}

		if err := validateParamValue(param, raw); err != nil {
			return err
		}
	}

	return nil
}

func validateParamValue(param module.Param, raw json.RawMessage) error {
	switch p := param.(type) {
	case *module.IntegerParam:
		var value int
		if err := json.Unmarshal(raw, &value); err != nil {
			return fmt.Errorf("param %q must be an integer: %w", p.GetName(), err)
		}
		if value < p.Min || value > p.Max {
			return fmt.Errorf("param %q value %d is out of range [%d, %d]", p.GetName(), value, p.Min, p.Max)
		}
		return nil
	default:
		return fmt.Errorf("param %q has unsupported type %q", param.GetName(), param.GetType())
	}
}
