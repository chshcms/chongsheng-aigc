package decoration

import (
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"gorm.io/gorm"
)

// Service 页面装修领域服务：草稿、发布、版本与前台读取。
type Service struct {
	db         *gorm.DB
	st         storage.Storage
	siteAccess SiteAccessProvider
}

func NewService(db *gorm.DB) *Service { return &Service{db: db} }

// SetStorage 注入对象存储，用于模版封面等资源上传。
func (s *Service) SetStorage(st storage.Storage) { s.st = st }

func (s *Service) conn(ctx context.Context) *gorm.DB { return database.Scoped(ctx, s.db) }

func nowUTC() time.Time { return time.Now().UTC() }

// View 管理端页面视图。
type View struct {
	Page
	Blocks []Block        `json:"blocks"`
	Style  map[string]any `json:"style"`
}

func parseStyle(raw string) map[string]any {
	out := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

// PublicView 前台渲染数据。
type PublicView struct {
	Key     string         `json:"key"`
	Title   string         `json:"title"`
	Version int            `json:"version"`
	Blocks  []Block        `json:"blocks"`
	Style   map[string]any `json:"style"`
	Gray    bool           `json:"gray,omitempty"`
}

func parseBlocks(raw string) []Block {
	blocks := []Block{}
	if strings.TrimSpace(raw) == "" {
		return blocks
	}
	_ = json.Unmarshal([]byte(raw), &blocks)
	if blocks == nil {
		blocks = []Block{}
	}
	return blocks
}

func toView(row Page) View {
	return View{Page: row, Blocks: parseBlocks(row.DraftJSON), Style: parseStyle(row.StyleJSON)}
}

func defaultPages() []struct {
	Key    string
	Title  string
	Blocks []Block
} {
	return []struct {
		Key    string
		Title  string
		Blocks []Block
	}{
		{
			Key: "home", Title: "首页",
			Blocks: []Block{
				{ID: core.NewID(), Type: "hero", Props: map[string]any{
					"title":      "把 AI 能力装进你的业务",
					"subtitle":   "对话、绘画、知识库与智能体，一站开通，多端可用。",
					"buttonText": "立即体验", "buttonLink": "/chat",
				}},
				{ID: core.NewID(), Type: "features", Props: map[string]any{
					"title": "平台能力",
					"items": []map[string]any{
						{"title": "多模型对话", "desc": "统一接入主流大模型，按量计费，流式输出。"},
						{"title": "知识库问答", "desc": "文档入库与召回，回答可标注引用。"},
						{"title": "智能体编排", "desc": "可视化工作流，发布版本可回滚。"},
					},
				}},
				{ID: core.NewID(), Type: "apps", Props: map[string]any{
					"title": "已开通应用", "subtitle": "安装即可使用，随时调整配置。",
				}},
				{ID: core.NewID(), Type: "faq", Props: map[string]any{
					"title": "常见问题",
					"items": []map[string]any{
						{"q": "如何开始使用？", "a": "注册账号后即可进入对话与绘画，额度与套餐可在后台查看。"},
						{"q": "支持自带模型密钥吗？", "a": "支持平台托管与 BYOK 两种模式，由租户管理员切换。"},
					},
				}},
				{ID: core.NewID(), Type: "cta", Props: map[string]any{
					"title": "准备好了吗？", "buttonText": "开始创作", "buttonLink": "/image",
				}},
			},
		},
		{
			Key: "works", Title: "作品列表",
			Blocks: []Block{
				{ID: core.NewID(), Type: "hero", Props: map[string]any{
					"title":    "我的作品",
					"subtitle": "统一查看对话、图片、视频与音乐等创作记录。",
				}},
			},
		},
		{
			Key: "apps", Title: "应用列表",
			Blocks: []Block{
				{ID: core.NewID(), Type: "hero", Props: map[string]any{
					"title":    "应用中心",
					"subtitle": "已开通的 AI 应用，安装即可使用。",
				}},
				{ID: core.NewID(), Type: "apps", Props: map[string]any{
					"title": "全部应用", "subtitle": "随时调整配置与权限。",
				}},
			},
		},
		{
			Key: "assets", Title: "资产",
			Blocks: []Block{
				{ID: core.NewID(), Type: "hero", Props: map[string]any{
					"title":    "我的资产",
					"subtitle": "集中管理生成图片、视频、音频与文档。",
				}},
				{ID: core.NewID(), Type: "assets", Props: map[string]any{
					"title": "我的资产",
				}},
			},
		},
		{
			Key: "me", Title: "我的",
			Blocks: []Block{
				{ID: core.NewID(), Type: "hero", Props: map[string]any{
					"title":    "个人中心",
					"subtitle": "管理账号、套餐、余额与偏好设置。",
				}},
			},
		},
	}
}

// ensureDefaults 初始化内置页面：PC 与 WAP 各一份，已存在的页面保留租户装修内容，仅补齐缺失项。
func (s *Service) ensureDefaults(ctx context.Context) error {
	now := nowUTC()
	seq := 0
	for _, terminal := range []string{TemplateTerminalWAP, TemplateTerminalPC} {
		for _, item := range defaultPages() {
			var count int64
			if err := s.conn(ctx).Model(&Page{}).Where("page_key = ? AND terminal = ?", item.Key, terminal).Count(&count).Error; err != nil {
				return core.Internal(err)
			}
			if count > 0 {
				continue
			}
			raw, err := json.Marshal(item.Blocks)
			if err != nil {
				return core.Internal(err)
			}
			created := now.Add(time.Duration(seq) * time.Millisecond)
			seq++
			row := Page{
				ID: core.NewID(), Key: item.Key, Terminal: terminal, Title: item.Title, IsHome: item.Key == "home",
				Status: StatusDraft, DraftJSON: string(raw), PublishedJSON: "[]", StyleJSON: "{}",
				CreatedAt: created, UpdatedAt: created,
			}
			if err := s.conn(ctx).Create(&row).Error; err != nil {
				return core.Internal(err)
			}
		}
	}
	return nil
}

// List 页面列表。
func (s *Service) List(ctx context.Context) ([]View, error) {
	if err := s.ensureDefaults(ctx); err != nil {
		return nil, err
	}
	var rows []Page
	if err := s.conn(ctx).Order("created_at asc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	out := make([]View, 0, len(rows))
	for _, row := range rows {
		out = append(out, toView(row))
	}
	return out, nil
}

// Get 页面详情。
func (s *Service) Get(ctx context.Context, id string) (*View, error) {
	var row Page
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("页面不存在")
		}
		return nil, core.Internal(err)
	}
	view := toView(row)
	return &view, nil
}

