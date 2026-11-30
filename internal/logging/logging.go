// Package logging configures Cacao's structured logger.
package logging

import (
	"log/slog"
	"os"
	"strings"
)

// New returns a text logger at the requested level (debug, info, warn, error).
func New(level string) *slog.Logger {
	var parsed slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		parsed = slog.LevelDebug
	case "warn", "warning":
		parsed = slog.LevelWarn
	case "error":
		parsed = slog.LevelError
	default:
		parsed = slog.LevelInfo
	}
	handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: parsed,
		ReplaceAttr: func(groups []string, attr slog.Attr) slog.Attr {
			if attr.Key == slog.TimeKey {
				attr.Value = slog.StringValue(attr.Value.Time().Format("2006-01-02 15:04:05"))
			}
			if attr.Key == slog.LevelKey {
				if value, ok := attr.Value.Any().(slog.Level); ok {
					attr.Value = slog.StringValue(strings.ToUpper(value.String()))
				}
			}
			return attr
		},
	})
	return slog.New(handler)
}
