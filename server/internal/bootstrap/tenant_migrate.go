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

// migrateTenantDatabases 为已开户的独立库/Schema 租户补齐缺失迁移。
// 租户库只在开户时迁移，新增字段或表后旧租户库会落后，导致查询报“no column”。
func (a *App) migrateTenantDatabases(ctx context.Context) error {
	c := a.container
	var tenants []tenant.Tenant
	if err := c.DB.WithContext(ctx).
		Where("isolation_mode IN ?", []string{tenant.ModeSchema, tenant.ModeDatabase}).
		Find(&tenants).Error; err != nil {
		return fmt.Errorf("list tenants for migration: %w", err)
	}
	modules := c.Registry.Modules()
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
				return fmt.Errorf("decrypt tenant %s dsn: %w", t.Code, err)
			}
			tc.DSN = dsn
		}
		db, err := c.Router.For(tc)
		if err != nil {
			return fmt.Errorf("open tenant %s database: %w", t.Code, err)
		}
		count, err := database.Migrate(ctx, db, modules, c.Config.AutoMigrate)
		if err != nil {
			return fmt.Errorf("migrate tenant %s database: %w", t.Code, err)
		}
		if count > 0 {
			slog.Info("tenant migrations applied", "tenant", t.Code, "count", count)
		}
	}
	return nil
}
