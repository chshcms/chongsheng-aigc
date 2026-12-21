package sdk

import (
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/spf13/viper"
)

var (
	pluginConfigOnce  sync.Once
	pluginConfigViper *viper.Viper
)

// loadPluginConfig 读取主框架配置（default.yaml → {env}.yaml）并绑定 CS_ 前缀环境变量。
// 宿主已把常用配置通过环境变量注入子进程，因此配置文件可不存在；纯环境变量同样可用。
func loadPluginConfig() *viper.Viper {
	v := viper.New()
	v.SetEnvPrefix("CS")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	v.SetConfigType("yaml")
	if fp := strings.TrimSpace(os.Getenv("CS_CONFIG_FILE")); fp != "" {
		v.SetConfigFile(fp)
		_ = v.ReadInConfig()
		return v
	}
	for _, dir := range []string{
		"./config", "../config", "../../config", "../../../config", "../../../../config",
		"server/config", "/app/config", ".",
	} {
		v.AddConfigPath(dir)
	}
	v.SetConfigName("default")
	if err := v.ReadInConfig(); err == nil {
		env := strings.TrimSpace(os.Getenv("CS_ENV"))
		if env == "" {
			env = "dev"
		}
		v.SetConfigName(env)
		_ = v.MergeInConfig()
	}
	return v
}

// ConfigString 读取插件可用的配置项，优先级：CS_ 环境变量 > 配置文件。
// 例如 configKey "media.ffmpeg_path" 对应环境变量 CS_MEDIA_FFMPEG_PATH。
func ConfigString(configKey string) string {
	pluginConfigOnce.Do(func() {
		pluginConfigViper = loadPluginConfig()
	})
	if pluginConfigViper == nil {
		return ""
	}
	return strings.TrimSpace(pluginConfigViper.GetString(configKey))
}

// ResolveExecutable 解析外部命令行工具路径，优先级：
// 环境变量 / 配置文件中的配置路径（configKey）> 配置值按命令名从 PATH 查找 > 系统 PATH 中的 fallbackName。
// 找不到可用路径时返回 fallbackName，交由 exec 报出可读错误。
func ResolveExecutable(configKey, fallbackName string) string {
	configured := ConfigString(configKey)
	if configured != "" {
		if info, err := os.Stat(configured); err == nil && !info.IsDir() {
			return configured
		}
		if resolved, err := exec.LookPath(configured); err == nil {
			return resolved
		}
	}
	if resolved, err := exec.LookPath(fallbackName); err == nil {
		return resolved
	}
	return fallbackName
}

// ResolveFFmpeg 返回 ffmpeg 可执行文件路径：
// CS_MEDIA_FFMPEG_PATH / media.ffmpeg_path > 系统 PATH 中的 ffmpeg。
func ResolveFFmpeg() string {
	return ResolveExecutable("media.ffmpeg_path", "ffmpeg")
}

// ResolveFFprobe 返回 ffprobe 可执行文件路径：
// CS_MEDIA_FFPROBE_PATH / media.ffprobe_path > 系统 PATH 中的 ffprobe。
func ResolveFFprobe() string {
	return ResolveExecutable("media.ffprobe_path", "ffprobe")
}