// PageInput 页面保存入参。
type PageInput struct {
	Key      string
	Terminal string
	Title    string
	Blocks   []Block
	Style    map[string]any
}

// normalizeTerminal 归一化端类型，未指定时按 WAP 处理。
func normalizeTerminal(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "pc") {
		return TemplateTerminalPC
	}
	return TemplateTerminalWAP
}

// Create 新建页面。
func (s *Service) Create(ctx context.Context, in PageInput) (*View, error) {
	key := strings.TrimSpace(strings.ToLower(in.Key))
	if key == "" {
		return nil, core.BadRequest("页面标识不能为空")
	}
	for _, ch := range key {
		if !(ch >= 'a' && ch <= 'z') && !(ch >= '0' && ch <= '9') && ch != '-' && ch != '_' {
			return nil, core.BadRequest("页面标识仅支持小写字母、数字、- 与 _")
		}
	}
	terminal := normalizeTerminal(in.Terminal)
	var dup int64
	if err := s.conn(ctx).Model(&Page{}).Where("page_key = ? AND terminal = ?", key, terminal).Count(&dup).Error; err != nil {
		return nil, core.Internal(err)
	}
	if dup > 0 {
		return nil, core.BadRequest("该端下页面标识已存在")
	}
	if strings.TrimSpace(in.Title) == "" {
		in.Title = key
	}
	raw, err := json.Marshal(in.Blocks)
	if err != nil {
		return nil, core.BadRequest("物料格式不合法")
	}
	styleJSON := "{}"
	if in.Style != nil {
		raw, err := json.Marshal(in.Style)
		if err != nil {
			return nil, core.BadRequest("样式格式不合法")
		}
		styleJSON = string(raw)
	}
	now := nowUTC()
	row := Page{
		ID: core.NewID(), Key: key, Terminal: terminal, Title: in.Title, Status: StatusDraft,
		DraftJSON: string(raw), PublishedJSON: "[]", StyleJSON: styleJSON, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.conn(ctx).Create(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toView(row)
	return &view, nil
}

// Save 保存草稿。
func (s *Service) Save(ctx context.Context, id string, in PageInput) (*View, error) {
	var row Page
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("页面不存在")
		}
		return nil, core.Internal(err)
	}
	if in.Blocks == nil {
		in.Blocks = []Block{}
	}
	for i := range in.Blocks {
		if strings.TrimSpace(in.Blocks[i].Type) == "" {
			return nil, core.BadRequest("物料类型不能为空")
		}
		if in.Blocks[i].ID == "" {
			in.Blocks[i].ID = core.NewID()
		}
		if in.Blocks[i].Props == nil {
			in.Blocks[i].Props = map[string]any{}
		}
	}
	raw, err := json.Marshal(in.Blocks)
	if err != nil {
		return nil, core.BadRequest("物料格式不合法")
	}
	if strings.TrimSpace(in.Title) != "" {
		row.Title = in.Title
	}
	row.DraftJSON = string(raw)
	if in.Style != nil {
		styleRaw, err := json.Marshal(in.Style)
		if err != nil {
			return nil, core.BadRequest("样式格式不合法")
		}
		row.StyleJSON = string(styleRaw)
	}
	row.UpdatedAt = nowUTC()
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toView(row)
	return &view, nil
}

