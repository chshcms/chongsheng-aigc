package tenant

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// MiniAppConfig 读取当前站点小程序配置。
func (h *Handler) MiniAppConfig(c *gin.Context) {
	view, err := h.svc.MiniAppConfigView(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SaveMiniAppConfig 保存当前站点小程序配置。
func (h *Handler) SaveMiniAppConfig(c *gin.Context) {
	var req MiniAppConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveMiniAppConfig(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// MiniAppVersion 读取小程序版本与上传记录。
func (h *Handler) MiniAppVersion(c *gin.Context) {
	view, err := h.svc.MiniAppVersion(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// PublishMiniApp 一键上传体验版。
func (h *Handler) PublishMiniApp(c *gin.Context) {
	var req MiniAppPublishInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	release, err := h.svc.PublishMiniApp(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, release)
}

// GetMiniAppSettings 平台级小程序配置。
func (h *Handler) GetMiniAppSettings(c *gin.Context) {
	view, err := h.svc.MiniAppGlobalSettings(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SaveMiniAppSettings 保存平台级小程序配置。
func (h *Handler) SaveMiniAppSettings(c *gin.Context) {
	var req MiniAppGlobalSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveMiniAppGlobalSettings(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// UploadMiniAppPackage 上传小程序构建产物 zip。
func (h *Handler) UploadMiniAppPackage(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		core.Fail(c, core.BadRequest("请选择构建产物压缩包"))
		return
	}
	view, err := h.svc.UploadMiniAppPackage(c.Request.Context(), file)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}
