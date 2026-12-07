package notice

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Handler 站点通知 HTTP 入口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func pageQuery(c *gin.Context) core.PageQuery {
	q := core.PageQuery{}
	_ = c.ShouldBindQuery(&q)
	q.Normalize()
	return q
}

// ---------- 管理端 ----------

func (h *Handler) List(c *gin.Context) {
	q := pageQuery(c)
	list, total, err := h.svc.List(c.Request.Context(), q, c.Query("status"), c.Query("keyword"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}

type noticeRequest struct {
	Title   string `json:"title" binding:"required"`
	Content string `json:"content"`
	Kind    string `json:"kind"`
	Level   string `json:"level"`
	Status  string `json:"status"`
	Pinned  bool   `json:"pinned"`
	Popup   bool   `json:"popup"`
	Sort    int    `json:"sort"`
}

func (h *Handler) Save(c *gin.Context) {
	var req noticeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	row, err := h.svc.Save(c.Request.Context(), c.Param("id"), Input{
		Title: req.Title, Content: req.Content, Kind: req.Kind, Level: req.Level,
		Status: req.Status, Pinned: req.Pinned, Popup: req.Popup, Sort: req.Sort,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}

func (h *Handler) Delete(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) Publish(c *gin.Context) {
	row, err := h.svc.Publish(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}

// ---------- C 端 ----------

func clientSubject(c *gin.Context) (string, string) {
	auth := core.AuthFrom(c.Request.Context())
	if auth == nil {
		return "", ""
	}
	return string(auth.SubjectType), auth.SubjectID
}

func (h *Handler) ClientList(c *gin.Context) {
	userType, userID := clientSubject(c)
	res, err := h.svc.ClientList(c.Request.Context(), pageQuery(c), userType, userID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, res)
}

func (h *Handler) ClientUnread(c *gin.Context) {
	userType, userID := clientSubject(c)
	count, err := h.svc.UnreadCount(c.Request.Context(), userType, userID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"unreadCount": count})
}

// ClientPopup 首页弹窗公告，匿名访客返回弹窗内容（已读状态为 false）。
func (h *Handler) ClientPopup(c *gin.Context) {
	userType, userID := clientSubject(c)
	row, err := h.svc.ClientPopup(c.Request.Context(), userType, userID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}

func (h *Handler) ClientRead(c *gin.Context) {
	userType, userID := clientSubject(c)
	if err := h.svc.MarkRead(c.Request.Context(), c.Param("id"), userType, userID); err != nil {
		core.Fail(c, err)
		return
	}
	count, err := h.svc.UnreadCount(c.Request.Context(), userType, userID)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"unreadCount": count})
}

func (h *Handler) ClientReadAll(c *gin.Context) {
	userType, userID := clientSubject(c)
	if _, err := h.svc.MarkAllRead(c.Request.Context(), userType, userID); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, gin.H{"unreadCount": 0})
}