// Publish 发布当前草稿为新版本（全量）。
func (s *Service) Publish(ctx context.Context, id string) (*View, error) {
	return s.PublishWithRollout(ctx, id, 100)
}

// PublishWithRollout 发布草稿；percent < 100 时为灰度发布，仅部分访客看到草稿。
func (s *Service) PublishWithRollout(ctx context.Context, id string, percent int) (*View, error) {
	if percent < 0 || percent > 100 {
		return nil, core.BadRequest("灰度比例需在 0-100 之间")
	}
	var row Page
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("页面不存在")
		}
		return nil, core.Internal(err)
	}
	// 全局组件页允许发布空内容（清空「应用到所有页面」的组件），其余页面必须至少有物料。
	if len(parseBlocks(row.DraftJSON)) == 0 && row.Key != globalPageKey {
		return nil, core.BadRequest("页面还没有物料，无法发布")
	}
	now := nowUTC()
	// 首次发布或全量发布：落已发布快照并生成版本。
	if percent < 100 && row.CurrentVersion > 0 {
		row.GrayPercent = percent
		row.UpdatedAt = now
		if err := s.conn(ctx).Save(&row).Error; err != nil {
			return nil, core.Internal(err)
		}
		view := toView(row)
		return &view, nil
	}
	next := row.CurrentVersion + 1
	row.CurrentVersion = next
	row.Status = StatusPublished
	row.PublishedJSON = row.DraftJSON
	row.GrayPercent = 100
	row.PublishedAt = &now
	row.UpdatedAt = now
	if err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		return tx.Create(&Version{
			ID: core.NewID(), PageID: row.ID, Version: next, Title: row.Title,
			BlocksJSON: row.PublishedJSON, CreatedAt: now,
		}).Error
	}); err != nil {
		return nil, core.Internal(err)
	}
	view := toView(row)
	return &view, nil
}

// Versions 版本列表。
func (s *Service) Versions(ctx context.Context, id string) ([]Version, error) {
	var rows []Version
	if err := s.conn(ctx).Where("page_id = ?", id).Order("version desc").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	if rows == nil {
		rows = []Version{}
	}
	return rows, nil
}

// Rollback 回滚并发布到指定版本。
func (s *Service) Rollback(ctx context.Context, id string, version int) (*View, error) {
	var snap Version
	if err := s.conn(ctx).Where("page_id = ? AND version = ?", id, version).First(&snap).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("版本不存在")
		}
		return nil, core.Internal(err)
	}
	var row Page
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		return nil, core.NotFound("页面不存在")
	}
	now := nowUTC()
	row.DraftJSON = snap.BlocksJSON
	row.PublishedJSON = snap.BlocksJSON
	row.CurrentVersion = snap.Version
	row.Status = StatusPublished
	row.PublishedAt = &now
	row.UpdatedAt = now
	if err := s.conn(ctx).Save(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toView(row)
	return &view, nil
}

