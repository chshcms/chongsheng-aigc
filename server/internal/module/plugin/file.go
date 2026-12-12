package plugin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// maxPluginFileSize 单个插件文件上限 200MB。
const maxPluginFileSize = 200 << 20

// File 插件文件资产，按租户 + 应用隔离。
type File struct {
	database.TenantBase
	ID        string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	AppCode   string    `gorm:"column:app_code;size:64;not null" json:"appCode"`
	Name      string    `gorm:"column:name;size:255;not null" json:"name"`
	Path      string    `gorm:"column:path;size:255;not null" json:"path"`
	Size      int64     `gorm:"column:size;not null;default:0" json:"size"`
	MIME      string    `gorm:"column:mime;size:128" json:"mime"`
	CreatedAt time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (File) TableName() string { return "plugin_file" }

// fileView 文件视图，附带现签访问地址。
type fileView struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	MIME      string    `json:"mime"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"createdAt"`
}

// UploadFile 上传插件文件（multipart 字段 file）。
func (h *Handler) UploadFile(c *gin.Context) {
	ctx := c.Request.Context()
	if h.storage == nil {
		core.Fail(c, core.NewError(core.CodeInternal, "插件文件存储未配置", http.StatusInternalServerError))
		return
	}
	code := strings.TrimSpace(c.Param("code"))
	tenant := core.TenantFrom(ctx)
	if tenant == nil {
		core.Fail(c, core.TenantRequired())
		return
	}
	view, err := h.svc.EnabledInstallByCode(ctx, code)
	if err != nil {
		core.Fail(c, err)
		return
	}
	code = view.Code

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPluginFileSize)
	file, err := c.FormFile("file")
	if err != nil {
		core.Fail(c, core.BadRequest("请选择要上传的文件"))
		return
	}
	if file.Size > maxPluginFileSize {
		core.Fail(c, core.BadRequest("文件大小不能超过 200MB"))
		return
	}
	name := filepath.Base(strings.TrimSpace(file.Filename))
	id := core.NewID()
	ext := safeFileExt(name)
	if name == "" || name == "." {
		name = id + ext
	}
	mimeType := strings.TrimSpace(file.Header.Get("Content-Type"))
	if mimeType == "" {
		mimeType = mime.TypeByExtension(ext)
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	path := fmt.Sprintf("plugins/%s/%s/%s/%s%s",
		safePathSegment(tenant.ID), safePathSegment(code), time.Now().UTC().Format("200601"), id, ext)

	src, err := file.Open()
	if err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	defer func() { _ = src.Close() }()
	if err := h.storage.Put(ctx, path, src, file.Size, mimeType); err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	row := File{
		TenantBase: database.TenantBase{TenantID: tenant.ID},
		ID:         id, AppCode: code, Name: name, Path: path,
		Size: file.Size, MIME: mimeType, CreatedAt: time.Now().UTC(),
	}
	if err := database.Scoped(ctx, h.svc.DB()).Create(&row).Error; err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	core.OK(c, h.toFileView(ctx, row))
}

// ListFiles 分页列出插件文件。
func (h *Handler) ListFiles(c *gin.Context) {
	ctx := c.Request.Context()
	if h.storage == nil {
		core.Fail(c, core.NewError(core.CodeInternal, "插件文件存储未配置", http.StatusInternalServerError))
		return
	}
	code := strings.TrimSpace(c.Param("code"))
	if core.TenantFrom(ctx) == nil {
		core.Fail(c, core.TenantRequired())
		return
	}
	page := parsePositiveInt(c.Query("page"), 1)
	pageSize := parsePositiveInt(c.Query("pageSize"), 20)
	if pageSize > 100 {
		pageSize = 100
	}
	base := func() *gorm.DB {
		return database.Scoped(ctx, h.svc.DB()).Model(&File{}).Where("app_code = ?", code)
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	var rows []File
	if err := base().Order("created_at desc").Limit(pageSize).Offset((page - 1) * pageSize).Find(&rows).Error; err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	items := make([]fileView, 0, len(rows))
	for _, row := range rows {
		items = append(items, h.toFileView(ctx, row))
	}
	core.OK(c, gin.H{"items": items, "total": total, "page": page, "pageSize": pageSize})
}

// DeleteFile 删除插件文件记录与存储对象。
func (h *Handler) DeleteFile(c *gin.Context) {
	ctx := c.Request.Context()
	if h.storage == nil {
		core.Fail(c, core.NewError(core.CodeInternal, "插件文件存储未配置", http.StatusInternalServerError))
		return
	}
	code := strings.TrimSpace(c.Param("code"))
	id := strings.TrimSpace(c.Param("id"))
	if core.TenantFrom(ctx) == nil {
		core.Fail(c, core.TenantRequired())
		return
	}
	var row File
	if err := database.Scoped(ctx, h.svc.DB()).
		Where("id = ? AND app_code = ?", id, code).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			core.Fail(c, core.NotFound("文件不存在"))
			return
		}
		core.Fail(c, core.Internal(err))
		return
	}
	if err := h.storage.Delete(ctx, row.Path); err != nil {
		slog.Warn("delete plugin file object failed", "path", row.Path, "error", err)
	}
	if err := database.Scoped(ctx, h.svc.DB()).Delete(&File{}, "id = ?", row.ID).Error; err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	core.OK(c, nil)
}

func (h *Handler) toFileView(ctx context.Context, row File) fileView {
	view := fileView{
		ID: row.ID, Name: row.Name, Path: row.Path,
		Size: row.Size, MIME: row.MIME, CreatedAt: row.CreatedAt,
		// 中转地址按存储配置实时跳转，不随预签名链接过期。
		URL: storage.MediaURL(row.Path),
	}
	return view
}

func parsePositiveInt(raw string, fallback int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && n > 0 {
		return n
	}
	return fallback
}

// safeFileExt 仅保留小写字母与数字，最长 8 位，并带前导点。
func safeFileExt(name string) string {
	raw := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	var b strings.Builder
	for _, ch := range raw {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			b.WriteRune(ch)
		}
	}
	ext := b.String()
	if len(ext) > 8 {
		ext = ext[:8]
	}
	if ext == "" {
		return ""
	}
	return "." + ext
}

// safePathSegment 过滤路径片段，避免目录穿越。
func safePathSegment(raw string) string {
	var b strings.Builder
	for _, ch := range strings.ToLower(strings.TrimSpace(raw)) {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' {
			b.WriteRune(ch)
		}
	}
	out := b.String()
	if out == "" {
		return "app"
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}
