package core

import (
	"errors"
	"fmt"
	"net/http"
)

// 业务错误码，与 docs/02-backend.md 10.3 保持一致。
const (
	CodeOK             = 0
	CodeBadRequest     = 10001
	CodeNotFound       = 10002
	CodeConflict       = 10003
	CodeUnauthorized   = 10401
	CodeForbidden      = 10403
	CodeTooManyRequest = 10429
	CodeTenantNotFound = 20001
	CodeTenantMismatch = 20002
	CodeTenantQuota    = 20003
	// AI 段错误码，见 docs/02-backend.md 10.3。
	CodeAIUnavailable   = 30001 // 能力不可用
	CodeAIQuota         = 30002 // 额度不足
	CodeAIBlocked       = 30003 // 内容安全拦截
	CodeAIProviderMiss  = 30004 // 厂商密钥未配置
	CodeAITaskNotFound  = 30005 // 任务不存在
	CodeAITaskStatus    = 30006 // 任务状态不允许
	CodeAIModeImmutable = 30007 // AI 接入模式限制
	CodeInternal        = 90000
	CodeDependency      = 90001
)

// AppError 业务错误，携带业务码、提示语与 HTTP 状态码。
type AppError struct {
	Code       int
	Message    string
	HTTPStatus int
	cause      error
}

func (e *AppError) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("%d %s: %s", e.Code, e.Message, e.cause.Error())
	}
	return fmt.Sprintf("%d %s", e.Code, e.Message)
}

func (e *AppError) Unwrap() error { return e.cause }

func (e *AppError) WithCause(err error) *AppError {
	e.cause = err
	return e
}

func NewError(code int, message string, httpStatus int) *AppError {
	return &AppError{Code: code, Message: message, HTTPStatus: httpStatus}
}

func BadRequest(message string) *AppError {
	return NewError(CodeBadRequest, message, http.StatusBadRequest)
}

func NotFound(message string) *AppError {
	return NewError(CodeNotFound, message, http.StatusNotFound)
}

func Conflict(message string) *AppError {
	return NewError(CodeConflict, message, http.StatusConflict)
}

func Unauthorized(message string) *AppError {
	return NewError(CodeUnauthorized, message, http.StatusUnauthorized)
}

func Forbidden(message string) *AppError {
	return NewError(CodeForbidden, message, http.StatusForbidden)
}

func TooManyRequests(message string) *AppError {
	return NewError(CodeTooManyRequest, message, http.StatusTooManyRequests)
}

func Internal(err error) *AppError {
	return NewError(CodeInternal, "服务内部错误", http.StatusInternalServerError).WithCause(err)
}

func TenantRequired() *AppError {
	return NewError(CodeTenantNotFound, "缺少租户上下文", http.StatusForbidden)
}

func TenantMismatch() *AppError {
	return NewError(CodeTenantMismatch, "租户不匹配", http.StatusForbidden)
}

func AIUnavailable(message string) *AppError {
	return NewError(CodeAIUnavailable, message, http.StatusServiceUnavailable)
}

func AIQuota(message string) *AppError {
	return NewError(CodeAIQuota, message, http.StatusForbidden)
}

func AIBlocked(message string) *AppError {
	return NewError(CodeAIBlocked, message, http.StatusBadRequest)
}

func AIProviderMissing(message string) *AppError {
	return NewError(CodeAIProviderMiss, message, http.StatusBadRequest)
}

func AITaskNotFound(message string) *AppError {
	return NewError(CodeAITaskNotFound, message, http.StatusNotFound)
}

func AITaskStatus(message string) *AppError {
	return NewError(CodeAITaskStatus, message, http.StatusConflict)
}

func AIModeLimited(message string) *AppError {
	return NewError(CodeAIModeImmutable, message, http.StatusForbidden)
}

// AsAppError 将任意 error 转换为 AppError。
func AsAppError(err error) *AppError {
	if err == nil {
		return nil
	}
	var appErr *AppError
	if errors.As(err, &appErr) {
		return appErr
	}
	return Internal(err)
}
