package database_test

import (
	"context"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func migrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	return db
}

func TestMigrateAppliesPending(t *testing.T) {
	db := migrationDB(t)
	mod := &migrationModule{name: "demo", versions: []int64{1, 2}}
	count, err := database.Migrate(context.Background(), db, []core.Module{mod}, true)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 migrations, got %d", count)
	}

	count, err = database.Migrate(context.Background(), db, []core.Module{mod}, false)
	if err != nil {
		t.Fatalf("re-migrate: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 pending, got %d", count)
	}
}

func TestMigrateRejectsPendingWhenDisabled(t *testing.T) {
	db := migrationDB(t)
	mod := &migrationModule{name: "demo", versions: []int64{1}}
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, false); err == nil {
		t.Fatal("expected pending migration error")
	}
}

func TestMigrateRejectsVersionGap(t *testing.T) {
	db := migrationDB(t)
	mod := &migrationModule{name: "demo", versions: []int64{1, 3}}
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err == nil {
		t.Fatal("expected version gap error")
	}
}

func TestMigrateRejectsMissingMigration(t *testing.T) {
	db := migrationDB(t)
	mod := &migrationModule{name: "demo", versions: []int64{1}}
	if _, err := database.Migrate(context.Background(), db, []core.Module{mod}, true); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	empty := &migrationModule{name: "demo"}
	if _, err := database.Migrate(context.Background(), db, []core.Module{empty}, true); err == nil {
		t.Fatal("expected missing migration error")
	}
}

type migrationModule struct {
	core.BaseModule
	name     string
	versions []int64
}

func (m *migrationModule) Name() string { return m.name }

func (m *migrationModule) Migrations() []core.Migration {
	out := make([]core.Migration, 0, len(m.versions))
	for _, v := range m.versions {
		out = append(out, core.Migration{
			Module:  m.name,
			Version: v,
			Name:    "step",
			Up: func(_ context.Context, _ *gorm.DB) error {
				return nil
			},
		})
	}
	return out
}
