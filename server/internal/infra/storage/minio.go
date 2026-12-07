package storage

import (
	"context"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// s3Storage S3 兼容对象存储（MinIO / 阿里 OSS / 腾讯云 COS / 七牛云 等）。
type s3Storage struct {
	client    *minio.Client
	bucket    string
	publicURL string
}

// NewMinIO 兼容旧的全局配置构造（启动期），会检查并自动创建 bucket。
func NewMinIO(endpoint, accessKey, secretKey, bucket string, useSSL bool, publicURL string) (*s3Storage, error) {
	st, err := newS3Client(endpoint, accessKey, secretKey, bucket, useSSL, publicURL, minio.BucketLookupAuto)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	exists, err := st.client.BucketExists(ctx, bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		if err := st.client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// newS3 按运行时配置构造 S3 客户端，不做 bucket 存在性检查（云存储桶由控制台创建）。
// lookup 控制寻址风格：OSS/COS/七牛要求虚拟主机风格（DNS）。
func newS3(cfg Config, lookup minio.BucketLookupType) (*s3Storage, error) {
	endpoint := s3Endpoint(cfg.Driver, cfg.Region, cfg.Endpoint)
	if endpoint == "" {
		return nil, errors.New("S3 存储缺少 endpoint 或 region 配置")
	}
	if cfg.Bucket == "" {
		return nil, errors.New("S3 存储缺少 bucket 配置")
	}
	return newS3Client(endpoint, cfg.AccessKey, cfg.SecretKey, cfg.Bucket, resolveSSL(endpoint, cfg.UseSSL), cfg.PublicBaseURL, lookup)
}

func newS3Client(endpoint, accessKey, secretKey, bucket string, useSSL bool, publicURL string, lookup minio.BucketLookupType) (*s3Storage, error) {
	host := endpoint
	if strings.HasPrefix(host, "https://") {
		host = strings.TrimPrefix(host, "https://")
		useSSL = true
	} else if strings.HasPrefix(host, "http://") {
		host = strings.TrimPrefix(host, "http://")
		useSSL = false
	}
	client, err := minio.New(host, &minio.Options{
		Creds:        credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure:       useSSL,
		BucketLookup: lookup,
	})
	if err != nil {
		return nil, err
	}
	return &s3Storage{client: client, bucket: bucket, publicURL: strings.TrimRight(strings.TrimSpace(publicURL), "/")}, nil
}

func resolveSSL(endpoint string, configured bool) bool {
	if strings.HasPrefix(endpoint, "http://") {
		return false
	}
	if strings.HasPrefix(endpoint, "https://") {
		return true
	}
	return configured
}

func (s *s3Storage) Put(ctx context.Context, path string, r io.Reader, size int64, contentType string) error {
	_, err := s.client.PutObject(ctx, s.bucket, strings.TrimPrefix(path, "/"), r, size, minio.PutObjectOptions{ContentType: contentType})
	return err
}

func (s *s3Storage) Get(ctx context.Context, path string) (io.ReadCloser, error) {
	return s.client.GetObject(ctx, s.bucket, strings.TrimPrefix(path, "/"), minio.GetObjectOptions{})
}

func (s *s3Storage) Delete(ctx context.Context, path string) error {
	return s.client.RemoveObject(ctx, s.bucket, strings.TrimPrefix(path, "/"), minio.RemoveObjectOptions{})
}

func (s *s3Storage) URL(ctx context.Context, path string, ttl time.Duration) (string, error) {
	key := strings.TrimPrefix(path, "/")
	if s.publicURL != "" {
		return s.publicURL + "/" + key, nil
	}
	if ttl <= 0 {
		ttl = time.Hour
	}
	u, err := s.client.PresignedGetObject(ctx, s.bucket, key, ttl, url.Values{})
	if err != nil {
		return "", err
	}
	return u.String(), nil
}
