package obs

import (
	"log/slog"
	"os"
	"strings"
)

// InitLogger 初始化结构化日志（JSON）。
func InitLogger(level string) *slog.Logger {
	var lv slog.Level
	switch strings.ToLower(level) {
	case "debug":
		lv = slog.LevelDebug
	case "warn":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lv})
	logger := slog.New(handler)
	slog.SetDefault(logger)
	return logger
}
