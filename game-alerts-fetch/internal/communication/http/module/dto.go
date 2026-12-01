package module

import (
	"encoding/json"
	"fmt"
)

type EventSchema struct {
	Modules []Module `json:"modules"`
}

type Module struct {
	Id     string        `json:"id"`
	Name   string        `json:"name"`
	Events []ModuleEvent `json:"events"`
}

type ModuleEvent struct {
	Type     string               `json:"type"`
	Versions []ModuleEventVersion `json:"versions"`
}

type ModuleEventVersion struct {
	Version       int                  `json:"version"`
	DisplayName   string               `json:"display_name"`
	Description   string               `json:"description"`
	ContextParams []ModuleContextParam `json:"context_params"`
	Params        VariableParams       `json:"params"`
}

type ModuleContextParam struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

type VariableParams struct {
	Items []Param `json:"-"`
}

type Param interface {
	GetName() string
	GetType() string
	GetDescription() string
}

type BaseParam struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
}

func (b BaseParam) GetName() string {
	return b.Name
}

func (b BaseParam) GetType() string {
	return b.Type
}

func (b BaseParam) GetDescription() string {
	return b.Description
}

type IntegerParam struct {
	BaseParam
	Default int `json:"default"`
	Min     int `json:"min"`
	Max     int `json:"max"`
}

func (vp *VariableParams) UnmarshalJSON(data []byte) error {
	// Сначала разбираем массив сырых JSON-объектов
	var rawItems []json.RawMessage
	if err := json.Unmarshal(data, &rawItems); err != nil {
		return err
	}

	vp.Items = make([]Param, 0, len(rawItems))
	for _, raw := range rawItems {
		param, err := unmarshalParam(raw)
		if err != nil {
			return err
		}
		vp.Items = append(vp.Items, param)
	}
	return nil
}

func unmarshalParam(raw []byte) (Param, error) {
	// Временное отображение для выделения общих полей
	var tmp map[string]json.RawMessage
	if err := json.Unmarshal(raw, &tmp); err != nil {
		return nil, err
	}

	// Извлекаем обязательные общие поля
	var base BaseParam
	if err := json.Unmarshal(tmp["name"], &base.Name); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(tmp["type"], &base.Type); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(tmp["description"], &base.Description); err != nil {
		base.Description = ""
	}

	delete(tmp, "name")
	delete(tmp, "type")
	delete(tmp, "description")

	specificJSON, err := json.Marshal(tmp)
	if err != nil {
		return nil, err
	}

	// В зависимости от типа разбираем специфичную часть
	switch base.Type {
	case "integer":
		var intParam IntegerParam
		intParam.BaseParam = base
		if err := json.Unmarshal(specificJSON, &intParam); err != nil {
			return nil, err
		}
		return &intParam, nil
	default:
		return nil, fmt.Errorf("unknown param type: %s", base.Type)
	}
}
