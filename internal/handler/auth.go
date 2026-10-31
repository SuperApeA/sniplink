package handler

import (
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"

	"sniplink/internal/config"
	"sniplink/internal/model"
	"sniplink/internal/service"
	"sniplink/internal/utils"
)

type AuthHandler struct {
	db  *gorm.DB
	cfg *config.Config
}

func NewAuthHandler(db *gorm.DB, cfg *config.Config) *AuthHandler {
	return &AuthHandler{db: db, cfg: cfg}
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
	// 解析
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		// 包装错误
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 密码加密
	hash, err := utils.HashPassword(req.Password)
	if err != nil {
		status, msg := mapErr(service.ErrPasswordHash)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 落库
	user := model.User{
		Username:     req.Username,
		PasswordHash: hash,
	}
	// 用户名是否已存在
	var count int64
	h.db.Model(&model.User{}).Where("username = ?", req.Username).Count(&count)
	if count > 0 {
		// 包装错误，用户名是已存在
		status, msg := mapErr(service.ErrUserExists)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	if err := h.db.Create(&user).Error; err != nil {
		// 数据库内部错误
		status, msg := mapErr(service.ErrQueryDBFailed)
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

	var user model.User
	if err := h.db.Where("username = ?", req.Username).First(&user).Error; err != nil {
		// 安全考虑：不提示"用户不存在"还是"密码错误"，统一提示凭证无效
		status, msg := mapErr(service.ErrInvalidCredentials)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 校验用户名和密码
	if !utils.CheckPasswordHash(req.Password, user.PasswordHash) {
		status, msg := mapErr(service.ErrInvalidCredentials)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 获取token
	tokenString, err := utils.GenerateToken(user.ID, h.cfg.Sniplink.JwtSecret, h.cfg.Sniplink.JwtExpirationTime)
	if err != nil {
		status, msg := mapErr(service.ErrTokenGeneration)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "login successful",
		"token":   tokenString,
	})
}
