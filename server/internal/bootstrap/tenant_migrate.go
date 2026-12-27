package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
)

// TenantMigrationResult 单个独立租户库的迁移结果。
type TenantMigrationResult struct {
	TenantCode string
	Mode       string
	Applied    int
}

// MigrateTenantDatabases 为已开户的独立库/Schema 租户补齐缺失迁移。
// 服务启动与 csctl migrate --all 共用该枚举逻辑，避免手动升级遗漏租户库。
func MigrateTenantDatabases(ctx context.Context, c *Container, apply bool) ([]TenantMigrationResult, error) {
	var tenants []tenant.Tenant
	if err := c.DB.WithContext(ctx).
		Where("isolation_mode IN ?", []string{tenant.ModeSchema, tenant.ModeDatabase}).
		Find(&tenants).Error; err != nil {
		return nil, fmt.Errorf("list tenants for migration: %w", err)
	}
	modules := c.Registry.Modules()
	results := make([]TenantMigrationResult, 0, len(tenants))
	for _, t := range tenants {
		tc := &core.TenantContext{
			ID: t.ID, Code: t.Code, Name: t.Name,
			Mode: t.IsolationMode, AIMode: t.AIMode, DBKey: t.SchemaName,
		}
		if t.IsolationMode == tenant.ModeDatabase {
			if strings.TrimSpace(t.DBDSNEnc) == "" {
				continue
			}
			dsn, err := c.Cipher.Decrypt(t.DBDSNEnc)
			if err != nil {
				return results, fmt.Errorf("decrypt tenant %s dsn: %w", t.Code, err)
			}
			tc.DSN = dsn
		}
		db, err := c.Router.For(tc)
		if err != nil {
			return results, fmt.Errorf("open tenant %s database: %w", t.Code, err)
		}
		count, err := database.Migrate(ctx, db, modules, apply)
		if err != nil {
			return results, fmt.Errorf("migrate tenant %s database: %w", t.Code, err)
		}
		results = append(results, TenantMigrationResult{TenantCode: t.Code, Mode: t.IsolationMode, Applied: count})
		if count > 0 {
			slog.Info("tenant migrations applied", "tenant", t.Code, "count", count)
		}
	}
	return results, nil
}

// migrateTenantDatabases 为已开户的独立库/Schema 租户补齐缺失迁移。
// 租户库只在开户时迁移，新增字段或表后旧租户库会落后，导致查询报“no column”。
func (a *App) migrateTenantDatabases(ctx context.Context) error {
	_, err := MigrateTenantDatabases(ctx, a.container, a.container.Config.AutoMigrate)
	return err
}
