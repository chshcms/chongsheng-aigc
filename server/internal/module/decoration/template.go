package decoration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"gorm.io/gorm"
)

// 平台模版状态。
const (
	TemplatePublished = "published"
	TemplateOffline   = "offline"
)

// 模版适用端类型。
const (
	TemplateTerminalPC  = "pc"
	TemplateTerminalWAP = "wap"
)

// 模版资源类型与允许的扩展名。
const (
	AssetImage = "image"
	AssetVideo = "video"
)

var assetExtTypes = map[string]map[string]string{
	AssetImage: {".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".webp": "image/webp", ".gif": "image/gif"},
	AssetVideo: {".mp4": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime", ".ogg": "video/ogg"},
}

func assetSizeLimit(kind string) int64 {
	if kind == AssetVideo {
		return 50 << 20
	}
	return 5 << 20
}

// PlatformTemplate 装修模版：平台行 tenant_id 为空，租户模板按 tenant_id 隔离。
type PlatformTemplate struct {
	ID          string         `gorm:"column:id;size:26;primaryKey" json:"id"`
	TenantID    string         `gorm:"column:tenant_id;size:26;not null;default:'';index" json:"tenantId,omitempty"`
	Name        string         `gorm:"column:name;size:128;not null" json:"name"`
	Category    string         `gorm:"column:category;size:64;not null;default:通用" json:"category"`
	Terminal    string         `gorm:"column:terminal;size:16;not null;default:pc" json:"terminal"`
	Description string         `gorm:"column:description;size:255" json:"description"`
	Cover       string         `gorm:"column:cover;size:512" json:"cover"`
	BlocksJSON  string         `gorm:"column:blocks_json;type:text;not null;default:'[]'" json:"-"`
	StyleJSON   string         `gorm:"column:style_json;type:text;not null;default:'{}'" json:"-"`
	Status      string         `gorm:"column:status;size:16;not null;default:published" json:"status"`
	CreatedAt   time.Time      `gorm:"column:created_at;not null" json:"createdAt"`
	UpdatedAt   time.Time      `gorm:"column:updated_at;not null" json:"updatedAt"`
	DeletedAt   gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (PlatformTemplate) TableName() string { return "deco_platform_template" }

// TemplateInput 模版保存入参。
type TemplateInput struct {
	Name        string         `json:"name"`
	Category    string         `json:"category"`
	Terminal    string         `json:"terminal"`
	Description string         `json:"description"`
	Cover       string         `json:"cover"`
	Status      string         `json:"status"`
	Blocks      []Block        `json:"blocks"`
	Style       map[string]any `json:"style"`
}

// TemplateView 模版视图，附带物料列表与页面样式。
type TemplateView struct {
	PlatformTemplate
	Blocks    []Block        `json:"blocks"`
	Style     map[string]any `json:"style"`
	IsDefault bool           `json:"isDefault"`
}

func toTemplateView(row PlatformTemplate) TemplateView {
	blocks := []Block{}
	if strings.TrimSpace(row.BlocksJSON) != "" {
		_ = json.Unmarshal([]byte(row.BlocksJSON), &blocks)
	}
	style := map[string]any{}
	if strings.TrimSpace(row.StyleJSON) != "" {
		_ = json.Unmarshal([]byte(row.StyleJSON), &style)
	}
	return TemplateView{PlatformTemplate: row, Blocks: blocks, Style: style}
}

// ListTemplates 平台模版列表，可按关键字与状态筛选。
func (s *Service) ListTemplates(ctx context.Context, keyword, status string) ([]TemplateView, error) {
	q := s.db.WithContext(ctx).Model(&PlatformTemplate{}).Where("tenant_id = ?", "")
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("name LIKE ? OR category LIKE ?", like, like)
	}
	if st := strings.TrimSpace(status); st != "" {
		q = q.Where("status = ?", st)
	}
	var rows []PlatformTemplate
	if err := q.Order("created_at DESC").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]TemplateView, 0, len(rows))
	for _, row := range rows {
		out = append(out, toTemplateView(row))
	}
	return out, nil
}

// GetTemplate 按 ID 读取平台模版。
func (s *Service) GetTemplate(ctx context.Context, id string) (*TemplateView, error) {
	var row PlatformTemplate
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", "").First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("模版不存在")
		}
		return nil, core.Internal(err)
	}
	view := toTemplateView(row)
	return &view, nil
}

