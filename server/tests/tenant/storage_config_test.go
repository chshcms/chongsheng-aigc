package tenant_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
)

// 用内存 SQLite + 真实 Cipher 验证站点附件存储配置的保存/读取/加解密/校验链路。
func TestStorageConfigSaveAndResolve(t *testing.T) {
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	cipher, err := core.NewCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	mod := tenant.NewModule(db, cipher)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Now().UTC()
	row := tenant.Tenant{ID: "t1", Code: "acme", Name: "Acme", AIMode: "platform", Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := db.WithContext(core.WithPlatform(context.Background())).Create(&row).Error; err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	ctx := core.WithTenant(context.Background(), &core.TenantContext{ID: "t1", Code: "acme", Name: "Acme"})

	// 1. 默认未配置 → 回退全局默认存储。
	v, err := mod.Service().StorageConfig(ctx)
	if err != nil {
		t.Fatalf("get default: %v", err)
	}
	if v.Driver != "" {
		t.Fatalf("default driver should be empty, got %q", v.Driver)
	}
	rc, err := mod.Service().ResolveStorage(ctx)
	if err != nil {
		t.Fatalf("resolve default: %v", err)
	}
	if !rc.IsEmpty() {
		t.Fatal("expected empty runtime config for fallback")
	}

	// 2. 保存为本机存储。
	v, err = mod.Service().SaveStorageConfig(ctx, tenant.StorageConfigInput{Driver: tenant.StorageDriverLocal})
	if err != nil {
		t.Fatalf("save local: %v", err)
	}
	if v.Driver != tenant.StorageDriverLocal {
		t.Fatalf("unexpected driver: %q", v.Driver)
	}
	rc, err = mod.Service().ResolveStorage(ctx)
	if err != nil || rc.Driver != tenant.StorageDriverLocal {
		t.Fatalf("resolve local: %+v err=%v", rc, err)
	}

	// 3. 保存 OSS 完整配置：密钥应加密落库，回读不泄露明文，ResolveStorage 能解密。
	v, err = mod.Service().SaveStorageConfig(ctx, tenant.StorageConfigInput{
		Driver: tenant.StorageDriverOSS, Endpoint: "https://oss-cn-hangzhou.aliyuncs.com", Bucket: "bkt", AccessKey: "ak",
		SecretKey: "super-secret", UseSSL: true, PublicBaseURL: "https://cdn.example.com",
	})
	if err != nil {
		t.Fatalf("save oss: %v", err)
	}
	if !v.HasSecret {
		t.Fatal("hasSecret should be true after saving secret")
	}
	rc, err = mod.Service().ResolveStorage(ctx)
	if err != nil {
		t.Fatalf("resolve oss: %v", err)
	}
	if rc.Driver != tenant.StorageDriverOSS || rc.Endpoint != "https://oss-cn-hangzhou.aliyuncs.com" || rc.Bucket != "bkt" || rc.AccessKey != "ak" {
		t.Fatalf("unexpected runtime config: %+v", rc)
	}
	if rc.SecretKey != "super-secret" {
		t.Fatalf("decrypted secret mismatch: %q", rc.SecretKey)
	}

	// 持久化数据中不得包含明文密钥。
	var raw string
	if err := db.WithContext(core.WithPlatform(ctx)).Model(&tenant.Tenant{}).Where("id = ?", "t1").
		Pluck("site_config_json", &raw).Error; err != nil {
		t.Fatalf("pluck config: %v", err)
	}
	var persisted tenant.SiteConfig
	if err := json.Unmarshal([]byte(raw), &persisted); err != nil {
		t.Fatalf("unmarshal persisted: %v", err)
	}
	if persisted.Storage.SecretKey != "" || persisted.Storage.SecretEnc == "" {
		t.Fatalf("plaintext secret leaked or missing ciphertext: secretKey=%q secretEnc=%q",
			persisted.Storage.SecretKey, persisted.Storage.SecretEnc)
	}

	// 4. 同驱动再次保存但不提交密钥 → 保留已加密密钥。
	v, err = mod.Service().SaveStorageConfig(ctx, tenant.StorageConfigInput{
		Driver: tenant.StorageDriverOSS, Endpoint: "https://oss-cn-hangzhou.aliyuncs.com", Bucket: "bkt", AccessKey: "ak2",
	})
	if err != nil {
		t.Fatalf("re-save oss: %v", err)
	}
	if !v.HasSecret {
		t.Fatal("secret should be preserved when not resubmitted")
	}
	rc, err = mod.Service().ResolveStorage(ctx)
	if err != nil || rc.SecretKey != "super-secret" || rc.AccessKey != "ak2" {
		t.Fatalf("preserved secret lost: %+v err=%v", rc, err)
	}

	// 5. 残缺 OSS 配置 → 拒绝。
	if _, err := mod.Service().SaveStorageConfig(ctx, tenant.StorageConfigInput{Driver: tenant.StorageDriverOSS, AccessKey: "ak"}); err == nil {
		t.Fatal("incomplete oss config should be rejected")
	} else if core.AsAppError(err).Code != core.CodeBadRequest {
		t.Fatalf("expected bad request, got %v", err)
	}

	// 6. 切换到 FTP 时清空旧驱动密钥；不提交 FTP 密码应被拒绝。
	if _, err := mod.Service().SaveStorageConfig(ctx, tenant.StorageConfigInput{
		Driver: tenant.StorageDriverFTP, FTPHost: "h", FTPUser: "u", PublicBaseURL: "https://f.example.com",
	}); err == nil {
		t.Fatal("ftp without password should be rejected")
	}
	v, err = mod.Service().SaveStorageConfig(ctx, tenant.StorageConfigInput{
		Driver: tenant.StorageDriverFTP, FTPHost: "h", FTPUser: "u", FTPPass: "ftp-pass", FTPPort: 21,
		PublicBaseURL: "https://f.example.com",
	})
	if err != nil {
		t.Fatalf("save ftp: %v", err)
	}
	if !v.HasFtpPass {
		t.Fatal("hasFtpPass should be true")
	}
	rc, err = mod.Service().ResolveStorage(ctx)
	if err != nil {
		t.Fatalf("resolve ftp: %v", err)
	}
	if rc.Driver != tenant.StorageDriverFTP || rc.FTPPass != "ftp-pass" {
		t.Fatalf("unexpected ftp runtime config: %+v", rc)
	}
	if rc.SecretKey != "" {
		t.Fatalf("oss secret leaked into ftp config: %q", rc.SecretKey)
	}

	// 7. 清空驱动 → 重新回退全局默认。
	if _, err := mod.Service().SaveStorageConfig(ctx, tenant.StorageConfigInput{Driver: ""}); err != nil {
		t.Fatalf("reset: %v", err)
	}
	rc, err = mod.Service().ResolveStorage(ctx)
	if err != nil || !rc.IsEmpty() {
		t.Fatalf("expected fallback after reset: %+v err=%v", rc, err)
	}
}

// 平台存储与租户存储隔离：总后台请求使用平台配置，站点请求使用站点配置；
// /api/media 中转按对象路径命名空间解析，历史无命名空间路径按请求上下文解析。
func TestPlatformStorageIsolation(t *testing.T) {
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared"
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: dsn})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	cipher, err := core.NewCipher([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	mod := tenant.NewModule(db, cipher)
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	now := time.Now().UTC()
	row := tenant.Tenant{ID: "T1", Code: "acme", Name: "Acme", AIMode: "platform", Status: "active", CreatedAt: now, UpdatedAt: now}
	if err := db.WithContext(core.WithPlatform(context.Background())).Create(&row).Error; err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	tenantCtx := core.WithTenant(context.Background(), &core.TenantContext{ID: "T1", Code: "acme", Name: "Acme"})
	if _, err := mod.Service().SaveStorageConfig(tenantCtx, tenant.StorageConfigInput{
		Driver: tenant.StorageDriverOSS, Endpoint: "https://oss-cn-hangzhou.aliyuncs.com", Bucket: "tenant-bkt", AccessKey: "ak",
		SecretKey: "tenant-secret",
	}); err != nil {
		t.Fatalf("save tenant storage: %v", err)
	}
	if _, err := mod.Service().SavePlatformStorageConfig(core.WithPlatform(context.Background()), tenant.StorageConfigInput{
		Driver: tenant.StorageDriverLocal, PublicBaseURL: "https://cdn.platform.example.com",
	}); err != nil {
		t.Fatalf("save platform storage: %v", err)
	}

	// 平台请求即使带默认租户上下文，也必须使用平台存储配置。
	platformCtx := core.WithTenant(
		core.WithAuth(context.Background(), &core.AuthContext{SubjectType: core.SubjectPlatform}),
		&core.TenantContext{ID: "T1", Code: "acme", Name: "Acme"},
	)
	rc, err := mod.Service().ResolveStorage(platformCtx)
	if err != nil || rc.Driver != tenant.StorageDriverLocal || rc.PublicBaseURL != "https://cdn.platform.example.com" {
		t.Fatalf("platform request should use platform storage: %+v err=%v", rc, err)
	}

	// 站点请求使用站点存储配置。
	memberCtx := core.WithTenant(
		core.WithAuth(context.Background(), &core.AuthContext{SubjectType: core.SubjectMember, TenantID: "T1"}),
		&core.TenantContext{ID: "T1", Code: "acme", Name: "Acme"},
	)
	rc, err = mod.Service().ResolveStorage(memberCtx)
	if err != nil || rc.Driver != tenant.StorageDriverOSS || rc.Bucket != "tenant-bkt" || rc.SecretKey != "tenant-secret" {
		t.Fatalf("tenant request should use tenant storage: %+v err=%v", rc, err)
	}

	// 中转按路径命名空间解析：platform/ 用平台配置，tenants/{id}/ 用该租户配置。
	rc, err = mod.Service().ResolveStorageForObject(context.Background(), "platform/templates/images/202601/a.png")
	if err != nil || rc.Driver != tenant.StorageDriverLocal {
		t.Fatalf("platform object should use platform storage: %+v err=%v", rc, err)
	}
	rc, err = mod.Service().ResolveStorageForObject(context.Background(), "tenants/t1/ai/image/202601/a.png")
	if err != nil || rc.Driver != tenant.StorageDriverOSS || rc.Bucket != "tenant-bkt" {
		t.Fatalf("tenant object should use tenant storage: %+v err=%v", rc, err)
	}
	// 插件文件路径中的租户片段是小写，需忽略大小写匹配到租户存储配置。
	rc, err = mod.Service().ResolveStorageForObject(context.Background(), "plugins/t1/demo/202601/a.png")
	if err != nil || rc.Driver != tenant.StorageDriverOSS || rc.Bucket != "tenant-bkt" {
		t.Fatalf("plugin object should use tenant storage case-insensitively: %+v err=%v", rc, err)
	}
}
