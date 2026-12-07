package storage

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/minio/minio-go/v7"
)

// Storage 对象存储接口，隔离 local / s3 / ftp 差异。
type Storage interface {
	Put(ctx context.Context, path string, r io.Reader, size int64, contentType string) error
	Get(ctx context.Context, path string) (io.ReadCloser, error)
	Delete(ctx context.Context, path string) error
	URL(ctx context.Context, path string, ttl time.Duration) (string, error)
}

// Build 按运行时配置构建存储适配器（支持本机 / MinIO / 阿里 OSS / 腾讯云 COS / 七牛云 / FTP）。
func Build(cfg Config) (Storage, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Driver)) {
	case "", DriverLocal:
		return NewLocal("", cfg.PublicBaseURL), nil
	case DriverMinIO:
		return newS3(cfg, minio.BucketLookupAuto)
	case DriverOSS, DriverCOS, DriverQiniu:
		// 云对象存储要求虚拟主机风格寻址。
		return newS3(cfg, minio.BucketLookupDNS)
	case DriverFTP:
		return NewFTP(cfg), nil
	default:
		return nil, fmt.Errorf("不支持的存储驱动: %s", cfg.Driver)
	}
}

// New 兼容启动期全局配置（来自 config 文件 / 环境变量）。
func New(cfg config.StorageConfig) (Storage, error) {
	if cfg.Driver == "minio" {
		return NewMinIO(cfg.Endpoint, cfg.AccessKey, cfg.SecretKey, cfg.Bucket, cfg.UseSSL, cfg.PublicBaseURL)
	}
	return NewLocal(cfg.LocalRoot, cfg.PublicBaseURL), nil
}