// Delete 删除页面（首页不可删除）。
func (s *Service) Delete(ctx context.Context, id string) error {
	var row Page
	if err := s.conn(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		return core.NotFound("页面不存在")
	}
	if row.Key == "home" || row.IsHome {
		return core.BadRequest("当前首页不可删除，请先将其他页面设为首页")
	}
	if err := s.conn(ctx).Delete(&Page{}, "id = ?", id).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// SetHome 将页面设为该端首页：同一端仅保留一个首页标记，不修改页面标识与标题，并发布其内容。
func (s *Service) SetHome(ctx context.Context, id string) (*View, error) {
	if err := s.ensureDefaults(ctx); err != nil {
		return nil, err
	}
	var page Page
	if err := s.conn(ctx).Where("id = ?", id).First(&page).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("页面不存在")
		}
		return nil, core.Internal(err)
	}
	if page.IsHome {
		view := toView(page)
		return &view, nil
	}
	now := nowUTC()
	if err := s.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&Page{}).Where("terminal = ? AND is_home = ?", page.Terminal, true).
			Updates(map[string]any{"is_home": false, "updated_at": now}).Error; err != nil {
			return err
		}
		return tx.Model(&Page{}).Where("id = ?", page.ID).
			Updates(map[string]any{"is_home": true, "updated_at": now}).Error
	}); err != nil {
		return nil, core.Internal(err)
	}
	page.IsHome = true
	if len(parseBlocks(page.DraftJSON)) > 0 {
		if _, err := s.Publish(ctx, page.ID); err != nil {
			return nil, err
		}
	}
	if err := s.conn(ctx).Where("id = ?", page.ID).First(&page).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toView(page)
	return &view, nil
}

// PublicPage 前台读取已发布页面（默认 WAP 端）。
func (s *Service) PublicPage(ctx context.Context, key string) (*PublicView, error) {
	return s.PublicPageForTerminal(ctx, key, "", TemplateTerminalWAP)
}

// PublicPageFor 按访客标识返回灰度版本；visitor 为空时使用固定桶。
func (s *Service) PublicPageFor(ctx context.Context, key, visitor string) (*PublicView, error) {
	return s.PublicPageForTerminal(ctx, key, visitor, TemplateTerminalWAP)
}

// PublicPageForTerminal 按端与访客标识读取已发布页面。
func (s *Service) PublicPageForTerminal(ctx context.Context, key, visitor, terminal string) (*PublicView, error) {
	terminal = normalizeTerminal(terminal)
	var row Page
	query := s.conn(ctx).Where("terminal = ? AND status = ?", terminal, StatusPublished)
	if key == "home" {
		// 首页按标记读取，支持把自定义页面设为首页。
		query = query.Where("is_home = ?", true)
	} else {
		query = query.Where("page_key = ?", key)
	}
	if err := query.First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("页面未发布")
		}
		return nil, core.Internal(err)
	}
	view := &PublicView{Key: row.Key, Title: row.Title, Version: row.CurrentVersion, Blocks: parseBlocks(row.PublishedJSON), Style: parseStyle(row.StyleJSON)}
	if row.GrayPercent > 0 && row.GrayPercent < 100 && row.CurrentVersion > 0 {
		if grayBucket(visitor, key) < row.GrayPercent {
			view.Blocks = parseBlocks(row.DraftJSON)
			view.Version = row.CurrentVersion + 1
			view.Gray = true
		}
	}
	// 底部标签栏已改为全局组件：WAP 页面内不再保留 tabbar 物料，页面开关打开时注入全局配置。
	// 底部导航指向的页面（如「我的资产」）同样属于底部导航页面，即使没有单独打开页面开关也注入，
	// 保证这类页面始终以底部导航页面渲染，前端不再显示顶部导航。
	if terminal == TemplateTerminalWAP {
		view.Blocks = withoutType(view.Blocks, "tabbar")
		if g, err := s.GetGlobal(ctx, terminal); err == nil && g.Enabled && len(g.Blocks) > 0 {
			if isTruthy(view.Style["showTabbar"]) || tabbarLinksPage(g.Blocks, view.Key) {
				view.Blocks = append(view.Blocks, g.Blocks...)
			}
		}
	}
	return view, nil
}

