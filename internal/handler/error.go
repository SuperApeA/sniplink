package handler

import (
	"errors"
	"net/http"

	"sniplink/internal/service"
)

// TODO: 错误返回不直观，后续有前端页面后，这里要返回错误码
func mapErr(err error) (int, string) {
	switch {
	// Link 相关错误映射
	case errors.Is(err, service.ErrInvalidURL):
		return http.StatusBadRequest, "invalid url, must be http/https"
	case errors.Is(err, service.ErrForbiddenTarget):
		return http.StatusBadRequest, "forbidden target address"
	case errors.Is(err, service.ErrInvalidCode):
		return http.StatusBadRequest, "invalid custom_code, must match [0-9A-Za-z_-]{1,16}"
	case errors.Is(err, service.ErrReservedCode):
		return http.StatusBadRequest, "code is reserved"
	case errors.Is(err, service.ErrCodeTaken):
		return http.StatusConflict, "custom code already taken"
	case errors.Is(err, service.ErrNotFound):
		return http.StatusNotFound, "link not found"
	case errors.Is(err, service.ErrUnauthorized):
		return http.StatusUnauthorized, "unauthorized"
	case errors.Is(err, service.ErrPermissionDenied):
		return http.StatusForbidden, "permission denied"
	case errors.Is(err, service.ErrGuestQuotaExceeded):
		return http.StatusTooManyRequests, "guest quota exceeded"

	// 数据库相关错误
	case errors.Is(err, service.ErrQueryDBFailed):
		return http.StatusInternalServerError, "db error"

	// Auth 相关错误映射
	case errors.Is(err, service.ErrInvalidParams):
		return http.StatusBadRequest, "invalid parameters"
	case errors.Is(err, service.ErrUserExists):
		return http.StatusConflict, "username already exists"
	case errors.Is(err, service.ErrInvalidCredentials):
		return http.StatusUnauthorized, "invalid username or password"
	case errors.Is(err, service.ErrTokenGeneration):
		return http.StatusInternalServerError, "failed to generate token"
	case errors.Is(err, service.ErrPasswordHash):
		return http.StatusInternalServerError, "failed to hash password"

	default:
		return http.StatusInternalServerError, "internal error"
	}
}
