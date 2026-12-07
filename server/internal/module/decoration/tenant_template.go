package decoration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// tenantIDOf 读取当前租户上下文。
// 允许返回空串（平台级/全局上下文），仅在 TenantFrom 返回 nil 时才报错。
func tenantIDOf(ctx context.Context) (string, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return "", core.TenantRequired()
	}
	return tc.ID, nil
}

// tenantDefaults 读取租户各端已选默认模板：terminal -> templateID。
func (s *Service) tenantDefaults(ctx context.Context, tenantID string) (map[string]string, error) {
	var rows []TenantDefaultTemplate
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[row.Terminal] = row.TemplateID
	}
	return out, nil
}

// ListTenantTemplates 租户可用模板：仅平台已上架模板，并标记租户各端当前的模板。
// 每个端必须有一个当前模板：未选择或所选模板已下架时自动取该端最近更新的模板。
func (s *Service) ListTenantTemplates(ctx context.Context, keyword string) ([]TemplateView, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, err
	}
	defaults, err := s.tenantDefaults(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	q := s.db.WithContext(ctx).Model(&PlatformTemplate{}).
		Where("tenant_id = ? AND status = ?", "", TemplatePublished)
	if kw := strings.TrimSpace(keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("name LIKE ? OR category LIKE ?", like, like)
	}
	var rows []PlatformTemplate
	if err := q.Order("updated_at desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	latest := map[string]PlatformTemplate{}
	published := map[string]map[string]bool{}
	for _, row := range rows {
		if _, ok := latest[row.Terminal]; !ok {
			latest[row.Terminal] = row
		}
		if published[row.Terminal] == nil {
			published[row.Terminal] = map[string]bool{}
		}
		published[row.Terminal][row.ID] = true
	}
	// 补齐每个端的当前模板，保证始终有一个默认模板。
	for _, terminal := range []string{TemplateTerminalPC, TemplateTerminalWAP} {
		candidate, ok := latest[terminal]
		if !ok {
			continue
		}
		if !published[terminal][defaults[terminal]] {
			if err := s.saveTenantDefault(ctx, tenantID, terminal, candidate.ID); err != nil {
				return nil, err
			}
			defaults[terminal] = candidate.ID
		}
	}
	out := make([]TemplateView, 0, len(rows))
	for _, row := range rows {
		view := toTemplateView(row)
		view.IsDefault = defaults[row.Terminal] == row.ID
		out = append(out, view)
	}
	return out, nil
}

func (s *Service) saveTenantDefault(ctx context.Context, tenantID, terminal, templateID string) error {
	record := TenantDefaultTemplate{
		TenantID: tenantID, Terminal: terminal, TemplateID: templateID, UpdatedAt: time.Now().UTC(),
	}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "terminal"}},
		DoUpdates: clause.AssignmentColumns([]string{"template_id", "updated_at"}),
	}).Create(&record).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// SeedTenantDefaults 新站点开户时套用平台内置默认模板：
// 记录 PC/WAP 的默认选择，并把模板内容应用到新站点的内置页面，避免新站点是空白/通用页面。
// db 为该租户的数据库连接（shared 模式为主库），tc 用于注入租户上下文。
func SeedTenantDefaults(ctx context.Context, db *gorm.DB, tc *core.TenantContext) error {
	if tc == nil || strings.TrimSpace(tc.ID) == "" {
		return core.TenantRequired()
	}
	ctx = core.WithTenant(ctx, tc)
	svc := NewService(db)
	var rows []PlatformTemplate
	if err := db.WithContext(ctx).
		Where("tenant_id = ? AND status = ?", "", TemplatePublished).
		Order("updated_at desc").Find(&rows).Error; err != nil {
		return core.Internal(err)
	}
	applied := map[string]bool{}
	for _, row := range rows {
		terminal := normalizeTerminal(row.Terminal)
		if applied[terminal] {
			continue
		}
		applied[terminal] = true
		if err := svc.saveTenantDefault(ctx, tc.ID, terminal, row.ID); err != nil {
			return err
		}
		if err := svc.applyTemplate(ctx, row); err != nil {
			return err
		}
	}
	return nil
}

