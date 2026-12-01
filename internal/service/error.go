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

	// 邮箱注册相关错误。
	// 注意没有"发信失败"这一项：投递是异步的，失败只落日志不让客户端感知，
	// 用户侧表现与"没收到邮件"一致，重发即可。
	ErrInvalidEmail      = errors.New("invalid email")
	ErrEmailTaken        = errors.New("email already exists")
	ErrEmailCodeInvalid  = errors.New("invalid email code")
	ErrEmailTooFrequent  = errors.New("please wait before requesting another code")
	ErrEmailDailyLimit   = errors.New("email code daily limit reached")
	ErrMailNotConfigured = errors.New("email service not configured")
)