// SaveTemplate 新建或更新平台模版。
func (s *Service) SaveTemplate(ctx context.Context, id string, in TemplateInput) (*TemplateView, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, core.BadRequest("请填写模版名称")
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = TemplatePublished
	}
	if status != TemplatePublished && status != TemplateOffline {
		return nil, core.BadRequest("模版状态不合法")
	}
	category := strings.TrimSpace(in.Category)
	if category == "" {
		category = "通用"
	}
	terminal := strings.TrimSpace(in.Terminal)
	if terminal == "" {
		terminal = TemplateTerminalPC
	}
	if terminal != TemplateTerminalPC && terminal != TemplateTerminalWAP {
		return nil, core.BadRequest("端类型不合法")
	}
	// 编辑弹窗只提交元信息时（blocks 为 nil），保留已有装修物料。
	var blocksRaw []byte
	if in.Blocks != nil {
		raw, err := json.Marshal(in.Blocks)
		if err != nil {
			return nil, core.BadRequest("物料格式错误")
		}
		blocksRaw = raw
	}
	now := time.Now().UTC()
	db := s.db.WithContext(ctx)
	var row PlatformTemplate
	if strings.TrimSpace(id) == "" {
		blocksJSON := "[]"
		if blocksRaw != nil {
			blocksJSON = string(blocksRaw)
		}
		row = PlatformTemplate{
			ID: core.NewID(), Name: name, Category: category, Terminal: terminal,
			Description: strings.TrimSpace(in.Description),
			Cover:       strings.TrimSpace(in.Cover), BlocksJSON: blocksJSON,
			StyleJSON: "{}", Status: status,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(&row).Error; err != nil {
			return nil, core.Internal(err)
		}
	} else {
		if err := db.Where("tenant_id = ?", "").First(&row, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, core.NotFound("模版不存在")
			}
			return nil, core.Internal(err)
		}
		updates := map[string]any{
			"name": name, "category": category, "terminal": terminal,
			"description": strings.TrimSpace(in.Description),
			"cover":       strings.TrimSpace(in.Cover), "status": status, "updated_at": now,
		}
		if blocksRaw != nil {
			updates["blocks_json"] = string(blocksRaw)
			row.BlocksJSON = string(blocksRaw)
		}
		if err := db.Model(&PlatformTemplate{}).Where("id = ? AND tenant_id = ?", row.ID, "").Updates(updates).Error; err != nil {
			return nil, core.Internal(err)
		}
		row.Name, row.Category, row.Terminal = name, category, terminal
		row.Description = strings.TrimSpace(in.Description)
		row.Cover = strings.TrimSpace(in.Cover)
		row.Status, row.UpdatedAt = status, now
	}
	view := toTemplateView(row)
	return &view, nil
}

// UploadTemplateAsset 保存模版资源（图片 / 视频）并返回可访问地址。
func (s *Service) UploadTemplateAsset(ctx context.Context, kind, filename, contentType string, r io.Reader, size int64) (string, error) {
	return s.uploadAsset(ctx, kind, "templates/", filename, contentType, r, size)
}

// UploadSiteImage 保存站点品牌图片（Logo 等）并返回可访问地址。
func (s *Service) UploadSiteImage(ctx context.Context, filename, contentType string, r io.Reader, size int64) (string, error) {
	return s.uploadAsset(ctx, AssetImage, "site/", filename, contentType, r, size)
}

