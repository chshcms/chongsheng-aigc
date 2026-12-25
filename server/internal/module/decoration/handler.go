package decoration

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Handler 页面装修 HTTP 入口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) List(c *gin.Context) {
	list, err := h.svc.List(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) Get(c *gin.Context) {
	view, err := h.svc.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

type pageRequest struct {
	Key      string         `json:"key"`
	Terminal string         `json:"terminal"`
	Title    string         `json:"title"`
	Blocks   []Block        `json:"blocks"`
	Style    map[string]any `json:"style"`
}

func (h *Handler) Create(c *gin.Context) {
	var req pageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.Create(c.Request.Context(), PageInput{Key: req.Key, Terminal: req.Terminal, Title: req.Title, Blocks: req.Blocks, Style: req.Style})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Save(c *gin.Context) {
	var req pageRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.Save(c.Request.Context(), c.Param("id"), PageInput{Title: req.Title, Blocks: req.Blocks, Style: req.Style})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

type globalRequest struct {
	Terminal string  `json:"terminal"`
	Enabled  bool    `json:"enabled"`
	Blocks   []Block `json:"blocks"`
}

// GetGlobal 读取全局组件配置（WAP 底部标签栏）。
func (h *Handler) GetGlobal(c *gin.Context) {
	view, err := h.svc.GetGlobal(c.Request.Context(), c.Query("terminal"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// SaveGlobal 保存全局组件配置（WAP 底部标签栏）。
func (h *Handler) SaveGlobal(c *gin.Context) {
	var req globalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	view, err := h.svc.SaveGlobal(c.Request.Context(), GlobalInput{Terminal: req.Terminal, Enabled: req.Enabled, Blocks: req.Blocks})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// QRCode 生成访问链接的二维码图片。
func (h *Handler) QRCode(c *gin.Context) {
	var req struct {
		URL string `json:"url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	image, err := h.svc.QRCodeImage(c.Request.Context(), req.URL)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"image": image})
}

// SetHome 将自定义页面设为该端首页。
func (h *Handler) SetHome(c *gin.Context) {
	view, err := h.svc.SetHome(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Publish(c *gin.Context) {
	var req struct {
		GrayPercent int `json:"grayPercent"`
	}
	_ = c.ShouldBindJSON(&req)
	percent := req.GrayPercent
	if percent <= 0 {
		percent = 100
	}
	view, err := h.svc.PublishWithRollout(c.Request.Context(), c.Param("id"), percent)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// Duplicate 页面另存为（模板市场另存 / 多页面复制）。
func (h *Handler) Duplicate(c *gin.Context) {
	var req struct {
		Key   string `json:"key"`
		Title string `json:"title"`
	}
	_ = c.ShouldBindJSON(&req)
	view, err := h.svc.Duplicate(c.Request.Context(), c.Param("id"), req.Key, req.Title)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Preview(c *gin.Context) {
	view, err := h.svc.PreviewDraft(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) Versions(c *gin.Context) {
	list, err := h.svc.Versions(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) Rollback(c *gin.Context) {
	var req struct {
		Version int `json:"version" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请选择回滚版本"))
		return
	}
	view, err := h.svc.Rollback(c.Request.Context(), c.Param("id"), req.Version)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// PublicPage 前台：按标识与端读取已发布页面（支持灰度访客标识）。
func (h *Handler) PublicPage(c *gin.Context) {
	visitor := c.Query("visitor")
	if visitor == "" {
		visitor = c.GetHeader("X-CS-Visitor")
	}
	view, err := h.svc.PublicPageForTerminal(c.Request.Context(), c.Param("key"), visitor, c.Query("terminal"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// PublicTabbar 前台：读取已启用的全局底部标签栏配置。
func (h *Handler) PublicTabbar(c *gin.Context) {
	view, err := h.svc.PublicTabbar(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

// PublicMenu 前台：已发布页面列表（支持 terminal=pc/wap）。
func (h *Handler) PublicMenu(c *gin.Context) {
	list, err := h.svc.PublicMenuForTerminal(c.Request.Context(), c.Query("terminal"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}
