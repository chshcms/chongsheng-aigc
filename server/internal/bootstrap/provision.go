package bootstrap

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/module/decoration"
	"github.com/chongsheng-aigc/server/internal/module/iam"
	"github.com/chongsheng-aigc/server/internal/module/tenant"
	"gorm.io/gorm"
)

// tenantProvisioner 三模式开户执行器：建库/建 Schema → 迁移 → 初始化管理员。
type tenantProvisioner struct {
	base    *gorm.DB
	cfg     *config.Config
	modules []core.Module
	router  *database.Router
	cipher  *core.Cipher
	perms   []core.Permission
}

func (p *tenantProvisioner) Provision(ctx context.Context, t *tenant.Tenant, adminPhone, adminPassword string) (string, string, error) {
	target := p.base
	schemaName := ""
	dsnEnc := ""
	var tc *core.TenantContext

	switch t.IsolationMode {
	case tenant.ModeShared:
		tc = &core.TenantContext{ID: t.ID, Code: t.Code, Mode: tenant.ModeShared}
	case tenant.ModeSchema:
		schemaName = t.SchemaName
		if schemaName == "" {
			schemaName = tenant.SchemaName(t.Code)
		}
		tc = &core.TenantContext{ID: t.ID, Code: t.Code, Mode: tenant.ModeSchema, DBKey: schemaName}
		db, err := p.router.For(tc)
		if err != nil {
			return "", "", err
		}
		if p.cfg.DB.Driver == "postgres" {
			if err := p.base.Exec("CREATE SCHEMA IF NOT EXISTS " + schemaName).Error; err != nil {
				return "", "", fmt.Errorf("create schema: %w", err)
			}
		}
		target = db
	case tenant.ModeDatabase:
		dsn, err := p.databaseDSN(t)
		if err != nil {
			return "", "", err
		}
		db, err := p.router.Pool("db:"+t.ID, dsn)
		if err != nil {
			return "", "", err
		}
		target = db
		tc = &core.TenantContext{ID: t.ID, Code: t.Code, Mode: tenant.ModeDatabase, DSN: dsn}
		enc, err := p.cipher.Encrypt(dsn)
		if err != nil {
			return "", "", err
		}
		dsnEnc = enc
	default:
		return "", "", fmt.Errorf("unsupported isolation mode %q", t.IsolationMode)
	}

	if _, err := database.Migrate(ctx, target, p.modules, true); err != nil {
		return "", "", fmt.Errorf("migrate tenant database: %w", err)
	}

	password := adminPassword
	if password == "" {
		password = p.cfg.Tenant.AdminPassword
	}
	adminEmail := ""
	if strings.TrimSpace(adminPhone) == "" {
		adminEmail = "admin@" + t.Code + ".local"
	}
	if err := iam.SeedTenant(ctx, target, iam.SeedTenantInput{
		TenantID:      t.ID,
		TenantCode:    t.Code,
		TenantName:    t.Name,
		Mode:          t.IsolationMode,
		AIMode:        t.AIMode,
		AdminPhone:    adminPhone,
		AdminEmail:    adminEmail,
		AdminPassword: password,
		Permissions:   p.perms,
	}); err != nil {
		return "", "", fmt.Errorf("seed tenant: %w", err)
	}
	// 新站点自动套用平台内置默认模板（PC/WAP），租户开通后即可看到完整装修效果。
	if err := decoration.SeedTenantDefaults(ctx, target, tc); err != nil {
		return "", "", fmt.Errorf("seed decoration defaults: %w", err)
	}
	return schemaName, dsnEnc, nil
}

// Deprovision 释放租户独占的 Schema/数据库资源；共享模式无需处理。
func (p *tenantProvisioner) Deprovision(_ context.Context, t *tenant.Tenant) error {
	switch t.IsolationMode {
	case tenant.ModeSchema:
		schema := t.SchemaName
		if schema == "" {
			schema = tenant.SchemaName(t.Code)
		}
		if p.router != nil {
			p.router.Remove("schema:" + schema)
		}
		switch p.cfg.DB.Driver {
		case "postgres":
			if err := p.base.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error; err != nil {
				return fmt.Errorf("drop schema: %w", err)
			}
		case "sqlite":
			return removeSQLiteDB(schema)
		}
	case tenant.ModeDatabase:
		if p.router != nil {
			p.router.Remove("db:" + t.ID)
		}
		switch p.cfg.DB.Driver {
		case "sqlite":
			return removeSQLiteDB(t.Code)
		case "postgres":
			if err := p.base.Exec("DROP DATABASE IF EXISTS " + tenantDatabaseName(t.Code)).Error; err != nil {
				return fmt.Errorf("drop database: %w", err)
			}
		case "mysql":
			if err := p.base.Exec("DROP DATABASE IF EXISTS `" + tenantDatabaseName(t.Code) + "`").Error; err != nil {
				return fmt.Errorf("drop database: %w", err)
			}
		}
	}
	return nil
}

func tenantDatabaseName(code string) string {
	return "cs_tenant_" + strings.ReplaceAll(code, "-", "_")
}

// removeSQLiteDB 删除 SQLite 独立库文件及其 WAL/SHM 附属文件。
func removeSQLiteDB(name string) error {
	path := filepath.Join("data", "tenants", name+".db")
	for _, file := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// databaseDSN 为 database 模式创建独立库并返回连接串。
func (p *tenantProvisioner) databaseDSN(t *tenant.Tenant) (string, error) {
	switch p.cfg.DB.Driver {
	case "sqlite":
		path := filepath.Join("data", "tenants", t.Code+".db")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		return "file:" + filepath.ToSlash(path) + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", nil
	case "postgres":
		dbName := tenantDatabaseName(t.Code)
		if err := p.base.Exec("CREATE DATABASE " + dbName).Error; err != nil &&
			!strings.Contains(strings.ToLower(err.Error()), "already exists") {
			return "", fmt.Errorf("create database: %w", err)
		}
		return replacePostgresDatabase(p.cfg.DB.DSN, dbName)
	case "mysql":
		dbName := tenantDatabaseName(t.Code)
		if err := p.base.Exec("CREATE DATABASE IF NOT EXISTS " + dbName + " CHARACTER SET utf8mb4").Error; err != nil {
			return "", fmt.Errorf("create database: %w", err)
		}
		return replaceMySQLDatabase(p.cfg.DB.DSN, dbName)
	default:
		return "", fmt.Errorf("unsupported driver %q", p.cfg.DB.Driver)
	}
}

var pgDBNamePattern = regexp.MustCompile(`dbname=([^\s]+)`)

func replacePostgresDatabase(dsn, dbName string) (string, error) {
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", fmt.Errorf("parse postgres dsn: %w", err)
		}
		u.Path = "/" + dbName
		return u.String(), nil
	}
	if pgDBNamePattern.MatchString(dsn) {
		return pgDBNamePattern.ReplaceAllString(dsn, "dbname="+dbName), nil
	}
	return dsn + " dbname=" + dbName, nil
}

func replaceMySQLDatabase(dsn, dbName string) (string, error) {
	if strings.Contains(dsn, "://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", fmt.Errorf("parse mysql dsn: %w", err)
		}
		u.Path = "/" + dbName
		return u.String(), nil
	}
	slash := strings.LastIndex(dsn, "/")
	if slash < 0 {
		return "", fmt.Errorf("invalid mysql dsn")
	}
	rest := dsn[slash+1:]
	if idx := strings.Index(rest, "?"); idx >= 0 {
		return dsn[:slash+1] + dbName + rest[idx:], nil
	}
	return dsn[:slash+1] + dbName, nil
}
