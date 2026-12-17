package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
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
	// ExpireIn 单位秒：
	//   -1 => 永久（不失效）
	//    0 => 使用配置中的默认有效期 (sniplink.link_default_ttl)；配置为 0 时即永久
	//   >0 => 指定秒数，上限 365 天
	ExpireIn int64 `json:"expire_in"`
}

type CreateLinkResponse struct {
	Code      string     `json:"code"`
	ShortURL  string     `json:"short_url"`
	URL       string     `json:"url"`
	Enabled   bool       `json:"enabled"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// SetEnabledRequest 启用/禁用请求。用指针以便区分"未传"与显式 false。
type SetEnabledRequest struct {
	Enabled *bool `json:"enabled" binding:"required"`
}

func (h *LinkHandler) CreateLink(c *gin.Context) {
	var req CreateLinkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	// expire_in 语义：-1 永久 / 0 用配置默认 / >0 指定秒数(上限 365 天)
	var ttl time.Duration
	switch {
	case req.ExpireIn == -1:
		ttl = 0 // 显式永久
	case req.ExpireIn > 0:
		if req.ExpireIn > int64((365*24*time.Hour)/time.Second) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "expire_in too large"})
			return
		}
		ttl = time.Duration(req.ExpireIn) * time.Second
	default: // req.ExpireIn == 0：使用配置默认有效期
		ttl = h.cfg.Sniplink.LinkDefaultTTL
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
		Enabled:   link.Enabled,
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
		"enabled":     link.Enabled,
	})
}

// CreateGuestLink 游客创建短链:无需登录,固定 24 小时有效期,随机短码。
// 安全边界:有效期、归属、短码形态完全由服务端决定,客户端参数只取目标 URL;
// 防滥用由路由层的按 IP 令牌桶与 service 层的每日配额(IP 取自 c.ClientIP())共同承担。
func (h *LinkHandler) CreateGuestLink(c *gin.Context) {
	var req CreateLinkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	// 游客语义在 service 层强制:忽略 custom_code 与 expire_in,归属 user_id=0;
	// 每日配额按客户端 IP 计数(Gin 已按可信代理解析出真实来源)
	link, err := h.svc.ShortenGuest(c.Request.Context(), req.URL, c.ClientIP())
	if err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 动态协议与 Host 拼装,与 CreateLink 保持一致
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	shortURL := fmt.Sprintf("%s://%s/%s", scheme, c.Request.Host, link.Code)

	c.JSON(http.StatusCreated, CreateLinkResponse{
		Code:      link.Code,
		ShortURL:  shortURL,
		URL:       link.URL,
		Enabled:   link.Enabled,
		ExpiresAt: link.ExpiresAt,
	})
}

// SetLinkEnabled 启用或禁用短链。禁用后跳转立即失效,可随时恢复。
func (h *LinkHandler) SetLinkEnabled(c *gin.Context) {
	// 安全提取 user_id
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID := userIDVal.(uint64)

	var req SetEnabledRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		status, msg := mapErr(service.ErrInvalidParams)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 归属校验:与 GetLink/DeleteLink 同模式,先查出短链再确认归属
	link, err := h.svc.Get(c.Request.Context(), c.Param("code"))
	if err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	if link.UserID != userID {
		c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
		return
	}

	if err := h.svc.SetEnabled(c.Request.Context(), c.Param("code"), *req.Enabled); err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}

	// 更新成功后,数据库状态即为请求值,直接在已查出的对象上覆写返回,
	// 省一次回查。响应结构与 GetLink 保持一致。
	link.Enabled = *req.Enabled
	c.JSON(http.StatusOK, gin.H{
		"code":        link.Code,
		"url":         link.URL,
		"click_count": link.ClickCount,
		"created_at":  link.CreatedAt,
		"expires_at":  link.ExpiresAt,
		"enabled":     link.Enabled,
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
	// 204 无响应体，c.Status 只登记状态码、不触发 WriteHeaderNow，
	// 用 AbortWithStatus 立即落盘（gin 在 handler 链结束后才统一 flush，
	// 单测直接调用 handler 方法时不会经过那一层）。
	c.AbortWithStatus(http.StatusNoContent)
}

func (h *LinkHandler) GetUserLinks(c *gin.Context) {
	// 安全提取 user_id
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID := userIDVal.(uint64)

	// 分页/筛选/搜索/排序参数：非法值由 service 层统一钳制回落默认，接口保持宽容
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", strconv.Itoa(service.DefaultListPageSize)))

	result, err := h.svc.GetUserLinksPage(c.Request.Context(), userID, service.ListParams{
		Status:   c.Query("status"),
		Search:   c.Query("search"),
		Sort:     c.Query("sort"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	c.JSON(http.StatusOK, result)
}

// GetOverview 用户的链接聚合概览：标签计数、总点击与"最受欢迎"榜。
func (h *LinkHandler) GetOverview(c *gin.Context) {
	userIDVal, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	overview, err := h.svc.GetUserOverview(c.Request.Context(), userIDVal.(uint64))
	if err != nil {
		status, msg := mapErr(err)
		c.JSON(status, gin.H{"error": msg})
		return
	}
	c.JSON(http.StatusOK, overview)
}

// HandleShort 作为 NoRoute 兜底处理短链跳转。
// 好处:API 路由全部静态注册,不会与 "/:code" 通配符产生 Gin 路由冲突。
func (h *LinkHandler) HandleShort(c *gin.Context) {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		c.String(http.StatusNotFound, "not found")
		return
	}

	path := strings.Trim(c.Request.URL.Path, "/")
	// 含 "/" 视为多级路径、含 "." 视为静态资源(如 xxx.html/xxx.css)，均不作为短码处理
	if path == "" || strings.Contains(path, "/") || strings.Contains(path, ".") || len(path) > 16 {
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
