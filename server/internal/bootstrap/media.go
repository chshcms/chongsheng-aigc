package bootstrap

import (
	"io"
	"mime"
	"net/http"
	"net/url"
	pathpkg "path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// serveMedia 附件中转：数据库只保存对象路径，访问时按路径命名空间解析存储配置并跳转。
// 本机存储跳转到 /storage 或公网地址，云存储跳转到实时生成的预签名地址，避免历史链接过期。
func (c *Container) serveMedia(ctx *gin.Context) {
	raw, uerr := url.PathUnescape(ctx.Param("path"))
	if uerr != nil {
		ctx.Status(http.StatusNotFound)
		return
	}
	path := strings.Trim(strings.TrimSpace(raw), "/")
	if path == "" || hasDotSegment(path) {
		ctx.Status(http.StatusNotFound)
		return
	}
	reqCtx := ctx.Request.Context()
	cfg, err := c.Tenant.Service().ResolveStorageForObject(reqCtx, path)
	if err != nil {
		ctx.Status(http.StatusBadGateway)
		return
	}
	st, err := c.StorageManager.ForConfig(cfg)
	if err != nil {
		ctx.Status(http.StatusBadGateway)
		return
	}
	// inline=1 时由服务端直接中转对象内容，供浏览器 fetch/XHR 读取（避免云存储跳转后缺少 CORS 头）。
	if strings.TrimSpace(ctx.Query("inline")) == "1" {
		rc, err := st.Get(reqCtx, path)
		if err != nil {
			ctx.Status(http.StatusBadGateway)
			return
		}
		defer rc.Close()
		contentType := mime.TypeByExtension(strings.ToLower(pathpkg.Ext(path)))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		ctx.Header("Content-Type", contentType)
		ctx.Header("Cache-Control", "private, max-age=300")
		ctx.Status(http.StatusOK)
		_, _ = io.Copy(ctx.Writer, rc)
		return
	}
	target, err := st.URL(reqCtx, path, 10*time.Minute)
	if err != nil {
		ctx.Status(http.StatusBadGateway)
		return
	}
	// 中转地址本身不缓存过期时间，仅短暂缓存跳转结果，降低重复解析开销。
	ctx.Header("Cache-Control", "private, max-age=300")
	ctx.Redirect(http.StatusFound, target)
}

// hasDotSegment 拒绝含点路径段的请求，避免目录穿越与隐藏文件访问。
func hasDotSegment(path string) bool {
	if strings.Contains(path, "//") {
		return true
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}
