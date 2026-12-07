package middleware

import (
	"context"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// TokenVerifier 校验 access token 并返回认证上下文。
type TokenVerifier interface {
	Verify(token string) (*core.AuthContext, error)
}

// TenantResolver 按编码或域名解析租户。
type TenantResolver interface {
	ResolveByID(ctx context.Context, id string) (*core.TenantContext, error)
	ResolveByCode(ctx context.Context, code string) (*core.TenantContext, error)
	ResolveByDomain(ctx context.Context, domain string) (*core.TenantContext, error)
}

// AuthEnricher 在鉴权后加载实时权限并校验会话（由 iam 模块实现）。
type AuthEnricher interface {
	EnrichAuth(ctx context.Context) error
}

// AuthN 校验 Bearer Token，并校验受众；可选注入权限加载器。
func AuthN(verifier TokenVerifier, audience core.Audience, enrichers ...AuthEnricher) gin.HandlerFunc {
	var enricher AuthEnricher
	if len(enrichers) > 0 {
		enricher = enrichers[0]
	}
	return func(c *gin.Context) {
		token := bearerToken(c.GetHeader("Authorization"))
		if token == "" {
			core.Fail(c, core.Unauthorized("未登录或登录已过期"))
			return
		}
		auth, err := verifier.Verify(token)
		if err != nil {
			core.Fail(c, core.Unauthorized("登录状态无效"))
			return
		}
		if string(audience) != "" && auth.SubjectType != subjectFor(audience) {
			core.Fail(c, core.Forbidden("无权访问该端接口"))
			return
		}
		ctx := core.WithAuth(c.Request.Context(), auth)
		c.Request = c.Request.WithContext(ctx)
		if enricher != nil {
			if err := enricher.EnrichAuth(ctx); err != nil {
				core.Fail(c, err)
				return
			}
		}
		c.Next()
	}
}

// AuthOptional 可选鉴权：无 Bearer Token 时匿名放行；有 Token 但校验失败返回 401；
// 校验成功写入认证上下文并执行 enricher。不限制主体类型，便于插件公开页面识别登录用户。
func AuthOptional(verifier TokenVerifier, enrichers ...AuthEnricher) gin.HandlerFunc {
	var enricher AuthEnricher
	if len(enrichers) > 0 {
		enricher = enrichers[0]
	}
	return func(c *gin.Context) {
		token := bearerToken(c.GetHeader("Authorization"))
		if token == "" {
			c.Next()
			return
		}
		auth, err := verifier.Verify(token)
		if err != nil {
			core.Fail(c, core.Unauthorized("登录状态无效"))
			return
		}
		ctx := core.WithAuth(c.Request.Context(), auth)
		c.Request = c.Request.WithContext(ctx)
		if enricher != nil {
			if err := enricher.EnrichAuth(ctx); err != nil {
				core.Fail(c, err)
				return
			}
		}
		c.Next()
	}
}

// TenantMismatchHook 跨租户越权尝试回调（写入审计）。
var TenantMismatchHook func(ctx context.Context, jwtTenantID, headerCode string)

// SetTenantMismatchHook 注册越权尝试审计回调。
func SetTenantMismatchHook(fn func(ctx context.Context, jwtTenantID, headerCode string)) {
	TenantMismatchHook = fn
}

// RequirePerm 路由级权限校验。
func RequirePerm(code string) gin.HandlerFunc {
	return func(c *gin.Context) {
		auth := core.AuthFrom(c.Request.Context())
		if auth == nil || !auth.HasPermission(code) {
			core.Fail(c, core.Forbidden("无操作权限"))
			return
		}
		c.Next()
	}
}

// Tenant 解析租户上下文。优先级：JWT tid > X-Tenant-Code > Host > 默认租户。
func Tenant(verifier TokenVerifier, resolver TenantResolver, defaultCode string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		var tokenTenant *core.TenantContext
		if token := bearerToken(c.GetHeader("Authorization")); token != "" {
			if auth, err := verifier.Verify(token); err == nil && auth.TenantID != "" {
				if resolved, err := resolver.ResolveByID(ctx, auth.TenantID); err == nil {
					tokenTenant = resolved
				}
			}
		}

		var tc *core.TenantContext
		if tokenTenant != nil {
			tc = tokenTenant
		}

		if code := siteCode(c); code != "" {
			resolved, err := resolver.ResolveByCode(ctx, code)
			if err != nil {
				core.Fail(c, err)
				return
			}
			if tc != nil && tc.ID != resolved.ID {
				if TenantMismatchHook != nil {
					TenantMismatchHook(ctx, tc.ID, code)
				}
				core.Fail(c, core.TenantMismatch())
				return
			}
			tc = resolved
		}

		if tc == nil {
			host := requestHost(c)
			if host != "" {
				if resolved, err := resolver.ResolveByDomain(ctx, host); err == nil {
					tc = resolved
				}
			}
		}

		if tc == nil && defaultCode != "" {
			if resolved, err := resolver.ResolveByCode(ctx, defaultCode); err == nil {
				tc = resolved
			}
		}

		if tc != nil {
			ctx = core.WithTenant(ctx, tc)
			c.Request = c.Request.WithContext(ctx)
		}
		c.Next()
	}
}

func siteCode(c *gin.Context) string {
	if code := strings.TrimSpace(c.GetHeader("X-Site-Code")); code != "" {
		return code
	}
	return strings.TrimSpace(c.GetHeader("X-Tenant-Code"))
}

func requestHost(c *gin.Context) string {
	host := c.Request.Host
	if idx := strings.LastIndex(host, ":"); idx > 0 && !strings.Contains(host, "]") {
		host = host[:idx]
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" || host == "127.0.0.1" {
		return ""
	}
	return host
}

func bearerToken(header string) string {
	if header == "" {
		return ""
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func subjectFor(audience core.Audience) core.SubjectType {
	switch audience {
	case core.AudiencePlatform:
		return core.SubjectPlatform
	case core.AudienceAdmin:
		return core.SubjectMember
	case core.AudienceClient:
		return core.SubjectEndUser
	default:
		return ""
	}
}
