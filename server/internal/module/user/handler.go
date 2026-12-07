package user

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Handler 用户端收藏、反馈与埋点入口。
type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func ownerID(c *gin.Context) string {
	auth := core.AuthFrom(c.Request.Context())
	if auth == nil {
		return ""
	}
	if auth.SubjectID != "" {
		return auth.SubjectID
	}
	return auth.AccountID
}

func (h *Handler) Favorites(c *gin.Context) {
	list, err := h.svc.ListFavorites(c.Request.Context(), ownerID(c), c.Query("targetType"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) AddFavorite(c *gin.Context) {
	var req struct {
		TargetType string         `json:"targetType" binding:"required"`
		TargetID   string         `json:"targetId" binding:"required"`
		Title      string         `json:"title"`
		Meta       map[string]any `json:"meta"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误："+err.Error()))
		return
	}
	view, err := h.svc.AddFavorite(c.Request.Context(), ownerID(c), req.TargetType, req.TargetID, req.Title, req.Meta)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, view)
}

func (h *Handler) RemoveFavorite(c *gin.Context) {
	if err := h.svc.RemoveFavorite(c.Request.Context(), ownerID(c), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) CreateFeedback(c *gin.Context) {
	var req struct {
		Content string `json:"content" binding:"required"`
		Contact string `json:"contact"`
		Page    string `json:"page"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请填写反馈内容"))
		return
	}
	row, err := h.svc.CreateFeedback(c.Request.Context(), ownerID(c), req.Content, req.Contact, req.Page)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}

func (h *Handler) Feedback(c *gin.Context) {
	list, err := h.svc.ListFeedback(c.Request.Context(), ownerID(c))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) TrackEvent(c *gin.Context) {
	var req struct {
		Name string         `json:"name" binding:"required"`
		Page string         `json:"page"`
		Meta map[string]any `json:"meta"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("事件名不能为空"))
		return
	}
	if err := h.svc.TrackEvent(c.Request.Context(), ownerID(c), req.Name, req.Page, req.Meta); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) AdminFeedbacks(c *gin.Context) {
	list, err := h.svc.ListAllFeedback(c.Request.Context(), c.Query("status"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) ReplyFeedback(c *gin.Context) {
	var req struct {
		Reply string `json:"reply" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请填写回复内容"))
		return
	}
	row, err := h.svc.ReplyFeedback(c.Request.Context(), c.Param("id"), req.Reply)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}
