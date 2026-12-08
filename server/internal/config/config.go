package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// 开发环境默认密钥：仅用于本地开箱即用，生产环境启动时必须覆盖。
const (
	DefaultJWTSecret = "dev-only-secret-please-change-32bytes!"
	DefaultMasterKey = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
	defaultAdminPass = "Admin@123456"
)

type Config struct {
	Env         string        `mapstructure:"env"`
	AutoMigrate bool          `mapstructure:"auto_migrate"`
	HTTP        HTTPConfig    `mapstructure:"http"`
	DB          DBConfig      `mapstructure:"db"`
	Redis       RedisConfig   `mapstructure:"redis"`
	JWT         JWTConfig     `mapstructure:"jwt"`
	Crypto      CryptoConfig  `mapstructure:"crypto"`
	Storage     StorageConfig `mapstructure:"storage"`
	Log         LogConfig     `mapstructure:"log"`
	OTel        OTelConfig    `mapstructure:"otel"`
	Tenant      TenantConfig  `mapstructure:"tenant"`
	Media       MediaConfig   `mapstructure:"media"`
}

// MediaConfig 音视频处理工具与合规水印依赖的路径；留空时使用内置默认值。
type MediaConfig struct {
	FFmpegPath  string `mapstructure:"ffmpeg_path"`
	FFProbePath string `mapstructure:"ffprobe_path"`
	// WatermarkFontPath 水印渲染使用的中文字体文件，留空时使用内置字体或系统字体。
	WatermarkFontPath string `mapstructure:"watermark_font_path"`
}

type HTTPConfig struct {
	Addr        string   `mapstructure:"addr"`
	CORSOrigins []string `mapstructure:"cors_origins"`
}

type DBConfig struct {
	Driver string `mapstructure:"driver"`
	DSN    string `mapstructure:"dsn"`
}

