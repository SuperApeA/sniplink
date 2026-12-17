package router

import (
	"net/http"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"sniplink/internal/config"
	"sniplink/internal/handler"
	"sniplink/internal/middleware"
)

// Setup 初始化并配置 Gin 引擎。
// revoker 用于令牌吊销校验，由 main 注入 cache.TokenRevoker。
func Setup(cfg *config.Config, linkHandle *handler.LinkHandler, userHandler *handler.AuthHandler, revoker middleware.Revoker) *gin.Engine {
	gin.SetMode(cfg.Sniplink.LogMod)
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	// 虽然当前前后端同源部署无需 CORS，但为了兼容本地前后端分离开发和未来 API 开放，保留跨域中间件
	r.Use(cors.Default())

	// 1. 托管前端静态资源 (必须在 NoRoute 之前)
	setStaticFile(r)

	// 2.健康检查
	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	// 3. API 路由组，路由注册，添加限速中间件
	api := r.Group("/api/v1", middleware.RateLimit(cfg.Sniplink.RateLimitRps, cfg.Sniplink.RateLimitBurst))
	{
		// 3.1 公开路由（不需要登录）
		api.POST("/register", userHandler.Register)
		api.POST("/login", userHandler.Login)

		// 允许注册的邮箱域名，供注册页渲染后缀下拉框。
		// 无敏感信息、无状态，因此不限流（它会被注册页在首屏拉一次）。
		api.GET("/auth/email/domains", userHandler.ListEmailDomains)

		// 邮箱验证码。发信是最容易被滥用的环节，因此叠加两层防护：
		// 本层按 IP 令牌桶（每 IP 每分钟 3 次，突发 3）挡住脚本批量刷；
		// 缓存层再做单邮箱 60 秒冷却 + 每日上限（见 cache.EmailCodeStore）。
		//
		// 注册与重置密码分成两个端点，而不是加一个 type 参数：
		// 两条链路的查重方向相反（注册要求邮箱不存在、重置要求存在），
		// 混在一个 handler 里会让"该不该发信"的判断变得难以复查。
		api.POST("/auth/email/code",
			middleware.PerIPRateLimit(3.0/60.0, 3, 4096),
			userHandler.SendRegisterCode)

		// 忘记密码：发码 + 凭码重置，全流程不需要登录。
		api.POST("/auth/password/code",
			middleware.PerIPRateLimit(3.0/60.0, 3, 4096),
			userHandler.SendResetPasswordCode)
		api.POST("/auth/password/reset",
			middleware.PerIPRateLimit(3.0/60.0, 3, 4096),
			userHandler.ResetPassword)

		// 3.2 游客创建短链:无需登录。防滥用两层——
		//     本层的按 IP 令牌桶防"短时突发"(每 IP 每分钟 3 次,突发 3);
		//     service 层的每日配额防"总量摊平"(每 IP 每日 N 条,见 guest_daily_limit 配置)。
		//     组级全局限流仍然生效。
		api.POST("/links/guest",
			middleware.PerIPRateLimit(3.0/60.0, 3, 4096),
			linkHandle.CreateGuestLink)
	}

	// 3.3 受保护路由（必须携带有效 Token），添加鉴权中间件
	protected := r.Group("/api/v1")
	protected.Use(middleware.JWTAuth(cfg.Sniplink.JwtSecret, revoker))
	{
		// 已登录修改密码：需要当前密码，成功后本次及此前签发的令牌全部作废。
		protected.PUT("/auth/password", userHandler.ChangePassword)

		// TODO: 后续把url改成link，前后端都要改
		protected.POST("/links", linkHandle.CreateLink)
		protected.GET("/links/:code", linkHandle.GetLink)
		protected.PATCH("/links/:code/enabled", linkHandle.SetLinkEnabled)
		protected.DELETE("/links/:code", linkHandle.DeleteLink)
		protected.GET("/links/my_links", linkHandle.GetUserLinks)
		protected.GET("/links/overview", linkHandle.GetOverview)
	}

	// 4.兜底路由：短链跳转，所有未匹配的 GET 请求按短码处理
	r.NoRoute(linkHandle.HandleShort)

	return r
}

// 设置静态资源
func setStaticFile(r *gin.Engine) {
	// 1.浏览器标签页展示的小图标
	r.StaticFile("/favicon.ico", "./web/favicon.ico")

	// 2. 公开页（登录/注册/找回密码）、控制台页与短链管理页
	r.StaticFile("/", "./web/index.html")
	r.StaticFile("/index.html", "./web/index.html")
	r.StaticFile("/reset-password.html", "./web/reset-password.html")
	r.StaticFile("/dashboard.html", "./web/dashboard.html")
	r.StaticFile("/links.html", "./web/links.html")
	r.StaticFile("/guest.html", "./web/guest.html")

	// 3. 把 /static 映射到 web/static 目录（挂载整个静态资源文件夹）
	r.Static("/static", "./web/static")
}
