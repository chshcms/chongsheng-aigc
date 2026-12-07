package core

import "context"

type tenantCtxKey struct{}

// TenantContext 租户请求上下文。
type TenantContext struct {
	ID     string
	Code   string
	Name   string
	Mode   string
	AIMode string
	DBKey  string // schema 模式为 schema 名
	DSN    string // database 模式的明文连接串（仅在内存中传递，不落日志）
}

// WithTenant 写入租户上下文。
func WithTenant(ctx context.Context, tc *TenantContext) context.Context {
	return context.WithValue(ctx, tenantCtxKey{}, tc)
}

// TenantFrom 读取租户上下文。
func TenantFrom(ctx context.Context) *TenantContext {
	if ctx == nil {
		return nil
	}
	tc, _ := ctx.Value(tenantCtxKey{}).(*TenantContext)
	return tc
}

type platformCtxKey struct{}

// WithPlatform 标记平台上下文（跳过租户过滤，仅允许平台表与跨租户只读聚合）。
func WithPlatform(ctx context.Context) context.Context {
	return context.WithValue(ctx, platformCtxKey{}, true)
}

// IsPlatform 是否为平台上下文。
func IsPlatform(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	ok, _ := ctx.Value(platformCtxKey{}).(bool)
	return ok
}

type traceCtxKey struct{}

// WithTraceID 写入 TraceID。
func WithTraceID(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceCtxKey{}, traceID)
}

// TraceIDFrom 读取 TraceID。
func TraceIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(traceCtxKey{}).(string)
	return v
}

type authCtxKey struct{}

// SubjectType 主体类型。
type SubjectType string

const (
	SubjectPlatform SubjectType = "platform_user"
	SubjectMember   SubjectType = "member"
	SubjectEndUser  SubjectType = "end_user"
)

// AuthContext 认证后的主体上下文。
type AuthContext struct {
	SubjectType SubjectType
	SubjectID   string
	AccountID   string
	Name        string
	Avatar      string
	TenantID    string
	TenantCode  string
	Roles       []string
	Permissions map[string]struct{}
	SID         string
}

func (a *AuthContext) HasPermission(code string) bool {
	if a == nil {
		return false
	}
	if _, ok := a.Permissions["*"]; ok {
		return true
	}
	_, ok := a.Permissions[code]
	return ok
}

// WithAuth 写入认证上下文。
func WithAuth(ctx context.Context, auth *AuthContext) context.Context {
	return context.WithValue(ctx, authCtxKey{}, auth)
}

// AuthFrom 读取认证上下文。
func AuthFrom(ctx context.Context) *AuthContext {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(authCtxKey{}).(*AuthContext)
	return v
}
