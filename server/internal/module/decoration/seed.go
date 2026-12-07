package decoration

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"

	"gorm.io/gorm"
)

//go:embed seed_templates.json
var seedTemplatesJSON []byte

// defaultTemplate 内置平台模板种子：blocks/style 保持原始 JSON 结构。
type defaultTemplate struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Category    string          `json:"category"`
	Terminal    string          `json:"terminal"`
	Description string          `json:"description"`
	Cover       string          `json:"cover"`
	Blocks      json.RawMessage `json:"blocks"`
	Style       json.RawMessage `json:"style"`
}

// seedDefaultTemplates 写入内置的 PC/WAP 默认模板。
// 已存在（含软删除）时跳过，避免覆盖用户在后台调整或删除过的模板。
func seedDefaultTemplates(ctx context.Context, db *gorm.DB) error {
	var list []defaultTemplate
	if err := json.Unmarshal(seedTemplatesJSON, &list); err != nil {
		return err
	}
	for _, item := range list {
		var count int64
		if err := db.WithContext(ctx).Unscoped().Model(&PlatformTemplate{}).
			Where("id = ?", item.ID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		row := PlatformTemplate{
			ID:          item.ID,
			Name:        item.Name,
			Category:    item.Category,
			Terminal:    item.Terminal,
			Description: item.Description,
			Cover:       item.Cover,
			BlocksJSON:  strings.TrimSpace(string(item.Blocks)),
			StyleJSON:   strings.TrimSpace(string(item.Style)),
			Status:      TemplatePublished,
		}
		if err := db.WithContext(ctx).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}
