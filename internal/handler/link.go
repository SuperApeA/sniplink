package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"sniplink/internal/config"
	"sniplink/internal/service"
)

type LinkHandler struct {
	svc *service.LinkService
	cfg *config.Config
}

func NewLinkHandler(svc *service.LinkService, cfg *config.Config) *LinkHandler {
	return &LinkHandler{svc: svc, cfg: cfg}
}

type CreateLinkRequest struct {
	URL        string `json:"url" binding:"required"`
	CustomCode string `json:"custom_code"`
	ExpireIn   int64  `json:"expire_in"` // 秒,0 表示永久
}

type CreateLinkResponse struct {
	Code      string     `json:"code"`
	ShortURL  string     `json:"short_url"`
	URL       string     `json:"url"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func (h *LinkHandler) CreateLink(c *gin.Context) {
	var req CreateLinkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	var ttl time.Duration
	if req.ExpireIn > 0 {
		if req.ExpireIn > int64((365*24*time.Hour)/time.Second) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "expire_in too large"})
			return
		}
		ttl = time.Duration(req.ExpireIn) * time.Second
	}

	// 安全提取 user_id
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID := userIDVal.(uint64)

	link, err := h.svc.Shorten(c.Request.Context(), req.URL, req.CustomCode, ttl, userID)
	if err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 动态判断协议 (兼容 Cloudflare / Nginx 等反向代理)
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	// TODO: 这里后续如果配置了多个域名的话，这里其实可以设置成其他域名，多个服务器都用来解析跳转服务
	// 动态获取当前请求的 Host (比如 localhost:8080 或 xxx.trycloudflare.com)
	host := c.Request.Host
	// 拼装完整的短链
	shortURL := fmt.Sprintf("%s://%s/%s", scheme, host, link.Code)

	c.JSON(http.StatusCreated, CreateLinkResponse{
		Code:      link.Code,
		ShortURL:  shortURL,
		URL:       link.URL,
		ExpiresAt: link.ExpiresAt,
	})
}

func (h *LinkHandler) GetLink(c *gin.Context) {
	// 安全提取 user_id
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID := userIDVal.(uint64)

	// 越权：先查出这条短链，确认归属
	link, err := h.svc.Get(c.Request.Context(), c.Param("code"))
	if err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 检查越权
	if link.UserID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":        link.Code,
		"url":         link.URL,
		"click_count": link.ClickCount,
		"created_at":  link.CreatedAt,
		"expires_at":  link.ExpiresAt,
	})
}

func (h *LinkHandler) DeleteLink(c *gin.Context) {
	// 安全提取 user_id
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID := userIDVal.(uint64)

	// 越权：先查出这条短链，确认归属
	link, err := h.svc.Get(c.Request.Context(), c.Param("code"))
	if err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	// 检查越权
	if link.UserID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
		return
	}

	// 确认是自己的后，再执行删除
	if err := h.svc.Delete(c.Request.Context(), c.Param("code")); err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *LinkHandler) GetUserLinks(c *gin.Context) {
	// 安全提取 user_id
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID := userIDVal.(uint64)

	links, err := h.svc.GetUserLinks(c.Request.Context(), userID)
	if err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"links": links,
	})
}

// HandleShort 作为 NoRoute 兜底处理短链跳转。
// 好处:API 路由全部静态注册,不会与 "/:code" 通配符产生 Gin 路由冲突。
func (h *LinkHandler) HandleShort(c *gin.Context) {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		c.String(http.StatusNotFound, "not found")
		return
	}

	path := strings.Trim(c.Request.URL.Path, "/")
	if path == "" || strings.Contains(path, "/") || len(path) > 16 {
		c.String(http.StatusNotFound, "not found")
		return
	}

	target, err := h.svc.Resolve(c.Request.Context(), path)
	if err != nil {
		if errors.Is(err, service.ErrNotFound) {
			c.String(http.StatusNotFound, "link not found or expired")
			return
		}
		c.String(http.StatusInternalServerError, "internal error")
		return
	}

	c.Redirect(http.StatusFound, target) // 302
}