type RedisConfig struct {
	Addr     string `mapstructure:"addr"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

func (r RedisConfig) Enabled() bool { return strings.TrimSpace(r.Addr) != "" }

type JWTConfig struct {
	Secret     string        `mapstructure:"secret"`
	AccessTTL  time.Duration `mapstructure:"access_ttl"`
	RefreshTTL time.Duration `mapstructure:"refresh_ttl"`
	Issuer     string        `mapstructure:"issuer"`
}

type CryptoConfig struct {
	MasterKey string `mapstructure:"master_key"`
}

type StorageConfig struct {
	Driver        string `mapstructure:"driver"`
	LocalRoot     string `mapstructure:"local_root"`
	Endpoint      string `mapstructure:"endpoint"`
	AccessKey     string `mapstructure:"access_key"`
	SecretKey     string `mapstructure:"secret_key"`
	Bucket        string `mapstructure:"bucket"`
	UseSSL        bool   `mapstructure:"use_ssl"`
	PublicBaseURL string `mapstructure:"public_base_url"`
}

type LogConfig struct {
	Level string `mapstructure:"level"`
}

type OTelConfig struct {
	Endpoint string `mapstructure:"endpoint"`
}

type TenantConfig struct {
	DefaultCode   string `mapstructure:"default_code"`
	SelfRegister  bool   `mapstructure:"self_register"`
	AdminPassword string `mapstructure:"admin_password"`
}

// 系统更新固定读取官方 Gitee Releases，不提供配置项。

// Load 加载配置：default.yaml → {env}.yaml → 环境变量（CS_ 前缀，最高优先级）。
func Load() (*Config, error) {
	v := viper.New()
	setDefaults(v)

	v.SetEnvPrefix("CS")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	v.SetConfigName("default")
	v.SetConfigType("yaml")
	for _, dir := range []string{"./config", "../config", "/app/config"} {
		v.AddConfigPath(dir)
	}
	if err := v.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) {
			return nil, fmt.Errorf("read default config: %w", err)
		}
	}

	env := v.GetString("env")
	if env == "" {
		env = "dev"
	}
	v.SetConfigName(env)
	if err := v.MergeInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) {
			return nil, fmt.Errorf("read %s config: %w", env, err)
		}
	}

	cfg := &Config{}
	if err := v.Unmarshal(cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	cfg.Env = env

	if raw := os.Getenv("CS_HTTP_CORS_ORIGINS"); raw != "" {
		cfg.HTTP.CORSOrigins = splitAndTrim(raw)
	}
	if cfg.HTTP.Addr == "" {
		cfg.HTTP.Addr = ":8080"
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func splitAndTrim(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// Validate 启动期配置校验。
func (c *Config) Validate() error {
	switch c.DB.Driver {
	case "postgres", "mysql", "sqlite":
	default:
		return fmt.Errorf("unsupported db driver %q", c.DB.Driver)
	}
	if strings.TrimSpace(c.DB.DSN) == "" {
		return errors.New("db.dsn is required")
	}
	if len(c.JWT.Secret) < 32 {
		return errors.New("jwt.secret must be at least 32 bytes")
	}
	if _, err := c.MasterKeyBytes(); err != nil {
		return err
	}
	switch c.Storage.Driver {
	case "local", "minio":
	default:
		return fmt.Errorf("unsupported storage driver %q", c.Storage.Driver)
	}
	// 生产环境禁止沿用开发默认密钥/初始口令，避免使用仓库内公开值即可伪造令牌或登录后台。
	if c.IsProd() {
		if c.JWT.Secret == DefaultJWTSecret {
			return errors.New("生产环境禁止使用默认 jwt.secret，请通过 CS_JWT_SECRET 配置随机密钥")
		}
		if strings.TrimSpace(c.Crypto.MasterKey) == DefaultMasterKey {
			return errors.New("生产环境禁止使用默认 crypto.master_key，请通过 CS_CRYPTO_MASTER_KEY 配置新的 32 字节主密钥")
		}
		if pwd := strings.TrimSpace(c.Tenant.AdminPassword); pwd == "" || pwd == defaultAdminPass {
			return errors.New("生产环境必须通过 tenant.admin_password 配置站点管理员初始口令，且不能使用默认值")
		}
	}
	return nil
}

// IsProd 是否生产环境。
func (c *Config) IsProd() bool {
	return c.Env == "prod" || c.Env == "production"
}

// MasterKeyBytes 解析 32 字节主密钥。
func (c *Config) MasterKeyBytes() ([]byte, error) {
	raw := strings.TrimSpace(c.Crypto.MasterKey)
	if raw == "" {
		return nil, errors.New("crypto.master_key is required")
	}
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if len(raw) == 32 {
		return []byte(raw), nil
	}
	return nil, errors.New("crypto.master_key must be 32 bytes or base64 of 32 bytes")
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("env", "dev")
	v.SetDefault("auto_migrate", true)

	v.SetDefault("http.addr", ":8080")
	v.SetDefault("http.cors_origins", []string{"http://localhost:5173"})

	v.SetDefault("db.driver", "sqlite")
	v.SetDefault("db.dsn", "file:data/chongsheng.db?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")

	v.SetDefault("redis.addr", "")
	v.SetDefault("redis.password", "")
	v.SetDefault("redis.db", 0)

	v.SetDefault("jwt.secret", DefaultJWTSecret)
	v.SetDefault("jwt.access_ttl", "2h")
	v.SetDefault("jwt.refresh_ttl", "336h")
	v.SetDefault("jwt.issuer", "chongsheng-aigc")

	v.SetDefault("crypto.master_key", DefaultMasterKey)

	v.SetDefault("storage.driver", "local")
	v.SetDefault("storage.local_root", "data/storage")
	v.SetDefault("storage.bucket", "chongsheng")
	v.SetDefault("storage.use_ssl", false)

	v.SetDefault("log.level", "info")
	v.SetDefault("otel.endpoint", "")
	v.SetDefault("tenant.default_code", "demo")
	v.SetDefault("tenant.self_register", false)

	// 音视频合规水印依赖 ffmpeg / ffprobe，可配置绝对路径或命令名。
	v.SetDefault("media.ffmpeg_path", "")
	v.SetDefault("media.ffprobe_path", "")
	v.SetDefault("media.watermark_font_path", "")
}
