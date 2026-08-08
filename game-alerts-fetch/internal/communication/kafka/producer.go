package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/segmentio/kafka-go"

	"github.com/game-alerts/external-trigger/internal/configuration"
)

// eventTopicPrefix и eventTopicSuffix формируют имя топика module.events.<module>.
const (
	eventTopicPrefix = "module.events."
)

// Producer публикует сообщения в Kafka.
type Producer struct {
	log    *slog.Logger
	cfg    configuration.KafkaConfig
	writer *kafka.Writer
}

// NewProducer создаёт новый Kafka producer.
func NewProducer(cfg configuration.KafkaConfig, log *slog.Logger) *Producer {
	writer := &kafka.Writer{
		Addr:                   kafka.TCP(cfg.Brokers...),
		Balancer:               &kafka.Hash{},
		AllowAutoTopicCreation: true,
	}

	return &Producer{
		log:    log,
		cfg:    cfg,
		writer: writer,
	}
}

// PublishEvent отправляет событие модуля в топик module.events.<module>,
// используя module_instance_id в качестве ключа для сохранения порядка
// событий одного инстанса модуля.
func (p *Producer) PublishEvent(ctx context.Context, event Event) error {
	topic := eventTopicPrefix + event.Module
	args := eventLogArgs(event, topic)

	value, err := json.Marshal(event)
	if err != nil {
		p.log.Error("failed to marshal event", args...)
		return fmt.Errorf("marshal event: %w", err)
	}

	err = p.writer.WriteMessages(ctx, kafka.Message{
		Topic: topic,
		Key:   []byte(event.ModuleInstanceID),
		Value: value,
	})
	if err != nil {
		p.log.Error("failed to publish event", append(args, slog.Any("error", err))...)
		return fmt.Errorf("write message: %w", err)
	}

	p.log.Info("event published", args...)

	return nil
}

// Close закрывает соединение producer'а.
func (p *Producer) Close() error {
	if err := p.writer.Close(); err != nil {
		p.log.Error("failed to close kafka writer", slog.Any("error", err))
		return err
	}

	p.log.Info("kafka writer closed")

	return nil
}

func eventLogArgs(event Event, topic string) []any {
	return []any{
		slog.String("event_id", event.EventID),
		slog.String("module_instance_id", event.ModuleInstanceID),
		slog.String("module", event.Module),
		slog.String("type", event.Type),
		slog.Int("version", event.Version),
		slog.String("topic", topic),
	}
}
