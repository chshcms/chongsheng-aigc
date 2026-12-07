package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Recovery 捕获 panic 并返回统一错误结构。
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				slog.ErrorContext(c.Request.Context(), "panic recovered", "panic", r, "path", c.Request.URL.Path)
				c.AbortWithStatusJSON(http.StatusInternalServerError, core.Response{
					Code:      core.CodeInternal,
					Message:   "服务内部错误",
					TraceID:   core.TraceIDFrom(c.Request.Context()),
					Timestamp: time.Now().UnixMilli(),
				})
			}
		}()
		c.Next()
	}
}

// TraceID 生成/透传 TraceID，并写入响应头。
func TraceID() gin.HandlerFunc {
	return func(c *gin.Context) {
		traceID := c.GetHeader("X-Request-Id")
		if traceID == "" {
			traceID = core.NewID()
		}
		ctx := core.WithTraceID(c.Request.Context(), traceID)
		c.Request = c.Request.WithContext(ctx)
		c.Header("X-Request-Id", traceID)
		c.Next()
	}
}

// AccessLog 结构化访问日志。
func AccessLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		ctx := c.Request.Context()
		attrs := []any{
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"latency_ms", time.Since(start).Milliseconds(),
			"ip", c.ClientIP(),
		}
		if tc := core.TenantFrom(ctx); tc != nil {
			attrs = append(attrs, "tenant_id", tc.ID)
		}
		if auth := core.AuthFrom(ctx); auth != nil {
			attrs = append(attrs, "user_id", auth.SubjectID)
		}
		slog.InfoContext(ctx, "http request", attrs...)
	}
}