func (s *Service) uploadAsset(ctx context.Context, kind, prefix, filename, contentType string, r io.Reader, size int64) (string, error) {
	if s.st == nil {
		return "", core.Internal(errors.New("存储服务未配置"))
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		kind = AssetImage
	}
	exts, ok := assetExtTypes[kind]
	if !ok {
		return "", core.BadRequest("资源类型不合法")
	}
	if size <= 0 {
		return "", core.BadRequest("请选择要上传的文件")
	}
	if size > assetSizeLimit(kind) {
		if kind == AssetVideo {
			return "", core.BadRequest("视频不能超过 50MB")
		}
		return "", core.BadRequest("图片不能超过 5MB")
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	mime, ok := exts[ext]
	if !ok {
		ct := strings.ToLower(strings.TrimSpace(contentType))
		if idx := strings.Index(ct, ";"); idx >= 0 {
			ct = strings.TrimSpace(ct[:idx])
		}
		for e, m := range exts {
			if m == ct {
				ext, mime, ok = e, m, true
				break
			}
		}
	}
	if !ok {
		if kind == AssetVideo {
			return "", core.BadRequest("仅支持 MP4、WebM、MOV、OGG 视频")
		}
		return "", core.BadRequest("仅支持 JPG、PNG、WebP、GIF 图片")
	}
	folder := prefix + "images"
	if kind == AssetVideo {
		folder = prefix + "videos"
	}
	// 对象路径带命名空间（platform/ 或 tenants/{id}/），供 /api/media 中转按路径解析存储配置。
	path := storage.TenantObjectPath(ctx, strings.Trim(folder, "/"), core.NewID(), ext)
	if err := s.st.Put(ctx, path, r, size, mime); err != nil {
		return "", core.Internal(err)
	}
	// 返回稳定的中转地址：云存储预签名地址会过期，不能直接落库。
	return storage.MediaURL(path), nil
}

// SetTemplateStatus 上架或下架模版。
func (s *Service) SetTemplateStatus(ctx context.Context, id, status string) (*TemplateView, error) {
	if status != TemplatePublished && status != TemplateOffline {
		return nil, core.BadRequest("模版状态不合法")
	}
	db := s.db.WithContext(ctx)
	var row PlatformTemplate
	if err := db.Where("tenant_id = ?", "").First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("模版不存在")
		}
		return nil, core.Internal(err)
	}
	now := time.Now().UTC()
	if err := db.Model(&PlatformTemplate{}).Where("id = ? AND tenant_id = ?", row.ID, "").
		Updates(map[string]any{"status": status, "updated_at": now}).Error; err != nil {
		return nil, core.Internal(err)
	}
	row.Status, row.UpdatedAt = status, now
	view := toTemplateView(row)
	return &view, nil
}

// DesignInput 装修保存入参：物料组合 + 页面样式。
type DesignInput struct {
	Blocks []Block        `json:"blocks"`
	Style  map[string]any `json:"style"`
}

// SaveTemplateDesign 保存模版的物料组合与页面样式（装修入口）。
func (s *Service) SaveTemplateDesign(ctx context.Context, id string, in DesignInput) (*TemplateView, error) {
	db := s.db.WithContext(ctx)
	var row PlatformTemplate
	if err := db.Where("tenant_id = ?", "").First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("模版不存在")
		}
		return nil, core.Internal(err)
	}
	blocks := in.Blocks
	if blocks == nil {
		blocks = []Block{}
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		return nil, core.BadRequest("物料格式错误")
	}
	style := in.Style
	if style == nil {
		style = map[string]any{}
	}
	styleRaw, err := json.Marshal(style)
	if err != nil {
		return nil, core.BadRequest("页面样式格式错误")
	}
	now := time.Now().UTC()
	if err := db.Model(&PlatformTemplate{}).Where("id = ? AND tenant_id = ?", row.ID, "").
		Updates(map[string]any{"blocks_json": string(raw), "style_json": string(styleRaw), "updated_at": now}).Error; err != nil {
		return nil, core.Internal(err)
	}
	row.BlocksJSON, row.StyleJSON, row.UpdatedAt = string(raw), string(styleRaw), now
	view := toTemplateView(row)
	return &view, nil
}

// SaveTemplateBlocks 保存模版的物料组合（装修入口）。
func (s *Service) SaveTemplateBlocks(ctx context.Context, id string, blocks []Block) (*TemplateView, error) {
	db := s.db.WithContext(ctx)
	var row PlatformTemplate
	if err := db.Where("tenant_id = ?", "").First(&row, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("模版不存在")
		}
		return nil, core.Internal(err)
	}
	if blocks == nil {
		blocks = []Block{}
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		return nil, core.BadRequest("物料格式错误")
	}
	now := time.Now().UTC()
	if err := db.Model(&PlatformTemplate{}).Where("id = ? AND tenant_id = ?", row.ID, "").
		Updates(map[string]any{"blocks_json": string(raw), "updated_at": now}).Error; err != nil {
		return nil, core.Internal(err)
	}
	row.BlocksJSON, row.UpdatedAt = string(raw), now
	view := toTemplateView(row)
	return &view, nil
}

// DeleteTemplate 删除平台模版。
func (s *Service) DeleteTemplate(ctx context.Context, id string) error {
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", "").Delete(&PlatformTemplate{}, "id = ?", id).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}
