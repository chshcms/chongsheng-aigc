package obs_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/infra/obs"
)

func TestInitLoggerLevels(t *testing.T) {
	cases := []struct {
		level     string
		want      slog.Level
		enabledAt slog.Level
		disabled  slog.Level
	}{
		{"debug", slog.LevelDebug, slog.LevelDebug, 0},
		{"WARN", slog.LevelWarn, slog.LevelWarn, slog.LevelInfo},
		{"error", slog.LevelError, slog.LevelError, slog.LevelWarn},
		{"info", slog.LevelInfo, slog.LevelInfo, slog.LevelDebug},
		{"", slog.LevelInfo, slog.LevelInfo, slog.LevelDebug},
	}
	for _, tc := range cases {
		logger := obs.InitLogger(tc.level)
		if logger == nil {
			t.Fatalf("level %q: nil logger", tc.level)
		}
		if slog.Default() != logger {
			t.Fatalf("level %q: default logger not replaced", tc.level)
		}
		if !logger.Enabled(context.Background(), tc.want) {
			t.Fatalf("level %q: expected level %v enabled", tc.level, tc.want)
		}
		if tc.disabled != 0 && logger.Enabled(context.Background(), tc.disabled) {
			t.Fatalf("level %q: expected level %v disabled", tc.level, tc.disabled)
		}
	}
}

func TestInitLoggerWritesJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create temp: %v", err)
	}
	old := os.Stdout
	os.Stdout = f
	t.Cleanup(func() {
		os.Stdout = old
		_ = f.Close()
	})

	logger := obs.InitLogger("info")
	logger.Info("hello", "k", "v")

	if err := f.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	body := string(data)
	for _, want := range []string{`"msg":"hello"`, `"level":"INFO"`, `"k":"v"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("log output missing %q: %s", want, body)
		}
	}
}
