package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"sniplink/internal/config"
	"sniplink/internal/service"
)

// AuthHandler 注册/登录的 HTTP 层：只做参数解析与错误映射，
// 查重、密码哈希、凭证校验、JWT 签发全部在 service 层完成。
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
}

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// Register 注册
func (h *AuthHandler) Register(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	if _, err := h.auth.Register(c.Request.Context(), req.Username, req.Password); err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "user created successfully"})
}

// Login 登录并返回 JWT
func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	token, err := h.auth.Login(
		c.Request.Context(),
		req.Username, req.Password,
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
	})
}
