package decoration

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// ListTemplates 平台模版列表。
func (h *Handler) ListTemplates(c *gin.Context) {
	list, err := h.svc.ListTemplates(c.Request.Context(), c.Query("keyword"), c.Query("status"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// GetTemplate 读取单个平台模版。
func (h *Handler) GetTemplate(c *gin.Context) {
	view, err := h.svc.GetTemplate(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// CreateTemplate 新建平台模版。
func (h *Handler) CreateTemplate(c *gin.Context) {
	var req TemplateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveTemplate(c.Request.Context(), "", req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SaveTemplate 更新平台模版。
func (h *Handler) SaveTemplate(c *gin.Context) {
	var req TemplateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveTemplate(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// UploadTemplateAsset 上传模版资源（图片 / 视频）。
func (h *Handler) UploadTemplateAsset(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		core.Fail(c, core.BadRequest("请选择要上传的文件"))
		return
	}
	f, err := file.Open()
	if err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	defer f.Close()
	url, err := h.svc.UploadTemplateAsset(
		c.Request.Context(), c.Query("kind"), file.Filename, file.Header.Get("Content-Type"), f, file.Size,
	)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"url": url})
}

// UploadSiteImage 上传站点品牌图片（Logo）。
func (h *Handler) UploadSiteImage(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		core.Fail(c, core.BadRequest("请选择要上传的文件"))
		return
	}
	f, err := file.Open()
	if err != nil {
		core.Fail(c, core.Internal(err))
		return
	}
	defer f.Close()
	url, err := h.svc.UploadSiteImage(c.Request.Context(), file.Filename, file.Header.Get("Content-Type"), f, file.Size)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"url": url})
}

// SaveTemplateDesign 保存模版装修（物料 + 页面样式）。
func (h *Handler) SaveTemplateDesign(c *gin.Context) {
	var req DesignInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveTemplateDesign(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SetTemplateStatus 上架/下架平台模版。
func (h *Handler) SetTemplateStatus(c *gin.Context) {
	var req struct {
		Status string `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SetTemplateStatus(c.Request.Context(), c.Param("id"), req.Status)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SetTemplateBlocks 保存模版物料组合。
func (h *Handler) SetTemplateBlocks(c *gin.Context) {
	var req struct {
		Blocks []Block `json:"blocks"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveTemplateBlocks(c.Request.Context(), c.Param("id"), req.Blocks)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// DeleteTemplate 删除平台模版。
func (h *Handler) DeleteTemplate(c *gin.Context) {
	if err := h.svc.DeleteTemplate(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}
