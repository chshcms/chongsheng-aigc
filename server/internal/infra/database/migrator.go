package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// SchemaMigration 迁移记录。
type SchemaMigration struct {
	Module    string    `gorm:"column:module;size:64;primaryKey"`
	Version   int64     `gorm:"column:version;primaryKey"`
	Name      string    `gorm:"column:name;size:128;not null"`
	Checksum  string    `gorm:"column:checksum;size:64;not null"`
	AppliedAt time.Time `gorm:"column:applied_at;not null"`
}

func (SchemaMigration) TableName() string { return "schema_migration" }

// Migrate 校验并执行模块迁移。apply=false 时仅校验，存在待执行迁移则报错。
func Migrate(ctx context.Context, db *gorm.DB, modules []core.Module, apply bool) (int, error) {
	if err := db.WithContext(ctx).AutoMigrate(&SchemaMigration{}); err != nil {
		return 0, fmt.Errorf("create schema_migration: %w", err)
	}

	declared, err := collectMigrations(modules)
	if err != nil {
		return 0, err
	}

	var applied []SchemaMigration
	if err := db.WithContext(ctx).Find(&applied).Error; err != nil {
		return 0, err
	}
	appliedSet := make(map[string]SchemaMigration, len(applied))
	for _, row := range applied {
		appliedSet[fmt.Sprintf("%s@%d", row.Module, row.Version)] = row
	}

	for _, m := range declared {
		key := fmt.Sprintf("%s@%d", m.Module, m.Version)
		if row, ok := appliedSet[key]; ok {
			if row.Checksum != checksum(m) {
				return 0, fmt.Errorf("migration %s checksum mismatch (db=%s, code=%s)", key, row.Checksum, checksum(m))
			}
		}
	}
	for _, row := range applied {
		found := false
		for _, m := range declared {
			if m.Module == row.Module && m.Version == row.Version {
				found = true
				break
			}
		}
		if !found {
			return 0, fmt.Errorf("migration %s@%d recorded in database but missing in code", row.Module, row.Version)
		}
	}

	var pending []core.Migration
	for _, m := range declared {
		if _, ok := appliedSet[fmt.Sprintf("%s@%d", m.Module, m.Version)]; !ok {
			pending = append(pending, m)
		}
	}
	if len(pending) == 0 {
		return 0, nil
	}
	if !apply {
		names := make([]string, 0, len(pending))
		for _, m := range pending {
			names = append(names, fmt.Sprintf("%s@%d(%s)", m.Module, m.Version, m.Name))
		}
		return 0, fmt.Errorf("pending migrations, run `csctl migrate --all` or enable auto_migrate: %s", strings.Join(names, ", "))
	}

	count := 0
	for _, m := range pending {
		err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := m.Up(ctx, tx); err != nil {
				return fmt.Errorf("migration %s@%d(%s): %w", m.Module, m.Version, m.Name, err)
			}
			return tx.Create(&SchemaMigration{
				Module:    m.Module,
				Version:   m.Version,
				Name:      m.Name,
				Checksum:  checksum(m),
				AppliedAt: time.Now().UTC(),
			}).Error
		})
		if err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// collectMigrations 校验迁移声明：模块名一致、版本从 1 连续递增、无重复。
func collectMigrations(modules []core.Module) ([]core.Migration, error) {
	var all []core.Migration
	seenModule := make(map[string]struct{}, len(modules))
	for _, mod := range modules {
		name := mod.Name()
		if _, ok := seenModule[name]; ok {
			return nil, fmt.Errorf("duplicate module %q", name)
		}
		seenModule[name] = struct{}{}

		migrations := append([]core.Migration(nil), mod.Migrations()...)
		sort.Slice(migrations, func(i, j int) bool { return migrations[i].Version < migrations[j].Version })
		for i, m := range migrations {
			if m.Module != name {
				return nil, fmt.Errorf("migration module mismatch: module %q declares %q", name, m.Module)
			}
			if m.Version != int64(i+1) {
				return nil, fmt.Errorf("module %q migration versions must start at 1 and be continuous, got version %d at index %d", name, m.Version, i)
			}
			if m.Up == nil {
				return nil, fmt.Errorf("module %q migration %d has empty Up", name, m.Version)
			}
			all = append(all, m)
		}
	}
	return all, nil
}

func checksum(m core.Migration) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%s", m.Module, m.Version, m.Name)))
	return hex.EncodeToString(sum[:])
}
