package bootstrap

import (
	"context"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/middleware"
	"github.com/gin-gonic/gin"
)

// NewRouter 装配全局中间件与模块路由。
func (c *Container) NewRouter() *gin.Engine {
	if c.Config.Env == "prod" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.Use(
		middleware.Recovery(),
		middleware.TraceID(),
		middleware.AccessLog(),
		middleware.Metrics(),
		middleware.CORS(c.Config.HTTP.CORSOrigins),
		middleware.Tenant(c.JWT, c.Tenant.Service(), c.Config.Tenant.DefaultCode),
	)

	api := r.Group("/api")
	if c.Config.Storage.Driver == "local" {
		// Windows 注册表中 .svg 的 MIME 可能是 image/svg，浏览器需 image/svg+xml 才会渲染。
		_ = mime.AddExtensionType(".svg", "image/svg+xml")
		// 前端直接以 /storage/** 引用生成的媒体资产与插件前端模块，必须可匿名访问；
		// 但禁止目录列表，避免暴露存储目录结构与文件清单。
		_ = mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8")
		_ = mime.AddExtensionType(".wasm", "application/wasm")
		r.StaticFS("/storage", onlyFilesFS{http.Dir(c.Config.Storage.LocalRoot)})
	}
	api.GET("/healthz", func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{"status": "ok", "ts": time.Now().Unix()})
	})
	// 附件中转：数据库只存对象路径，访问时按存储配置实时跳转，云存储链接不会过期。
	api.GET("/media/*path", c.serveMedia)
	// 媒体缩略图：列表按显示宽度加载小图与视频封面，避免原图解码卡顿。
	api.GET("/media-thumb/*path", c.serveMediaThumb)
	api.GET("/metrics", middleware.MetricsHandler())
	api.GET("/readyz", func(ctx *gin.Context) {
		sqlDB, err := c.DB.DB()
		if err == nil {
			pingCtx, cancel := context.WithTimeout(ctx.Request.Context(), 2*time.Second)
			defer cancel()
			err = sqlDB.PingContext(pingCtx)
		}
		if err != nil {
			ctx.JSON(http.StatusServiceUnavailable, gin.H{"status": "degraded", "db": "down"})
			return
		}
		ctx.JSON(http.StatusOK, gin.H{"status": "ok", "db": "up"})
	})

	registrar := c.Registry.Registrar()
	grouped := make(map[core.Audience][]core.Route)
	for _, item := range registrar.All() {
		grouped[item.Audience] = append(grouped[item.Audience], item.Route)
	}

	for _, audience := range []core.Audience{core.AudiencePlatform, core.AudienceAdmin, core.AudienceClient, core.AudienceOpen, core.AudienceAny} {
		routes := grouped[audience]
		if len(routes) == 0 {
			continue
		}
		authAudience := audience
		if audience == core.AudienceAny {
			// 通用 AI 网关允许任意已登录主体。
			authAudience = ""
		}
		base := api.Group(strings.TrimPrefix(audience.BasePath(), "/api"))
		protected := base.Group("", middleware.AuthN(c.JWT, authAudience, c.IAM.Service()))
		for _, route := range routes {
			target := base
			if !route.Public {
				target = protected
			}
			handlers := make([]gin.HandlerFunc, 0, len(route.Middlewares)+2)
			if route.Permission != "" {
				handlers = append(handlers, middleware.RequirePerm(route.Permission))
			}
			handlers = append(handlers, route.Middlewares...)
			// 公开路由的可选鉴权：挂在 base group 上，匿名放行、带 token 时解析身份。
			if route.OptionalAuth {
				handlers = append(handlers, middleware.AuthOptional(c.JWT, c.IAM.Service()))
			}
			handlers = append(handlers, route.Handler)
			target.Handle(route.Method, route.Path, handlers...)
		}
	}

	r.NoRoute(func(ctx *gin.Context) {
		core.Fail(ctx, core.NotFound("接口不存在"))
	})
	return r
}

// onlyFilesFS 包装静态文件系统：目录请求一律返回不存在，关闭目录列表能力。
type onlyFilesFS struct {
	fs http.FileSystem
}

// storageHiddenRootFiles 存储根目录下禁止匿名访问的敏感文件。
// instance_id 与授权绑定，market_device_key 用于加密本机设备私钥，均不可外泄。
var storageHiddenRootFiles = map[string]struct{}{
	"instance_id":           {},
	"market_device_key":     {},
	"market_license_pubkey": {},
}

// storageAppAssetExts 应用目录下允许匿名访问的前端资源扩展名。
// 后端可执行文件、授权缓存（.cs_license_*）等一律不可下载。
var storageAppAssetExts = map[string]struct{}{
	".mjs": {}, ".js": {}, ".css": {}, ".map": {}, ".wasm": {},
	".png": {}, ".jpg": {}, ".jpeg": {}, ".gif": {}, ".webp": {}, ".svg": {}, ".ico": {}, ".avif": {},
	".woff": {}, ".woff2": {}, ".ttf": {}, ".otf": {}, ".eot": {},
	".mp3": {}, ".wav": {}, ".mp4": {}, ".webm": {},
	".json": {},
}

// storagePathAllowed 判断 /storage 下的路径是否允许匿名访问。
func storagePathAllowed(name string) bool {
	rel := strings.TrimPrefix(strings.ReplaceAll(name, "\\", "/"), "/")
	if rel == "" {
		return false
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		// 禁止点文件、点目录与空路径段，挡掉 .cs_license_* 等隐藏文件。
		if part == "" || strings.HasPrefix(part, ".") {
			return false
		}
	}
	if len(parts) == 1 {
		_, hidden := storageHiddenRootFiles[parts[0]]
		return !hidden
	}
	// 应用目录只放行前端资源，后端二进制与授权文件不经静态服务暴露。
	if parts[0] == "apps" {
		_, ok := storageAppAssetExts[strings.ToLower(path.Ext(parts[len(parts)-1]))]
		return ok
	}
	return true
}

func (f onlyFilesFS) Open(name string) (http.File, error) {
	if !storagePathAllowed(name) {
		return nil, os.ErrNotExist
	}
	file, err := f.fs.Open(name)
	if err != nil {
		return nil, err
	}
	stat, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if stat.IsDir() {
		_ = file.Close()
		return nil, os.ErrNotExist
	}
	return file, nil
}