// seedTenantDefaultSelections 为存量租户补齐默认模板选择（不覆盖已有装修内容）。
// 迁移在无租户上下文时执行，按 tenant 表逐租户写入；每端取最近上架的平台模板。
func seedTenantDefaultSelections(db *gorm.DB) error {
	if !db.Migrator().HasTable("tenant") || !db.Migrator().HasTable(&PlatformTemplate{}) {
		return nil
	}
	var tenantIDs []string
	if err := db.Table("tenant").Pluck("id", &tenantIDs).Error; err != nil {
		return err
	}
	if len(tenantIDs) == 0 {
		return nil
	}
	templates := map[string]string{}
	for _, terminal := range []string{TemplateTerminalPC, TemplateTerminalWAP} {
		var row PlatformTemplate
		err := db.Where("tenant_id = ? AND terminal = ? AND status = ?", "", terminal, TemplatePublished).
			Order("updated_at desc").First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		templates[terminal] = row.ID
	}
	if len(templates) == 0 {
		return nil
	}
	for _, tenantID := range tenantIDs {
		for terminal, templateID := range templates {
			var count int64
			if err := db.Model(&TenantDefaultTemplate{}).
				Where("tenant_id = ? AND terminal = ?", tenantID, terminal).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				continue
			}
			row := TenantDefaultTemplate{
				TenantID: tenantID, Terminal: terminal, TemplateID: templateID, UpdatedAt: time.Now().UTC(),
			}
			if err := db.Create(&row).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// SetTenantDefaultTemplate 将平台模板设为租户对应端的默认模板，每个端仅保留一个。
func (s *Service) SetTenantDefaultTemplate(ctx context.Context, id string) (*TemplateView, error) {
	tenantID, err := tenantIDOf(ctx)
	if err != nil {
		return nil, err
	}
	var row PlatformTemplate
	if err := s.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ? AND status = ?", id, "", TemplatePublished).
		First(&row).Error; err != nil {
		return nil, core.NotFound("模板不存在或未上架")
	}
	terminal := row.Terminal
	if terminal != TemplateTerminalPC && terminal != TemplateTerminalWAP {
		terminal = TemplateTerminalPC
	}
	if err := s.saveTenantDefault(ctx, tenantID, terminal, row.ID); err != nil {
		return nil, err
	}
	// 选择当前模板时，把模板各页物料与样式覆盖到租户页面并发布。
	if err := s.applyTemplate(ctx, row); err != nil {
		return nil, err
	}
	view := toTemplateView(row)
	view.IsDefault = true
	return &view, nil
}

// tplPage 模板中保存的单页设计（位于 style.pages）。
type tplPage struct {
	Key    string         `json:"key"`
	Blocks []Block        `json:"blocks"`
	Style  map[string]any `json:"style"`
}

// applyTemplate 按模板的多页结构覆盖租户对应页面（home/works/apps/assets/me）。
func (s *Service) applyTemplate(ctx context.Context, tpl PlatformTemplate) error {
	if err := s.ensureDefaults(ctx); err != nil {
		return err
	}
	styleMap := parseStyle(tpl.StyleJSON)
	var tplPages []tplPage
	if raw, ok := styleMap["pages"]; ok {
		if data, err := json.Marshal(raw); err == nil {
			_ = json.Unmarshal(data, &tplPages)
		}
	}
	global := map[string]any{}
	for key, value := range styleMap {
		if key != "pages" {
			global[key] = value
		}
	}
	byKey := make(map[string]tplPage, len(tplPages))
	for _, item := range tplPages {
		byKey[item.Key] = item
	}
	tplTerminal := normalizeTerminal(tpl.Terminal)

	// 底部标签栏是全局组件：从模板全局页与各页物料中分离，套用后写入站点标签栏配置。
	var tabbarBlocks []Block
	takeTabbar := func(blocks []Block) []Block {
		if tplTerminal != TemplateTerminalWAP {
			return blocks
		}
		kept := make([]Block, 0, len(blocks))
		for _, b := range blocks {
			if b.Type == "tabbar" {
				if len(tabbarBlocks) == 0 {
					tabbarBlocks = append(tabbarBlocks, b)
				}
				continue
			}
			kept = append(kept, b)
		}
		return kept
	}

	var pages []Page
	if err := s.conn(ctx).Where("terminal = ?", tplTerminal).Order("created_at asc").Find(&pages).Error; err != nil {
		return core.Internal(err)
	}
	for i := range pages {
		page := pages[i]
		entry, ok := byKey[page.Key]
		if !ok && page.Key == "me" {
			// 模板沿用账户页标识 account，租户内置页为 me。
			entry, ok = byKey["account"]
		}
		if !ok && page.IsHome {
			// 自定义页面被设为首页时，首页模板内容应用到该页面。
			entry, ok = byKey["home"]
		}
		if !ok {
			continue
		}
		blocks := takeTabbar(entry.Blocks)
		if len(blocks) == 0 {
			// 模板该页没有物料时保留租户现有内容：不能先清空草稿再跳过发布，
			// 否则租户页面草稿被清空，后续发布或再次切换模板会报「页面还没有物料」。
			continue
		}
		for j := range blocks {
			if blocks[j].ID == "" {
				blocks[j].ID = core.NewID()
			}
			if blocks[j].Props == nil {
				blocks[j].Props = map[string]any{}
			}
		}
		raw, err := json.Marshal(blocks)
		if err != nil {
			return core.BadRequest("模板物料格式不合法")
		}
		merged := make(map[string]any, len(global)+len(entry.Style))
		for key, value := range global {
			merged[key] = value
		}
		for key, value := range entry.Style {
			merged[key] = value
		}
		styleRaw, err := json.Marshal(merged)
		if err != nil {
			return core.BadRequest("模板样式格式不合法")
		}
		page.DraftJSON = string(raw)
		page.StyleJSON = string(styleRaw)
		page.UpdatedAt = nowUTC()
		if err := s.conn(ctx).Save(&page).Error; err != nil {
			return core.Internal(err)
		}
		if _, err := s.Publish(ctx, page.ID); err != nil {
			return err
		}
	}
	// 模板中的全局组件页（导航/侧栏/页脚/悬浮按钮「应用到所有页面」）同步到租户同端页面；
	// 模板没有配置全局组件时清空租户的全局组件，保证切换模板后站点与模板一致。
	globalBlocks := []Block{}
	if entry, ok := byKey[globalPageKey]; ok {
		globalBlocks = takeTabbar(entry.Blocks)
	}
	if err := s.applyGlobalPage(ctx, tplTerminal, globalBlocks); err != nil {
		return err
	}
	// 模板里的底部标签栏覆盖站点全局配置，保证套用后与模板一致（仅 WAP 端）。
	if tplTerminal == TemplateTerminalWAP {
		if _, err := s.SaveGlobal(ctx, GlobalInput{
			Terminal: tplTerminal,
			Enabled:  len(tabbarBlocks) > 0,
			Blocks:   tabbarBlocks,
		}); err != nil {
			return err
		}
	}
	return nil
}

// globalPageKey 全局组件页标识：内容会被合并渲染到该端所有装修页面。
const globalPageKey = "__global__"

// applyGlobalPage 把模板的全局组件写入租户同端全局组件页，不存在时自动创建。
func (s *Service) applyGlobalPage(ctx context.Context, terminal string, blocks []Block) error {
	if blocks == nil {
		blocks = []Block{}
	}
	for i := range blocks {
		if blocks[i].ID == "" {
			blocks[i].ID = core.NewID()
		}
		if blocks[i].Props == nil {
			blocks[i].Props = map[string]any{}
		}
	}
	var page Page
	err := s.conn(ctx).Where("page_key = ? AND terminal = ?", globalPageKey, terminal).First(&page).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if len(blocks) == 0 {
			// 模板没有全局组件且租户从未配置过，无需创建空页面。
			return nil
		}
		created, cerr := s.Create(ctx, PageInput{Key: globalPageKey, Terminal: terminal, Title: "全局组件", Blocks: blocks})
		if cerr != nil {
			return cerr
		}
		_, perr := s.Publish(ctx, created.ID)
		return perr
	}
	if err != nil {
		return core.Internal(err)
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		return core.BadRequest("模板物料格式不合法")
	}
	if len(blocks) == 0 {
		// 空全局组件不能走发布校验（发布要求有物料），直接清空草稿与线上内容，
		// 让前台不再渲染侧边栏、顶部导航等全局组件。
		now := nowUTC()
		page.DraftJSON = string(raw)
		page.PublishedJSON = string(raw)
		page.Status = StatusPublished
		page.GrayPercent = 100
		page.PublishedAt = &now
		page.UpdatedAt = now
		if err := s.conn(ctx).Save(&page).Error; err != nil {
			return core.Internal(err)
		}
		return nil
	}
	page.DraftJSON = string(raw)
	page.UpdatedAt = nowUTC()
	if err := s.conn(ctx).Save(&page).Error; err != nil {
		return core.Internal(err)
	}
	_, err = s.Publish(ctx, page.ID)
	return err
}
