package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// 存储驱动类型。不同驱动的请求地址与参数结构不同，由配置跟随模型/站点决定。
const (
	DriverLocal = "local"
	DriverMinIO = "minio"
	DriverOSS   = "oss"
	DriverCOS   = "cos"
	DriverQiniu = "qiniu"
	DriverFTP   = "ftp"
)

// Config 运行时存储配置（含明文密钥，仅在内存中使用，不落库）。
type Config struct {
	Driver        string `json:"driver"`
	Endpoint      string `json:"endpoint,omitempty"`
	Region        string `json:"region,omitempty"`
	Bucket        string `json:"bucket,omitempty"`
	AccessKey     string `json:"accessKey,omitempty"`
	SecretKey     string `json:"secretKey,omitempty"`
	UseSSL        bool   `json:"useSSL,omitempty"`
	PublicBaseURL string `json:"publicBaseURL,omitempty"`
	// FTP 专属字段。
	FTPHost   string `json:"ftpHost,omitempty"`
	FTPPort   int    `json:"ftpPort,omitempty"`
	FTPUser   string `json:"ftpUser,omitempty"`
	FTPPass   string `json:"ftpPass,omitempty"`
	FTPPrefix string `json:"ftpPrefix,omitempty"`
}

// IsEmpty 未配置任何存储驱动。
func (c Config) IsEmpty() bool {
	return strings.TrimSpace(c.Driver) == ""
}

// Fingerprint 配置指纹，用于缓存命中判断：配置变化即重建驱动实例。
func (c Config) Fingerprint() string {
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// s3Endpoint 为 OSS / COS / 七牛推导 S3 兼容访问地址；显式配置 Endpoint 时优先使用。
func s3Endpoint(driver, region, endpoint string) string {
	if ep := strings.TrimSpace(endpoint); ep != "" {
		return ep
	}
	region = strings.TrimSpace(region)
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case DriverOSS:
		return "s3.oss-" + region + ".aliyuncs.com"
	case DriverCOS:
		return "cos." + region + ".myqcloud.com"
	case DriverQiniu:
		return "s3." + region + ".qiniucs.com"
	}
	return ""
}
