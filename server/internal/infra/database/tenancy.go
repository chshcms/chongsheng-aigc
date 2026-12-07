package database

import (
	"reflect"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

// TenantScoped 标记需要强制租户隔离的模型。
type TenantScoped interface {
	TenantField() string
}

// TenantBase 业务模型通用租户字段。实现 TenantScoped。
type TenantBase struct {
	TenantID string `gorm:"column:tenant_id;size:32;not null;index" json:"tenantId"`
}

func (TenantBase) TenantField() string { return "tenant_id" }

var scopedType = reflect.TypeOf((*TenantScoped)(nil)).Elem()

func isScoped(s *schema.Schema) bool {
	if s == nil {
		return false
	}
	if s.ModelType.Implements(scopedType) {
		return true
	}
	return reflect.PointerTo(s.ModelType).Implements(scopedType)
}

// InstallTenancy 注册 GORM 多租户回调：查询/更新/删除自动补 tenant_id，创建自动填充。
func InstallTenancy(db *gorm.DB) error {
	err := db.Callback().Create().Before("gorm:create").Register("cs:tenant_create", func(tx *gorm.DB) {
		// 创建时任何隔离模式都必须落 tenant_id（schema/database 仅跳过查询过滤）。
		if tx.Statement.Schema == nil || !isScoped(tx.Statement.Schema) {
			return
		}
		ctx := tx.Statement.Context
		if core.IsPlatform(ctx) {
			return
		}
		tc := core.TenantFrom(ctx)
		if tc == nil || tc.ID == "" {
			tx.AddError(core.TenantRequired())
			return
		}
		tx.Statement.SetColumn("tenant_id", tc.ID)
	})
	if err != nil {
		return err
	}

	query := func(tx *gorm.DB) {
		if !needScope(tx) {
			return
		}
		tx.Statement.AddClause(clause.Where{Exprs: []clause.Expression{
			clause.Eq{Column: clause.Column{Name: "tenant_id"}, Value: core.TenantFrom(tx.Statement.Context).ID},
		}})
	}
	if err := db.Callback().Query().Before("gorm:query").Register("cs:tenant_query", query); err != nil {
		return err
	}
	if err := db.Callback().Update().Before("gorm:update").Register("cs:tenant_update", query); err != nil {
		return err
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("cs:tenant_delete", query); err != nil {
		return err
	}
	return nil
}

// needScope 判定当前语句是否需要租户过滤，不满足时写入错误阻断执行。
func needScope(tx *gorm.DB) bool {
	if tx.Statement.Schema == nil || !isScoped(tx.Statement.Schema) {
		return false
	}
	ctx := tx.Statement.Context
	if core.IsPlatform(ctx) {
		return false
	}
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		tx.AddError(core.TenantRequired())
		return false
	}
	if tc.Mode != "" && tc.Mode != "shared" {
		// schema / database 模式由连接隔离，不再注入条件。
		return false
	}
	return true
}