// withoutType 去掉指定类型的物料。
func withoutType(blocks []Block, typ string) []Block {
	out := make([]Block, 0, len(blocks))
	for _, b := range blocks {
		if b.Type != typ {
			out = append(out, b)
		}
	}
	return out
}

// isTruthy 兼容样式字段里的布尔/字符串/数字写法。
func isTruthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t == "true" || t == "1"
	case float64:
		return t != 0
	case int:
		return t != 0
	}
	return false
}

// pageLinkTargets 标准装修页在底部标签栏里可能使用的链接。
func pageLinkTargets(key string) []string {
	switch key {
	case "home":
		return []string{"/", "/index", "/home", "/pages/index/index"}
	case "apps":
		return []string{"/apps", "/create", "/pages/apps/index"}
	case "assets":
		// 作品列表旧入口在 WAP 端也落到资产页（/pages/page/index?key=assets）。
		return []string{"/assets", "/p/assets", "/pages/assets/index", "/works", "/my/works"}
	case "me", "account":
		return []string{"/me", "/profile", "/account", "/pages/mine/index"}
	}
	return nil
}

// tabbarLinksPage 判断已启用的底部标签栏是否有入口指向该装修页：
// 有入口即说明该页属于底部导航页面，需要注入标签栏并由前端隐藏顶部导航。
func tabbarLinksPage(blocks []Block, key string) bool {
	if key == "" || key == globalPageKey {
		return false
	}
	targets := pageLinkTargets(key)
	for _, b := range blocks {
		if b.Type != "tabbar" || b.Props == nil {
			continue
		}
		items, ok := b.Props["items"].([]any)
		if !ok {
			continue
		}
		for _, raw := range items {
			item, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			link, _ := item["link"].(string)
			link = strings.TrimSpace(link)
			if link == "" {
				continue
			}
			pure := link
			if i := strings.IndexAny(pure, "?#"); i >= 0 {
				pure = pure[:i]
			}
			if len(pure) > 1 {
				pure = strings.TrimRight(pure, "/")
			}
			for _, target := range targets {
				if pure == target {
					return true
				}
			}
			// 自定义装修页：/p/<key> 或 /pages/page/index?key=<key>
			if pure == "/p/"+key {
				return true
			}
			if pure == "/pages/page/index" && strings.Contains(link, "key="+key) {
				return true
			}
		}
	}
	return false
}

