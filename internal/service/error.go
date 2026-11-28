package service

import "errors"

var (
	// Link 相关错误
	ErrNotFound         = errors.New("short link not found")
	ErrInvalidURL       = errors.New("invalid url")
	ErrForbiddenTarget  = errors.New("forbidden target address")
	ErrInvalidCode      = errors.New("invalid custom code")
	ErrReservedCode     = errors.New("reserved code")
	ErrCodeTaken        = errors.New("custom code already taken")
	ErrGenFailed        = errors.New("failed to generate unique code")
	ErrUnauthorized     = errors.New("unauthorized")
	ErrPermissionDenied = errors.New("permission denied")

	// 游客相关错误
	ErrGuestQuotaExceeded = errors.New("guest quota exceeded")

	// 数据库相关错误
	ErrQueryDBFailed = errors.New("internal error")

	// Auth 相关错误
	ErrInvalidParams      = errors.New("invalid parameters")
	ErrUserExists         = errors.New("username already exists")
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrTokenGeneration    = errors.New("failed to generate token")
	ErrPasswordHash       = errors.New("failed to hash password")
)
