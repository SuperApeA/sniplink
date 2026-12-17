package config

import (
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/viper"
)

const (
	// 从项目根目录开始
	configFile = "./configs/config.yaml"
)

// Config 采用嵌套结构体，完全对齐 YAML 的层级
type Config struct {
	Sniplink SniplinkConfig `mapstructure:"sniplink"`
	MySQL    MySQLConfig    `mapstructure:"mysql"`
	Redis    RedisConfig    `mapstructure:"redis"`
	SMTP     SMTPConfig     `mapstructure:"smtp"`
}

// SMTPConfig 发信邮箱配置（邮箱验证码）。
// Password 是邮箱服务商后台生成的"客户端凭据/授权码"，不是邮箱登录密码；
// 生产环境通过 SMTP_PASSWORD 环境变量注入，配置文件里保持为空。
// 注意：viper 的 AutomaticEnv 只对 yaml 中已存在的键生效，
// 因此 config.yaml 与 config.example.yaml 必须保留 smtp 段，否则环境变量覆盖不生效。
type SMTPConfig struct {
	Host     string        `mapstructure:"host"`
	Port     int           `mapstructure:"port"`
	Username string        `mapstructure:"username"`
	Password string        `mapstructure:"password"`
	FromName string        `mapstructure:"from_name"`
	Timeout  time.Duration `mapstructure:"timeout"`

	// 以下是验证码策略参数。放在 smtp 段而不是 sniplink 段，是因为它们
	// 只在具备发信能力时才有意义；改它们的目的通常也是"这个邮局发信太快/太慢"。
	// 任一字段缺失或 <=0 时，cache.NewEmailCodeStore 会回退到内置默认值，
	// 因此老配置文件不写这几项也能正常启动。
	//
	// CodeTTL    验证码有效期，同时决定邮件正文里"X 分钟内有效"的文案
	// Cooldown   同一邮箱两次发码的最小间隔
	// DailyLimit 同一邮箱每日发码上限（注册与找回密码共用一份额度）
	CodeTTL    time.Duration `mapstructure:"code_ttl"`
	Cooldown   time.Duration `mapstructure:"cooldown"`
	DailyLimit int           `mapstructure:"daily_limit"`
}

// SniplinkConfig Sniplink的配置
type SniplinkConfig struct {
	Addr              string        `mapstructure:"addr"`
	JwtSecret         string        `mapstructure:"jwt_secret"`
	JwtExpirationTime time.Duration `mapstructure:"jwt_expiration_time"`
	// LinkDefaultTTL 短链默认有效期。0 表示不设置默认有效期（创建时若不指定则为永久）。
	// 注意：jwt_expiration_time 是登录令牌的过期时间，与本字段无关。
	LinkDefaultTTL    time.Duration `mapstructure:"link_default_ttl"`
	ReadHeaderTimeout time.Duration `mapstructure:"read_header_timeout"`
	RateLimitRps      float64       `mapstructure:"rate_limit_rps"`
	RateLimitBurst    int           `mapstructure:"rate_limit_burst"`
	// GuestDailyLimit 游客(免登录)创建短链的每 IP 每日上限。
	// 未配置或配了非法值(<=0)时,由 cache.GuestQuota 在构造时回退到内置默认值 5。
	GuestDailyLimit int    `mapstructure:"guest_daily_limit"`
	LogMod          string `mapstructure:"log_mod"`

	// AllowedEmailDomains 允许注册的邮箱域名白名单。
	//
	// 匹配规则是**域名精确相等**（忽略大小写），不做后缀包含：
	// 用 HasSuffix 会让 "eviqq.com" 命中 "qq.com"，等于名单形同虚设。
	//
	// 留空表示不限制——默认行为与加这个功能之前一致，不会因为漏配把所有注册挡在门外。
	// 只作用于注册链路（发码 + 提交注册）；找回密码不校验，
	// 否则某个域名被移出名单后，用该域名注册的老用户连密码都找不回来。
	AllowedEmailDomains []string `mapstructure:"allowed_email_domains"`
}

// MySQLConfig MySQL配置
type MySQLConfig struct {
	DSN string `mapstructure:"dsn"`
}

// RedisConfig Redis配置
type RedisConfig struct {
	Addr          string        `mapstructure:"addr"`
	Password      string        `mapstructure:"password"`
	DB            int           `mapstructure:"db"`
	PingTimeout   time.Duration `mapstructure:"ping_timeout"`
	CacheTTL      time.Duration `mapstructure:"cache_ttl"`
	EmptyCacheTTL time.Duration `mapstructure:"empty_cache_ttl"`

	// --- 以下是高阶连接池与超时配置 ---
	PoolSize     int           `mapstructure:"pool_size"`      // 最大连接数
	MinIdleConns int           `mapstructure:"min_idle_conns"` // 最小空闲连接数
	DialTimeout  time.Duration `mapstructure:"dial_timeout"`   // 建立连接超时
	ReadTimeout  time.Duration `mapstructure:"read_timeout"`   // 读超时
	WriteTimeout time.Duration `mapstructure:"write_timeout"`  // 写超时
	PoolTimeout  time.Duration `mapstructure:"pool_timeout"`   // 连接池满时的等待超时
}

func Load() *Config {
	v := viper.New()
	v.SetConfigFile(configFile)

	// 1. 直接读取 config.yaml
	if err := v.ReadInConfig(); err != nil {
		// 失败打日志后退出程序
		log.Fatalf("解析 config.yaml 失败，请检查文件是否存在: %v", err)
	}
	log.Printf("success load config: %s", v.ConfigFileUsed())

	// 2. 开启环境变量覆盖（支持 Docker/K8s 部署时动态修改参数）
	v.AutomaticEnv()
	// 将 . 替换为 _ (例如 sniplink.addr 对应 SNIPLINK_ADDR)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	// 3. 映射到结构体
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		// 失败打日志后退出程序
		log.Fatalf("解析配置失败: %v", err)
	}
	log.Printf("config loaded successfully:")
	log.Printf("  - Server Addr : %s", cfg.Sniplink.Addr)
	if len(cfg.Sniplink.AllowedEmailDomains) == 0 {
		log.Printf("  - Email Domains: 未配置，允许任意邮箱域名注册")
	} else {
		log.Printf("  - Email Domains: 允许 %d 个域名注册", len(cfg.Sniplink.AllowedEmailDomains))
	}
	log.Printf("  - MySQL DSN   : %s", regexp.MustCompile(`:([^@]+)@`).ReplaceAllString(cfg.MySQL.DSN, ":***@"))
	log.Printf("  - Redis Addr  : %s", cfg.Redis.Addr)
	if cfg.SMTP.Host == "" {
		log.Printf("  - SMTP        : 未配置（邮箱验证码功能不可用）")
	} else {
		log.Printf("  - SMTP        : %s:%d (user=%s)", cfg.SMTP.Host, cfg.SMTP.Port, cfg.SMTP.Username)
	}

	return &cfg
}
