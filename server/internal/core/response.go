package core

import (
	"strconv"

	"github.com/gin-gonic/gin"
)

// Response 统一响应结构。
type Response struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	Data      any    `json:"data,omitempty"`
	TraceID   string `json:"traceId"`
	Timestamp int64  `json:"timestamp"`
}

// OK 返回成功响应。
func OK(c *gin.Context, data any) {
	c.JSON(200, Response{
		Code:      CodeOK,
		Message:   "ok",
		Data:      data,
		TraceID:   TraceIDFrom(c.Request.Context()),
		Timestamp: nowMillis(),
	})
}

// Fail 返回业务错误响应。
func Fail(c *gin.Context, err error) {
	appErr := AsAppError(err)
	status := appErr.HTTPStatus
	if status == 0 {
		status = 200
	}
	c.AbortWithStatusJSON(status, Response{
		Code:      appErr.Code,
		Message:   appErr.Message,
		TraceID:   TraceIDFrom(c.Request.Context()),
		Timestamp: nowMillis(),
	})
}

func nowMillis() int64 {
	return timeNow().UnixMilli()
}

// PageQuery 通用分页参数。
type PageQuery struct {
	Page     int `json:"page" form:"page"`
	PageSize int `json:"pageSize" form:"pageSize"`
}

// Normalize 归一化分页参数：page 默认 1，pageSize 默认 20、最大 100。
func (p *PageQuery) Normalize() {
	if p.Page <= 0 {
		p.Page = 1
	}
	if p.PageSize <= 0 {
		p.PageSize = 20
	}
	if p.PageSize > 100 {
		p.PageSize = 100
	}
}

func (p PageQuery) Offset() int { return (p.Page - 1) * p.PageSize }

func (p PageQuery) String() string {
	return "page=" + strconv.Itoa(p.Page) + "&pageSize=" + strconv.Itoa(p.PageSize)
}

// PageResult 通用分页响应。
type PageResult[T any] struct {
	List     []T   `json:"list"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
}

func NewPageResult[T any](list []T, total int64, q PageQuery) PageResult[T] {
	if list == nil {
		list = make([]T, 0)
	}
	return PageResult[T]{List: list, Total: total, Page: q.Page, PageSize: q.PageSize}
}
