package middleware

import (
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/gin-gonic/gin"
)

// RateLimit 固定窗口限流（Redis 原子计数，降级内存）。
func RateLimit(c cache.Cache, limit int, window time.Duration) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		path := ctx.FullPath()
		if path == "" {
			path = ctx.Request.URL.Path
		}
		key := "rl:" + path + ":" + ctx.ClientIP()
		count, err := c.Increment(ctx.Request.Context(), key, window)
		if err != nil {
			ctx.Next()
			return
		}
		if count > int64(limit) {
			core.Fail(ctx, core.TooManyRequests("操作过于频繁，请稍后再试"))
			return
		}
		ctx.Next()
	}
}
