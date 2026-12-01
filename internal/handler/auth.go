package handler

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"

	"sniplink/internal/config"
	"sniplink/internal/mail"
	"sniplink/internal/service"
)

// AuthHandler 注册/登录的 HTTP 层：只做参数解析与错误映射，
// 查重、验证码校验、密码哈希、凭证校验、JWT 签发全部在 service 层完成。
type AuthHandler struct {
	auth *service.AuthService
	cfg  *config.Config
	// mailReady 表示 SMTP 是否具备完整配置（含密码）。未配置时发码接口
	// 直接返回 503，而不是让用户填了邮箱去等一封永远不会到的信。
	mailReady bool
	// mailChecked 标记 mailReady 是否已被显式赋值。
	// 零值 false 与"显式传入 false（SMTP 未配置）"含义不同：后者必须拒发，
	// 前者（测试里直接构造 handler）不应影响既有单测。
	mailChecked bool
}

func NewAuthHandler(auth *service.AuthService, cfg *config.Config, mailReady bool) *AuthHandler {
	return &AuthHandler{auth: auth, cfg: cfg, mailReady: mailReady, mailChecked: true}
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

type SendEmailCodeRequest struct {
	Email string `json:"email" binding:"required"`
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

// SendEmailCode 发送邮箱验证码
func (h *AuthHandler) SendEmailCode(c *gin.Context) {
	var req SendEmailCodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// mailChecked 为 true 且 mailReady 为 false 才算"确实没配"。
	if h.mailChecked && !h.mailReady {
		// SMTP 未配置属于部署问题，不是用户输入问题，用 503 与 400 区分开。
		log.Printf("[auth] email code requested but smtp is not configured")
		status, msg := mapErr(service.ErrMailNotConfigured)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	if err := h.auth.SendEmailCode(c.Request.Context(), req.Email); err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "verification code sent"})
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

// MailerFromConfig 按配置构造发信器，第二个返回值表示是否可用。
//
// 未配置时返回 (nil, false) 而不是报错退出：短链主功能与邮箱发信应可独立部署，
// 没有 SMTP 的环境仍然要能跑起来（只是注册走不通），这与项目"配置即开关"的约定一致。
func MailerFromConfig(cfg *config.Config) (mail.Mailer, bool) {
	if cfg == nil || cfg.SMTP.Host == "" || cfg.SMTP.Username == "" || cfg.SMTP.Password == "" {
		return nil, false
	}
	sender, err := mail.New(
		cfg.SMTP.Host, cfg.SMTP.Port,
		cfg.SMTP.Username, cfg.SMTP.Password,
		cfg.SMTP.FromName, cfg.SMTP.Timeout,
	)
	if err != nil {
		log.Printf("[mail] init smtp sender failed: %v", err)
		return nil, false
	}
	return sender, true
}
