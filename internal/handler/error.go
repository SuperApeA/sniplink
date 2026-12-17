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

	// 邮箱注册相关错误映射
	case errors.Is(err, service.ErrInvalidEmail):
		return http.StatusBadRequest, "invalid email"
	case errors.Is(err, service.ErrEmailDomainNotAllowed):
		// 400 而不是 403：这是"你填的邮箱不在受理范围"，
		// 属于输入不合规，不是权限不足。
		return http.StatusBadRequest, "email domain not allowed"
	case errors.Is(err, service.ErrEmailTaken):
		return http.StatusConflict, "email already exists"
	case errors.Is(err, service.ErrEmailCodeInvalid):
		return http.StatusBadRequest, "invalid or expired email code"
	case errors.Is(err, service.ErrEmailTooFrequent):
		// 429 让前端能直接对应到"稍后再试"的倒计时提示。
		return http.StatusTooManyRequests, "please wait before requesting another code"
	case errors.Is(err, service.ErrEmailDailyLimit):
		return http.StatusTooManyRequests, "email code daily limit reached"
	case errors.Is(err, service.ErrMailNotConfigured):
		return http.StatusServiceUnavailable, "email service not configured"

	// 密码重置相关错误映射。
	// 注意 ErrOldPasswordWrong 用 400 而不是 401：401 会被前端当成会话过期，
	// 用户只是当前密码填错，不该被清凭证踢回登录页。
	case errors.Is(err, service.ErrEmailNotRegistered):
		return http.StatusBadRequest, "email not registered"
	case errors.Is(err, service.ErrOldPasswordWrong):
		return http.StatusBadRequest, "current password is incorrect"
	case errors.Is(err, service.ErrSamePassword):
		return http.StatusBadRequest, "new password must differ from current password"
	case errors.Is(err, service.ErrWeakPassword):
		return http.StatusBadRequest, "password must be 6-72 characters"

	default:
		return http.StatusInternalServerError, "internal error"
	}
}
