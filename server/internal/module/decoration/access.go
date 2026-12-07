package decoration

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	qrcode "github.com/skip2/go-qrcode"
)

// SiteAccessProvider 由租户模块提供站点域名与小程序码能力，避免模块直接依赖。
type SiteAccessProvider interface {
	PrimarySiteURL(ctx context.Context) (string, error)
	MiniAppCode(ctx context.Context, page, scene string) ([]byte, error)
}

// SetSiteAccess 注入站点访问能力，用于页面扫码入口。
func (s *Service) SetSiteAccess(p SiteAccessProvider) { s.siteAccess = p }

// PageAccess 页面访问入口：内置页面、自定义页面与固定功能页。
type PageAccess struct {
	ID          string `json:"id,omitempty"`
	Key         string `json:"key"`
	Title       string `json:"title"`
	Status      string `json:"status,omitempty"`
	Terminal    string `json:"terminal,omitempty"`
	Builtin     bool   `json:"builtin"`
	Decoratable bool   `json:"decoratable"`
	IsHome      bool   `json:"isHome"`
	H5Path      string `json:"h5Path"`
	H5URL       string `json:"h5Url"`
	MiniAppPath string `json:"miniAppPath"`
	H5QR        string `json:"h5Qr"`
}

type builtinPage struct {
	Key   string
	Title string
	H5    string
	Mini  string
}

var builtinPages = []builtinPage{
	{Key: "home", Title: "首页", H5: "/", Mini: "pages/index/index"},
	{Key: "works", Title: "作品列表", H5: "/works", Mini: "pages/works/index"},
	{Key: "apps", Title: "应用列表", H5: "/apps", Mini: "pages/apps/index"},
	{Key: "assets", Title: "资产", H5: "/assets", Mini: "pages/assets/index"},
	{Key: "me", Title: "我的", H5: "/me", Mini: "pages/mine/index"},
}

// fixedPage 站点固定功能页：仅展示访问入口，不支持装修。
type fixedPage struct {
	Key   string
	Title string
	H5    string
	Mini  string
}

// fixedPages 前端全部固定页面（与内置可装修页重复的 /works、/apps 由内置页展示）。
var fixedPages = []fixedPage{
	{Key: "templates", Title: "模板中心", H5: "/templates"},
	{Key: "pricing", Title: "价格套餐", H5: "/pricing"},
	{Key: "member", Title: "会员中心", H5: "/member"},
	{Key: "recharge", Title: "积分充值", H5: "/recharge"},
	{Key: "orders", Title: "我的订单", H5: "/orders"},
	{Key: "tasks", Title: "任务记录", H5: "/tasks", Mini: "pages/tasks/index"},
	{Key: "ledger", Title: "余额记录", H5: "/ledger"},
	{Key: "feedback", Title: "在线反馈", H5: "/feedback"},
	{Key: "invite", Title: "邀请有礼", H5: "/invite"},
	{Key: "login", Title: "登录", H5: "/login"},
	{Key: "register", Title: "注册", H5: "/register"},
	{Key: "forgot", Title: "忘记密码", H5: "/forgot"},
	{Key: "profile", Title: "个人中心", H5: "/profile"},
	{Key: "myworks", Title: "我的作品", H5: "/my/works", Mini: "pages/my/works/index"},
	{Key: "agents", Title: "智能体", H5: "/agents", Mini: "pages/agents/index"},
	{Key: "settings", Title: "账号设置", H5: "/settings"},
	{Key: "notifications", Title: "消息通知", H5: "/notifications", Mini: "pages/notices/index"},
	{Key: "help", Title: "帮助中心", H5: "/help"},
	{Key: "contact", Title: "联系我们", H5: "/contact"},
	{Key: "about", Title: "关于我们", H5: "/about"},
	{Key: "privacy", Title: "隐私政策", H5: "/privacy"},
	{Key: "terms", Title: "服务协议", H5: "/terms"},
}

// fixedPageMini 返回固定页对应的小程序路径，未显式配置时按 H5 路径推导。
func fixedPageMini(item fixedPage) string {
	if item.Mini != "" {
		return item.Mini
	}
	path := strings.Trim(item.H5, "/")
	if path == "" {
		return ""
	}
	return "pages/" + path + "/index"
}

func builtinPageByKey(key string) (builtinPage, bool) {
	for _, item := range builtinPages {
		if item.Key == key {
			return item, true
		}
	}
	return builtinPage{}, false
}

func miniappPagePath(path string) string {
	if idx := strings.Index(path, "?"); idx >= 0 {
		return path[:idx]
	}
	return path
}

