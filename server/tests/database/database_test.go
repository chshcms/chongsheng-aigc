package database_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/chongsheng-aigc/server/internal/config"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"gorm.io/gorm"
)

// chdirTemp 将工作目录切换到临时目录，避免 SQLite 驱动在包目录创建 data/。
func chdirTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	return dir
}

func TestOpenSQLite(t *testing.T) {
	chdirTemp(t)
	db, err := database.Open(config.DBConfig{Driver: "sqlite", DSN: "file:open-test.db?mode=memory&cache=shared"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.Exec("SELECT 1").Error; err != nil {
		t.Fatalf("exec: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestOpenUnsupportedDriver(t *testing.T) {
	if _, err := database.OpenDSN("oracle", "user/pass@x"); err == nil {
		t.Fatal("expected unsupported driver error")
	}
}

func TestRouterForModes(t *testing.T) {
	chdirTemp(t)
	r := database.NewRouter(config.DBConfig{Driver: "sqlite", DSN: "file:main.db"})
	defer func() { _ = r.Close() }()

	if _, err := r.For(&core.TenantContext{ID: "t1", Code: "demo", Mode: "shared"}); err == nil {
		t.Fatal("shared mode should not get a dedicated pool")
	}
	if _, err := r.For(&core.TenantContext{ID: "t1", Code: "demo", Mode: "database"}); err == nil {
		t.Fatal("database mode without dsn should fail")
	}
	db, err := r.For(&core.TenantContext{
		ID: "t1", Code: "demo", Mode: "database",
		DSN: "file:tenant-one.db?mode=memory&cache=shared",
	})
	if err != nil {
		t.Fatalf("database mode pool: %v", err)
	}
	if err := db.Exec("SELECT 1").Error; err != nil {
		t.Fatalf("query tenant db: %v", err)
	}
	schemaDB, err := r.For(&core.TenantContext{ID: "t2", Code: "s", Mode: "schema", DBKey: "tenant_s"})
	if err != nil {
		t.Fatalf("schema mode pool: %v", err)
	}
	if err := schemaDB.Exec("SELECT 1").Error; err != nil {
		t.Fatalf("query schema db: %v", err)
	}
}

func TestScoped(t *testing.T) {
	chdirTemp(t)
	db := openTestDB(t)
	ctx := context.Background()

	if got := database.Scoped(ctx, db); got == nil {
		t.Fatal("scoped returned nil for empty context")
	}
	sharedCtx := core.WithTenant(ctx, &core.TenantContext{ID: "t1", Mode: "shared"})
	if got := database.Scoped(sharedCtx, db); got == nil {
		t.Fatal("scoped returned nil for shared mode")
	}

	router := database.NewRouter(config.DBConfig{Driver: "sqlite", DSN: "file:main.db"})
	database.SetDefaultRouter(router)
	t.Cleanup(func() { database.SetDefaultRouter(nil) })
	defer func() { _ = router.Close() }()

	schemaCtx := core.WithTenant(ctx, &core.TenantContext{ID: "t1", Mode: "schema", DBKey: "scoped"})
	if got := database.Scoped(schemaCtx, db); got.Error != nil {
		t.Fatalf("schema scoped error: %v", got.Error)
	}

	badCtx := core.WithTenant(ctx, &core.TenantContext{ID: "t1", Mode: "sandbox"})
	if got := database.Scoped(badCtx, db); got.Error == nil {
		t.Fatal("unsupported tenant mode should attach error")
	}
}

type scriptedModule struct {
	core.BaseModule
	name       string
	migrations []core.Migration
}

func (m *scriptedModule) Name() string                 { return m.name }
func (m *scriptedModule) Migrations() []core.Migration { return m.migrations }
func simpleMigration(module string, version int64, name string) core.Migration {
	return core.Migration{
		Module:  module,
		Version: version,
		Name:    name,
		Up:      func(context.Context, *gorm.DB) error { return nil },
	}
}

func TestMigrateChecksumMismatch(t *testing.T) {
	db := migrationDB(t)
	first := &scriptedModule{name: "demo", migrations: []core.Migration{simpleMigration("demo", 1, "create")}}
	if _, err := database.Migrate(context.Background(), db, []core.Module{first}, true); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	renamed := &scriptedModule{name: "demo", migrations: []core.Migration{simpleMigration("demo", 1, "renamed")}}
	if _, err := database.Migrate(context.Background(), db, []core.Module{renamed}, true); err == nil {
		t.Fatal("expected checksum mismatch")
	}
}

func TestMigrateRollbackOnError(t *testing.T) {
	db := migrationDB(t)
	boom := errors.New("boom")
	mod := &scriptedModule{name: "demo", migrations: []core.Migration{{
		Module: "demo", Version: 1, Name: "fail",
		Up: func(context.Context, *gorm.DB) error { return boom },
	}}}
	count, err := database.Migrate(context.Background(), db, []core.Module{mod}, true)
	if !errors.Is(err, boom) {
		t.Fatalf("expected wrapped boom, got %v", err)
	}
	if count != 0 {
		t.Fatalf("count = %d", count)
	}
	var rows []database.SchemaMigration
	if err := db.Find(&rows).Error; err != nil {
		t.Fatalf("query rows: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("failed migration should rollback, got %d rows", len(rows))
	}
}

func TestMigrateAppliesInVersionOrder(t *testing.T) {
	db := migrationDB(t)
	var order []int64
	mod := &scriptedModule{name: "demo"}
	for _, v := range []int64{2, 1} {
		version := v
		mod.migrations = append(mod.migrations, core.Migration{
			Module: "demo", Version: version, Name: "step",
			Up: func(context.Context, *gorm.DB) error {
				order = append(order, version)
				return nil
			},
		})
	}
	count, err := database.Migrate(context.Background(), db, []core.Module{mod}, true)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if count != 2 {
		t.Fatalf("count = %d", count)
	}
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		t.Fatalf("order = %v", order)
	}
}
