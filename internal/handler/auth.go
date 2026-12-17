package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"sniplink/internal/config"
	"sniplink/internal/service"
)

// AuthHandler 注册/登录/改密的 HTTP 层：只做参数解析与错误映射，
// 查重、验证码校验、密码哈希、凭证校验、JWT 签发全部在 service 层完成。
//
// 这里不再持有"SMTP 是否可用"的状态。发信能力由 service 依据注入的 Mailer
// 判定，未配置时返回 ErrMailNotConfigured，经 mapErr 映射成 503。
// 过去用 mailReady 布尔量在 handler 里再判一次，等于同一个事实存了两份，
// 两份迟早会不同步——现在只有 Mailer 是否为 nil 这一个真相来源。
type AuthHandler struct {
	auth *service.AuthService
	cfg  *config.Config
}

func NewAuthHandler(auth *service.AuthService, cfg *config.Config) *AuthHandler {
	return &AuthHandler{auth: auth, cfg: cfg}
}

type RegisterRequest struct {
	Username string `json:"username" binding:"required,min=3,max=20"`
	Password string `json:"password" binding:"required,min=6"`
	Email    string `json:"email"`
	Code     string `json:"code"`
}

type LoginRequest struct {
	// Identifier 允许用户名或邮箱。
	// 保留 Username 字段是为了兼容尚未升级的旧前端：老请求体只带 username 时
	// 按用户名登录，行为与升级前完全一致。
	Identifier string `json:"identifier"`
	Username   string `json:"username"`
	Password   string `json:"password" binding:"required"`
}

// SendCodeRequest 两个发码接口共用（注册 / 重置密码）。
type SendCodeRequest struct {
	Email string `json:"email" binding:"required"`
}

// ResetPasswordRequest 忘记密码：邮箱 + 验证码 + 新密码，无需登录。
type ResetPasswordRequest struct {
	Email       string `json:"email" binding:"required"`
	Code        string `json:"code" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=6"`
}

// ChangePasswordRequest 已登录改密：当前密码 + 新密码。
type ChangePasswordRequest struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=6"`
}

// ListEmailDomains 返回允许注册的邮箱域名，供注册页渲染后缀下拉框。
//
// 公开、无鉴权：这份名单本来就会通过"填错域名被拒"暴露，藏起来没有意义。
// 空数组表示不限制，前端据此回退成完整邮箱输入框。
func (h *AuthHandler) ListEmailDomains(c *gin.Context) {
	domains := h.auth.AllowedDomains()
	if domains == nil {
		// 明确返回 []，而不是 null：前端只需判断 length，不必再判空类型。
		domains = []string{}
	}
	c.JSON(http.StatusOK, gin.H{"domains": domains})
}

// Register 注册
func (h *AuthHandler) Register(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 缺少邮箱或验证码时统一按参数不全处理，不透出具体缺哪个字段，
	// 避免给自动化探测提供字段级信号。
	if req.Email == "" || req.Code == "" {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	if _, err := h.auth.Register(c.Request.Context(), service.RegisterParams{
		Username: req.Username,
		Email:    req.Email,
		Password: req.Password,
		Code:     req.Code,
	}); err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "user created successfully"})
}

// SendRegisterCode 发送注册验证码
func (h *AuthHandler) SendRegisterCode(c *gin.Context) {
	var req SendCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	if err := h.auth.SendRegisterCode(c.Request.Context(), req.Email); err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "verification code sent"})
}

// SendResetPasswordCode 发送重置密码验证码（忘记密码，无需登录）
func (h *AuthHandler) SendResetPasswordCode(c *gin.Context) {
	var req SendCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	if err := h.auth.SendResetPasswordCode(c.Request.Context(), req.Email); err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "verification code sent"})
}

// ResetPassword 用邮箱验证码重置密码（忘记密码）
func (h *AuthHandler) ResetPassword(c *gin.Context) {
	var req ResetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	if err := h.auth.ResetPassword(c.Request.Context(), req.Email, req.Code, req.NewPassword); err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 密码已改且旧令牌已作废，前端必须清掉本地 token 重新登录。
	c.JSON(http.StatusOK, gin.H{"message": "password reset, please sign in with your new password"})
}

// ChangePassword 已登录用户修改密码
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// user_id 由 JWTAuth 中间件注入，类型固定 uint64。
	// 用 comma-ok 而不是裸断言：中间件若将来改动注入方式，
	// 这里应该得到"未认证"而不是 panic。
	raw, exists := c.Get("user_id")
	if !exists {
		status, msg := mapErr(service.ErrInvalidCredentials)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	userID, ok := raw.(uint64)
	if !ok {
		status, msg := mapErr(service.ErrInvalidCredentials)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	if err := h.auth.ChangePassword(c.Request.Context(), userID, req.OldPassword, req.NewPassword); err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 本次改密作废了该用户的全部令牌，包括当前这个——前端需重新登录。
	c.JSON(http.StatusOK, gin.H{"message": "password changed, please sign in again"})
}

// Login 登录并返回 JWT
func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// identifier 优先；旧前端只传 username 时回退到它。
	identifier := req.Identifier
	if identifier == "" {
		identifier = req.Username
	}
	if identifier == "" {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	token, username, err := h.auth.Login(
		c.Request.Context(),
		identifier, req.Password,
		h.cfg.Sniplink.JwtSecret, h.cfg.Sniplink.JwtExpirationTime,
	)
	if err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "login successful",
		"token":   token,
		// username 是账号的真实用户名：用邮箱登录时前端应展示它，而不是输入的邮箱。
		"username": username,
	})
}
