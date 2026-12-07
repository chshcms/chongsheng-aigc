package config_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/chongsheng-aigc/server/internal/config"
)

func TestLoadDefaults(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Env != "dev" {
		t.Fatalf("env = %q, want dev", cfg.Env)
	}
	if !cfg.AutoMigrate {
		t.Fatal("auto_migrate should default to true")
	}
	if cfg.HTTP.Addr != ":8080" {
		t.Fatalf("http.addr = %q", cfg.HTTP.Addr)
	}
	if len(cfg.HTTP.CORSOrigins) == 0 || cfg.HTTP.CORSOrigins[0] != "http://localhost:5173" {
		t.Fatalf("unexpected cors origins %v", cfg.HTTP.CORSOrigins)
	}
	if cfg.DB.Driver != "sqlite" || cfg.DB.DSN == "" {
		t.Fatalf("unexpected db config %+v", cfg.DB)
	}
	if cfg.Redis.Enabled() {
		t.Fatal("redis should be disabled by default")
	}
	if cfg.JWT.Issuer != "chongsheng-aigc" {
		t.Fatalf("jwt.issuer = %q", cfg.JWT.Issuer)
	}
	if cfg.Storage.Driver != "local" || cfg.Storage.LocalRoot != "data/storage" {
		t.Fatalf("unexpected storage config %+v", cfg.Storage)
	}
	if cfg.Log.Level != "info" {
		t.Fatalf("log.level = %q", cfg.Log.Level)
	}
	if cfg.Tenant.DefaultCode != "demo" {
		t.Fatalf("tenant.default_code = %q", cfg.Tenant.DefaultCode)
	}
	if _, err := cfg.MasterKeyBytes(); err != nil {
		t.Fatalf("default master key invalid: %v", err)
	}
}

func TestLoadEnvOverride(t *testing.T) {
	secret := strings.Repeat("s", 40)
	t.Setenv("CS_HTTP_ADDR", ":9090")
	t.Setenv("CS_DB_DRIVER", "postgres")
	t.Setenv("CS_DB_DSN", "postgres://localhost/demo")
	t.Setenv("CS_JWT_SECRET", secret)
	t.Setenv("CS_STORAGE_DRIVER", "minio")
	t.Setenv("CS_AUTO_MIGRATE", "false")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.HTTP.Addr != ":9090" {
		t.Fatalf("http.addr = %q", cfg.HTTP.Addr)
	}
	if cfg.DB.Driver != "postgres" || cfg.DB.DSN != "postgres://localhost/demo" {
		t.Fatalf("unexpected db config %+v", cfg.DB)
	}
	if cfg.JWT.Secret != secret {
		t.Fatal("jwt secret not overridden from env")
	}
	if cfg.Storage.Driver != "minio" {
		t.Fatalf("storage.driver = %q", cfg.Storage.Driver)
	}
	if cfg.AutoMigrate {
		t.Fatal("auto_migrate should be overridden to false")
	}
}

func TestLoadCORSOriginsEnv(t *testing.T) {
	t.Setenv("CS_HTTP_CORS_ORIGINS", " https://a.example.com , ,https://b.example.com/ ")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := []string{"https://a.example.com", "https://b.example.com/"}
	if len(cfg.HTTP.CORSOrigins) != len(want) {
		t.Fatalf("origins = %v, want %v", cfg.HTTP.CORSOrigins, want)
	}
	for i := range want {
		if cfg.HTTP.CORSOrigins[i] != want[i] {
			t.Fatalf("origins = %v, want %v", cfg.HTTP.CORSOrigins, want)
		}
	}
}

func TestLoadInvalidConfig(t *testing.T) {
	t.Setenv("CS_DB_DRIVER", "oracle")
	if _, err := config.Load(); err == nil {
		t.Fatal("expected unsupported driver error")
	}
}

func TestValidate(t *testing.T) {
	valid := func() *config.Config {
		return &config.Config{
			DB:      config.DBConfig{Driver: "sqlite", DSN: "file:test.db"},
			JWT:     config.JWTConfig{Secret: strings.Repeat("k", 32)},
			Crypto:  config.CryptoConfig{MasterKey: strings.Repeat("m", 32)},
			Storage: config.StorageConfig{Driver: "local"},
		}
	}
	if err := valid().Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*config.Config)
	}{
		{"bad driver", func(c *config.Config) { c.DB.Driver = "oracle" }},
		{"empty dsn", func(c *config.Config) { c.DB.DSN = "  " }},
		{"short jwt", func(c *config.Config) { c.JWT.Secret = "short" }},
		{"empty master key", func(c *config.Config) { c.Crypto.MasterKey = "" }},
		{"bad master key", func(c *config.Config) { c.Crypto.MasterKey = "not-a-32-byte-key" }},
		{"bad storage driver", func(c *config.Config) { c.Storage.Driver = "oss" }},
	}
	for _, tc := range cases {
		cfg := valid()
		tc.mutate(cfg)
		if err := cfg.Validate(); err == nil {
			t.Fatalf("%s: expected validation error", tc.name)
		}
	}
}

func TestMasterKeyBytes(t *testing.T) {
	raw := strings.Repeat("a", 32)
	cfg := &config.Config{Crypto: config.CryptoConfig{MasterKey: raw}}
	got, err := cfg.MasterKeyBytes()
	if err != nil {
		t.Fatalf("raw key: %v", err)
	}
	if string(got) != raw {
		t.Fatal("raw key mismatch")
	}

	encoded := base64.StdEncoding.EncodeToString([]byte(raw))
	cfg = &config.Config{Crypto: config.CryptoConfig{MasterKey: " " + encoded + " "}}
	got, err = cfg.MasterKeyBytes()
	if err != nil {
		t.Fatalf("base64 key: %v", err)
	}
	if string(got) != raw {
		t.Fatal("base64 key mismatch")
	}

	for _, bad := range []string{"", "short", base64.StdEncoding.EncodeToString([]byte("16-bytes-key-123"))} {
		cfg = &config.Config{Crypto: config.CryptoConfig{MasterKey: bad}}
		if _, err := cfg.MasterKeyBytes(); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestRedisEnabled(t *testing.T) {
	if (config.RedisConfig{}).Enabled() {
		t.Fatal("empty addr should be disabled")
	}
	if (config.RedisConfig{Addr: "   "}).Enabled() {
		t.Fatal("blank addr should be disabled")
	}
	if !(config.RedisConfig{Addr: "localhost:6379"}).Enabled() {
		t.Fatal("addr should be enabled")
	}
}
