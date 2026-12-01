// Package logging собирает структурированный slog-логгер сервиса: JSON или
// text, с фильтрацией по уровню. Записи уровня Error и выше уходят в stderr,
// остальные — в stdout, чтобы оркестратор мог разделить потоки без парсинга.
package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
)

type LogFormat int

const (
	LogFormatUnknown LogFormat = iota
	LogFormatText
	LogFormatJSON
)

var logFormatNames = map[LogFormat]string{
	LogFormatText: "text",
	LogFormatJSON: "json",
}

var logFormatValues = map[string]LogFormat{
	"text": LogFormatText,
	"json": LogFormatJSON,
}

func (f LogFormat) String() string {
	if name, ok := logFormatNames[f]; ok {
		return name
	}
	return fmt.Sprintf("LogFormat(%d)", int(f))
}

func (f LogFormat) IsValid() bool {
	_, ok := logFormatNames[f]
	return ok
}

func ParseLogFormat(s string) (LogFormat, error) {
	if f, ok := logFormatValues[s]; ok {
		return f, nil
	}
	return LogFormatUnknown, fmt.Errorf("invalid log format: %q", s)
}

func (f LogFormat) MarshalText() ([]byte, error) {
	if !f.IsValid() {
		return nil, fmt.Errorf("invalid log format: %d", int(f))
	}
	return []byte(f.String()), nil
}

func (f *LogFormat) UnmarshalText(b []byte) error {
	v, err := ParseLogFormat(string(b))
	if err != nil {
		return err
	}
	*f = v
	return nil
}

// New собирает логгер сервиса.
//   - service: статичное значение поля "service" (например, "identity-service")
//   - level:   минимальный уровень записи
//   - format:  text или json (json при неизвестном/нулевом значении)
//
// Место вызова добавляется только на уровне debug.
func New(service string, level slog.Level, format LogFormat) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: level == slog.LevelDebug,
	}

	handler := splitHandler{
		out: newHandler(os.Stdout, format, opts),
		err: newHandler(os.Stderr, format, opts),
	}

	return slog.New(handler).With("service", service)
}

func newHandler(w io.Writer, format LogFormat, opts *slog.HandlerOptions) slog.Handler {
	if format == LogFormatText {
		return slog.NewTextHandler(w, opts)
	}
	return slog.NewJSONHandler(w, opts)
}

// splitHandler разводит записи по двум обработчикам в зависимости от уровня:
// Error и выше — в stderr, остальное — в stdout.
type splitHandler struct {
	out slog.Handler
	err slog.Handler
}

func (h splitHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.out.Enabled(ctx, level)
}

func (h splitHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError {
		return h.err.Handle(ctx, r)
	}
	return h.out.Handle(ctx, r)
}

func (h splitHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return splitHandler{out: h.out.WithAttrs(attrs), err: h.err.WithAttrs(attrs)}
}

func (h splitHandler) WithGroup(name string) slog.Handler {
	return splitHandler{out: h.out.WithGroup(name), err: h.err.WithGroup(name)}
}
