package database_test

import (
	"context"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type testWidget struct {
	database.TenantBase
	ID   string `gorm:"column:id;size:26;primaryKey"`
	Name string `gorm:"column:name;size:64"`
}

func (testWidget) TableName() string { return "test_widget" }

func openTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := database.InstallTenancy(db); err != nil {
		t.Fatalf("install tenancy: %v", err)
	}
	if err := db.AutoMigrate(&testWidget{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestTenantScopedCRUD(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	ctxA := core.WithTenant(ctx, &core.TenantContext{ID: "t1", Code: "t1", Mode: "shared"})
	ctxB := core.WithTenant(ctx, &core.TenantContext{ID: "t2", Code: "t2", Mode: "shared"})

	if err := db.WithContext(ctxA).Create(&testWidget{ID: "w1", Name: "a"}).Error; err != nil {
		t.Fatalf("create a: %v", err)
	}
	if err := db.WithContext(ctxB).Create(&testWidget{ID: "w2", Name: "b"}).Error; err != nil {
		t.Fatalf("create b: %v", err)
	}

	var w testWidget
	if err := db.WithContext(ctxA).Where("id = ?", "w1").First(&w).Error; err != nil {
		t.Fatalf("query a: %v", err)
	}
	if w.TenantID != "t1" {
		t.Fatalf("tenant_id not injected, got %q", w.TenantID)
	}

	var list []testWidget
	if err := db.WithContext(ctxA).Find(&list).Error; err != nil {
		t.Fatalf("list a: %v", err)
	}
	if len(list) != 1 || list[0].ID != "w1" {
		t.Fatalf("tenant isolation failed: %+v", list)
	}

	allCtx := core.WithPlatform(ctx)
	if err := db.WithContext(allCtx).Find(&list).Error; err != nil {
		t.Fatalf("platform list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("platform should see all rows, got %d", len(list))
	}

	if err := db.WithContext(ctxA).Where("id = ?", "w2").Delete(&testWidget{}).Error; err != nil {
		t.Fatalf("delete b in tenant a: %v", err)
	}
	var count int64
	if err := db.WithContext(allCtx).Model(&testWidget{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 2 {
		t.Fatalf("cross-tenant delete happened, remaining %d", count)
	}
}

func TestTenantScopedRequiresContext(t *testing.T) {
	db := openTestDB(t)
	var list []testWidget
	err := db.WithContext(context.Background()).Find(&list).Error
	if err == nil {
		t.Fatal("expected tenant required error")
	}
	appErr := core.AsAppError(err)
	if appErr.Code != core.CodeTenantNotFound {
		t.Fatalf("unexpected error code %d", appErr.Code)
	}
}