func qrDataURL(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	png, err := qrcode.Encode(value, qrcode.Medium, 320)
	if err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
}

// PageAccessList 返回指定端（pc/wap）的全部页面访问入口，附带 H5 二维码。
func (s *Service) PageAccessList(ctx context.Context, terminal string) ([]PageAccess, error) {
	terminal = normalizeTerminal(terminal)
	if _, err := tenantIDOf(ctx); err != nil {
		return nil, err
	}
	if err := s.ensureDefaults(ctx); err != nil {
		return nil, err
	}
	base := ""
	if s.siteAccess != nil {
		if url, err := s.siteAccess.PrimarySiteURL(ctx); err == nil {
			base = strings.TrimRight(strings.TrimSpace(url), "/")
		}
	}
	out := make([]PageAccess, 0, len(builtinPages))
	seen := map[string]bool{}
	var pages []Page
	if err := s.conn(ctx).Where("terminal = ?", terminal).Order("created_at asc").Find(&pages).Error; err != nil {
		return nil, core.Internal(err)
	}
	pageByKey := make(map[string]Page, len(pages))
	for _, page := range pages {
		pageByKey[page.Key] = page
	}
	for _, item := range builtinPages {
		url := ""
		if base != "" {
			url = base + item.H5
		}
		row := PageAccess{
			Key: item.Key, Title: item.Title, Builtin: true, Decoratable: true, Terminal: terminal, H5Path: item.H5,
			H5URL: url, MiniAppPath: item.Mini, H5QR: qrDataURL(url),
		}
		if page, ok := pageByKey[item.Key]; ok {
			row.ID = page.ID
			row.Status = page.Status
			row.Title = page.Title
			row.IsHome = page.IsHome
		}
		out = append(out, row)
		seen[item.Key] = true
	}
	for _, page := range pages {
		if seen[page.Key] {
			continue
		}
		path := "/p/" + page.Key
		miniPath := "pages/page/index?key=" + page.Key
		// 应用装修页（app-<应用编码>）对应用户端统一应用入口，而非自定义页面路径。
		if strings.HasPrefix(page.Key, "app-") {
			code := strings.TrimPrefix(page.Key, "app-")
			path = "/app/" + code
			miniPath = "pages/apps/detail?code=" + code
		}
		url := ""
		if base != "" {
			url = base + path
		}
		out = append(out, PageAccess{
			ID: page.ID, Key: page.Key, Title: page.Title, Status: page.Status, Builtin: false, Decoratable: true, IsHome: page.IsHome,
			Terminal: terminal, H5Path: path, H5URL: url, MiniAppPath: miniPath, H5QR: qrDataURL(url),
		})
	}
	for _, item := range fixedPages {
		url := ""
		if base != "" && item.H5 != "" {
			url = base + item.H5
		}
		out = append(out, PageAccess{
			Key: item.Key, Title: item.Title, Terminal: terminal, Decoratable: false,
			H5Path: item.H5, H5URL: url, MiniAppPath: fixedPageMini(item), H5QR: qrDataURL(url),
		})
	}
	return out, nil
}

// QRCodeImage 将访问链接生成二维码图片（data URL）。
// 用于租户未绑定独立域名时，按后台当前访问域名生成 H5 二维码。
func (s *Service) QRCodeImage(ctx context.Context, link string) (string, error) {
	if _, err := tenantIDOf(ctx); err != nil {
		return "", err
	}
	link = strings.TrimSpace(link)
	if link == "" {
		return "", core.BadRequest("访问链接不能为空")
	}
	if len(link) > 1024 {
		return "", core.BadRequest("访问链接过长")
	}
	image := qrDataURL(link)
	if image == "" {
		return "", core.Internal(fmt.Errorf("二维码生成失败"))
	}
	return image, nil
}

// MiniAppCode 生成页面小程序码，返回 data URL。
func (s *Service) MiniAppCode(ctx context.Context, key string) (string, error) {
	if _, err := tenantIDOf(ctx); err != nil {
		return "", err
	}
	if s.siteAccess == nil {
		return "", core.BadRequest("小程序码服务未配置")
	}
	item, ok := builtinPageByKey(strings.TrimSpace(key))
	page, scene := "", strings.TrimSpace(key)
	if ok {
		page = miniappPagePath(item.Mini)
	}
	if page == "" {
		page = "pages/page/index"
	}
	png, err := s.siteAccess.MiniAppCode(ctx, page, scene)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), nil
}