// GlobalView 全局组件管理端视图。
type GlobalView struct {
	Terminal  string    `json:"terminal"`
	Enabled   bool      `json:"enabled"`
	Blocks    []Block   `json:"blocks"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// GlobalInput 全局组件保存入参。
type GlobalInput struct {
	Terminal string  `json:"terminal"`
	Enabled  bool    `json:"enabled"`
	Blocks   []Block `json:"blocks"`
}

// GetGlobal 读取指定端的全局组件配置；未配置时返回默认关闭的空配置。
func (s *Service) GetGlobal(ctx context.Context, terminal string) (*GlobalView, error) {
	terminal = normalizeTerminal(terminal)
	var row GlobalComponent
	err := s.conn(ctx).Where("terminal = ?", terminal).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &GlobalView{Terminal: terminal, Enabled: false, Blocks: []Block{}}, nil
	}
	if err != nil {
		return nil, core.Internal(err)
	}
	return &GlobalView{Terminal: row.Terminal, Enabled: row.Enabled, Blocks: parseBlocks(row.BlocksJSON), UpdatedAt: row.UpdatedAt}, nil
}

// PublicTabbar 前台读取 WAP 全局底部标签栏配置（未启用时返回空物料）。
func (s *Service) PublicTabbar(ctx context.Context) (*GlobalView, error) {
	g, err := s.GetGlobal(ctx, TemplateTerminalWAP)
	if err != nil {
		return nil, err
	}
	if !g.Enabled {
		return &GlobalView{Terminal: g.Terminal, Enabled: false, Blocks: []Block{}}, nil
	}
	return g, nil
}

// SaveGlobal 保存全局组件配置，仅接受底部标签栏物料。
func (s *Service) SaveGlobal(ctx context.Context, in GlobalInput) (*GlobalView, error) {
	terminal := normalizeTerminal(in.Terminal)
	blocks := make([]Block, 0, len(in.Blocks))
	for _, b := range in.Blocks {
		if b.Type != "tabbar" {
			continue
		}
		if b.ID == "" {
			b.ID = core.NewID()
		}
		if b.Props == nil {
			b.Props = map[string]any{}
		}
		blocks = append(blocks, b)
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		return nil, core.BadRequest("物料格式不合法")
	}
	now := nowUTC()
	var row GlobalComponent
	err = s.conn(ctx).Where("terminal = ?", terminal).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = GlobalComponent{Terminal: terminal, Enabled: in.Enabled, BlocksJSON: string(raw), UpdatedAt: now}
		if err := s.conn(ctx).Create(&row).Error; err != nil {
			return nil, core.Internal(err)
		}
		return &GlobalView{Terminal: terminal, Enabled: row.Enabled, Blocks: blocks, UpdatedAt: now}, nil
	}
	if err != nil {
		return nil, core.Internal(err)
	}
	if err := s.conn(ctx).Model(&GlobalComponent{}).Where("terminal = ?", terminal).
		Updates(map[string]any{"enabled": in.Enabled, "blocks_json": string(raw), "updated_at": now}).Error; err != nil {
		return nil, core.Internal(err)
	}
	return &GlobalView{Terminal: terminal, Enabled: in.Enabled, Blocks: blocks, UpdatedAt: now}, nil
}

// grayBucket 将访客稳定映射到 0-99 的桶。
func grayBucket(visitor, key string) int {
	seed := visitor
	if seed == "" {
		seed = "anonymous"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed + "|" + key))
	return int(h.Sum32() % 100)
}

// Duplicate 将页面草稿另存为新页面（模板另存 / 多页面复制）。
func (s *Service) Duplicate(ctx context.Context, id, key, title string) (*View, error) {
	var src Page
	if err := s.conn(ctx).Where("id = ?", id).First(&src).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("页面不存在")
		}
		return nil, core.Internal(err)
	}
	key = strings.TrimSpace(key)
	if key == "" {
		key = strings.TrimSpace(src.Key) + "-copy"
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = src.Title + " 副本"
	}
	var count int64
	if err := s.conn(ctx).Model(&Page{}).Where("page_key = ? AND terminal = ?", key, src.Terminal).Count(&count).Error; err != nil {
		return nil, core.Internal(err)
	}
	if count > 0 {
		return nil, core.BadRequest("页面标识已存在：" + key)
	}
	blocks := parseBlocks(src.DraftJSON)
	rawBlocks, err := json.Marshal(cloneBlocks(blocks))
	if err != nil {
		return nil, core.Internal(err)
	}
	now := nowUTC()
	row := Page{
		ID: core.NewID(), Key: key, Terminal: src.Terminal, Title: title, Status: StatusDraft,
		DraftJSON: string(rawBlocks), PublishedJSON: "[]",
		GrayPercent: 100, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.conn(ctx).Create(&row).Error; err != nil {
		return nil, core.Internal(err)
	}
	view := toView(row)
	return &view, nil
}

func cloneBlocks(blocks []Block) []Block {
	out := make([]Block, 0, len(blocks))
	for _, item := range blocks {
		item.ID = core.NewID()
		out = append(out, item)
	}
	return out
}

// PublicMenu 前台可用页面列表（默认 WAP 端）。
func (s *Service) PublicMenu(ctx context.Context) ([]map[string]string, error) {
	return s.PublicMenuForTerminal(ctx, "")
}

// PublicMenuForTerminal 按端返回前台可用页面列表。
func (s *Service) PublicMenuForTerminal(ctx context.Context, terminal string) ([]map[string]string, error) {
	terminal = normalizeTerminal(terminal)
	var rows []Page
	if err := s.conn(ctx).Where("terminal = ? AND status = ?", terminal, StatusPublished).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].CreatedAt.Before(rows[j].CreatedAt) })
	out := make([]map[string]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]string{"key": row.Key, "title": row.Title})
	}
	return out, nil
}

// PreviewDraft 管理端预览草稿。
func (s *Service) PreviewDraft(ctx context.Context, id string) (*PublicView, error) {
	view, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return &PublicView{Key: view.Key, Title: view.Title, Version: view.CurrentVersion, Blocks: view.Blocks}, nil
}
