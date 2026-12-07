package core

import (
	"context"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Audience 路由受众分组。
type Audience string

const (
	AudiencePlatform Audience = "platform"
	AudienceAdmin    Audience = "admin"
	AudienceClient   Audience = "client"
	AudienceOpen     Audience = "open"
	// AudienceAny 挂载在 /api/v1 下的通用已登录接口（如 AI 网关），不限制主体类型。
	AudienceAny Audience = "any"
)

// BasePath 受众路由前缀。
func (a Audience) BasePath() string {
	if a == AudienceAny {
		return "/api/v1"
	}
	return "/api/v1/" + string(a)
}

// Migration 模块迁移。Version 必须从 1 开始连续递增。
type Migration struct {
	Module  string
	Version int64
	Name    string
	Up      func(ctx context.Context, db *gorm.DB) error
}

// Permission 权限码定义。
type Permission struct {
	Code   string
	Name   string
	Module string
	Type   string // menu | button | api
}

// Menu 菜单定义，由后端按权限过滤后下发前端。
type Menu struct {
	Key        string   `json:"key"`
	Parent     string   `json:"-"`
	Title      string   `json:"title"`
	Icon       string   `json:"icon"`
	Path       string   `json:"path"`
	Component  string   `json:"component"`
	Permission string   `json:"perm"`
	Audience   Audience `json:"-"`
	Sort       int      `json:"sort"`
	Children   []Menu   `json:"children,omitempty"`
}

// Route 路由定义。
type Route struct {
	Method     string
	Path       string
	Permission string
	Public     bool
	// OptionalAuth 表示公开路由仍尝试解析登录态：无 token 匿名放行，token 无效则拒绝。
	OptionalAuth bool
	Middlewares  []gin.HandlerFunc
	Handler      gin.HandlerFunc
}

type RouteOption func(*Route)

// Public 标记为公开路由（免鉴权）。
func Public() RouteOption { return func(r *Route) { r.Public = true } }

// Optional 标记公开路由为可选鉴权：已登录时写入认证上下文，匿名时直接放行。
func Optional() RouteOption { return func(r *Route) { r.OptionalAuth = true } }

// Perm 指定路由级权限码。
func Perm(code string) RouteOption { return func(r *Route) { r.Permission = code } }

// Use 追加路由级中间件（在鉴权之后执行）。
func Use(mw ...gin.HandlerFunc) RouteOption {
	return func(r *Route) { r.Middlewares = append(r.Middlewares, mw...) }
}

// RouteRegistrar 模块注册路由的入口。
type RouteRegistrar struct {
	routes []RegisteredRoute
}

// RegisteredRoute 带受众信息的路由。
type RegisteredRoute struct {
	Audience Audience
	Route    Route
}

func NewRouteRegistrar() *RouteRegistrar {
	return &RouteRegistrar{}
}

func (r *RouteRegistrar) Add(audience Audience, method, path string, handler gin.HandlerFunc, opts ...RouteOption) {
	route := Route{Method: method, Path: path, Handler: handler}
	for _, opt := range opts {
		opt(&route)
	}
	r.routes = append(r.routes, RegisteredRoute{Audience: audience, Route: route})
}

// All 返回全部路由，供网关装配与冲突校验。
func (r *RouteRegistrar) All() []RegisteredRoute { return r.routes }

// Module 模块契约，见 docs/02-backend.md 2.1。
type Module interface {
	Name() string
	Migrations() []Migration
	RegisterRoutes(r *RouteRegistrar)
	Permissions() []Permission
	Menus() []Menu
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}

// BaseModule 提供空实现的模块基类，减少样板代码。
type BaseModule struct{}

func (BaseModule) Migrations() []Migration        { return nil }
func (BaseModule) RegisterRoutes(*RouteRegistrar) {}
func (BaseModule) Permissions() []Permission      { return nil }
func (BaseModule) Menus() []Menu                  { return nil }
func (BaseModule) Start(context.Context) error    { return nil }
func (BaseModule) Stop(context.Context) error     { return nil }

// MethodPath 路由唯一键。
func (r Route) MethodPath() string { return r.Method + " " + r.Path }
