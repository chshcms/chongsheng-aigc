package knowledge

import (
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

// Handler 知识库 HTTP 入口。
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Bases(c *gin.Context) {
	list, err := h.svc.ListBases(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

type baseRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (h *Handler) SaveBase(c *gin.Context) {
	var req baseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	row, err := h.svc.SaveBase(c.Request.Context(), c.Param("id"), req.Name, req.Description)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}

func (h *Handler) DeleteBase(c *gin.Context) {
	if err := h.svc.DeleteBase(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

// SetDefault 将知识库设为租户默认库，C 端 AI 对话会自动使用。
func (h *Handler) SetDefault(c *gin.Context) {
	row, err := h.svc.SetDefault(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, row)
}

func (h *Handler) Documents(c *gin.Context) {
	list, err := h.svc.ListDocuments(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

type documentRequest struct {
	Title      string `json:"title"`
	Content    string `json:"content"`
	SourceType string `json:"sourceType"`
}

func (h *Handler) CreateDocument(c *gin.Context) {
	var req documentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	doc, err := h.svc.CreateDocument(c.Request.Context(), c.Param("id"), CreateDocumentInput{
		Title: req.Title, Content: req.Content, SourceType: req.SourceType,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, doc)
}

func (h *Handler) DeleteDocument(c *gin.Context) {
	if err := h.svc.DeleteDocument(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) ReindexDocument(c *gin.Context) {
	doc, err := h.svc.ReindexDocument(c.Request.Context(), c.Param("id"))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, doc)
}

func (h *Handler) Search(c *gin.Context) {
	var req struct {
		Query string `json:"query" binding:"required"`
		TopK  int    `json:"topK"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("请输入检索内容"))
		return
	}
	res, err := h.svc.Search(c.Request.Context(), c.Param("id"), req.Query, req.TopK)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, res)
}
