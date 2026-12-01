package service

import (
	"context"
	"errors"
	"log"
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"sniplink/internal/cache"
	"sniplink/internal/idgen"
	"sniplink/internal/model"
	"sniplink/internal/repository"
	"sniplink/internal/shortcode"
)

var codeRe = regexp.MustCompile(`^[0-9A-Za-z_-]{1,16}$`)

// 保留字,避免与 API / 静态资源路径冲突
var reserved = map[string]struct{}{
	// TODO：这里要同步router中注册过的接口，都要作为系统保留字，不能让用户设定为短码，前端短码也校验一下
	"api":         {}, // 后端接口前缀
	"login":       {}, // 登录接口
	"register":    {}, // 注册接口
	"static":      {}, // 避免和静态资源目录冲突
	"favicon.ico": {}, // 浏览器默认请求的网站图标接口
	"healthz":     {}, // 健康检查接口
	"robots.txt":  {}, // 搜索引擎爬虫规则文件
}

type LinkService struct {
	repo  *repository.LinkRepo
	cache *cache.LinkCache
	quota *cache.GuestQuota
	gen   *idgen.Generator
	codec *shortcode.Codec
	// guestDailyLimit 游客每 IP 每日创建上限，<=0 时在 ShortenGuest 里回退内置默认值。
	guestDailyLimit int

	stats  chan string
	stopCh chan struct{}
	wg     sync.WaitGroup
}

// NewLinkService 构造短链服务。
//
// 第六个参数刻意只收游客配额，而不是整个 *config.Config：
// 服务层不该持有 MySQL DSN、JWT 密钥这类它用不到、也不该有能力读到的东西。
// 缓存 TTL 同理已下沉到 cache.LinkCache 的构造参数里。
func NewLinkService(repo *repository.LinkRepo, c *cache.LinkCache, quota *cache.GuestQuota, gen *idgen.Generator, codec *shortcode.Codec, guestDailyLimit int) *LinkService {
	s := &LinkService{
		repo:            repo,
		cache:           c,
		quota:           quota,
		gen:             gen,
		codec:           codec,
		guestDailyLimit: guestDailyLimit,
		stats:           make(chan string, 4096),
		stopCh:          make(chan struct{}),
	}
	s.wg.Add(1)
	go s.statsWorker()
	return s
}

// Shorten 创建短链。customCode 为空则自动生成;ttl>0 表示过期时间。
func (s *LinkService) Shorten(ctx context.Context, rawURL, customCode string, ttl time.Duration, userID uint64) (*model.Link, error) {
	target, err := normalizeURL(rawURL)
	if err != nil {
		return nil, err
	}

	link := &model.Link{URL: target, UserID: userID, Enabled: true}
	if ttl > 0 {
		exp := time.Now().Add(ttl)
		link.ExpiresAt = &exp
	}

	if customCode != "" {
		if err := validCustomCode(customCode); err != nil {
			return nil, err
		}
		link.Code = customCode
		if err := s.repo.Create(ctx, link); err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return nil, ErrCodeTaken
			}
			return nil, err
		}
		return link, nil
	}

	// 自动生成:Redis 发号 + Sqids 混淆,DB 唯一索引兜底重试
	return s.createWithGeneratedCode(ctx, link)
}

// createWithGeneratedCode 用发号器生成自增 ID,经 Sqids 混淆成短码后落库,
// DB 唯一索引兜底重试(最多 5 次)。供登录用户的自动发号与游客创建两条路径复用。
func (s *LinkService) createWithGeneratedCode(ctx context.Context, link *model.Link) (*model.Link, error) {
	for i := 0; i < 5; i++ {
		id, err := s.gen.Next(ctx)
		if err != nil {
			return nil, err
		}
		code, err := s.codec.Encode(id)
		if err != nil {
			return nil, err
		}
		link.Code = code
		link.ID = 0
		if err := s.repo.Create(ctx, link); err == nil {
			return link, nil
		} else if !errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, err
		}
	}
	return nil, ErrGenFailed
}

// guestLinkTTL 游客短链固定有效期。免登录创建的链接 24 小时后自动失效,
// 防止公开接口被当作免费永久外链或钓鱼链接池使用。
const guestLinkTTL = 24 * time.Hour

// guestDailyQuotaFallback 游客每日配额的兜底值。配置缺失或配了非法值(<=0)时生效,
// 保证公开接口永远有额度上限,不会因为一次配置失误而完全敞开。
const guestDailyQuotaFallback = 5

// ShortenGuest 游客创建短链:归属 user_id=0(无账号),固定 24 小时有效期,随机短码。
// 自定义短码与自定义有效期对游客不可用,参数只收目标 URL 与客户端 IP——
// 有效期、归属、短码形态完全由服务端决定。
//
// 防滥用共三层:组级全局限流(路由层)→ 按 IP 令牌桶(路由层)→ 每 IP 每日配额(本方法,可配置)。
// 配额计数放在 URL 校验之后:被拒绝的尝试同样占用当日额度,防止用无效请求试探边界;
// 计数失败(Redis 异常)时放行不阻断——此时发号器同样依赖 Redis,创建会随即失败,无需提前拒绝。
func (s *LinkService) ShortenGuest(ctx context.Context, rawURL, clientIP string) (*model.Link, error) {
	target, err := normalizeURL(rawURL)
	if err != nil {
		return nil, err
	}

	limit := s.guestDailyLimit
	if limit <= 0 {
		limit = guestDailyQuotaFallback
	}
	if clientIP != "" {
		count, err := s.quota.IncrToday(ctx, clientIP, time.Now())
		if err != nil {
			log.Printf("guest quota incr %s: %v", clientIP, err)
		} else if count > int64(limit) {
			return nil, ErrGuestQuotaExceeded
		}
	}

	exp := time.Now().Add(guestLinkTTL)
	link := &model.Link{URL: target, UserID: 0, Enabled: true, ExpiresAt: &exp}
	return s.createWithGeneratedCode(ctx, link)
}

// Resolve 解析短码,返回长链接。
func (s *LinkService) Resolve(ctx context.Context, code string) (string, error) {
	// 1. 查缓存
	if target, hit, err := s.cache.Get(ctx, code); err == nil && hit {
		if target == "" {
			return "", ErrNotFound
		}
		s.recordClick(code)
		return target, nil
	}

	// 2. 回源 DB
	link, err := s.repo.FindByCode(ctx, code)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_ = s.cache.SetNotFound(ctx, code)
			return "", ErrNotFound
		}
		return "", err
	}

	now := time.Now()
	if !link.Enabled {
		// 已禁用:按"不存在"处理,并写入空值缓存挡住后续穿透。
		// SetEnabled 在重新启用时会清掉这个标记,跳转立即恢复。
		_ = s.cache.SetNotFound(ctx, code)
		return "", ErrNotFound
	}
	if link.IsExpired(now) {
		_ = s.cache.SetNotFound(ctx, code)
		return "", ErrNotFound
	}

	// 3. 回填缓存。这里只表达"链接什么时候过期"，缓存存多久由 LinkCache 决定
	//    （它内部取默认 TTL 与剩余有效期中较小者）。
	_ = s.cache.Set(ctx, code, link.URL, link.ExpiresAt)

	s.recordClick(code)
	return link.URL, nil
}

func (s *LinkService) Get(ctx context.Context, code string) (*model.Link, error) {
	l, err := s.repo.FindByCode(ctx, code)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return l, nil
}

// ListParams 列表查询参数（来自 HTTP 请求，未钳制；service 层统一钳制）。
type ListParams struct {
	Status   string
	Search   string
	Sort     string
	Page     int
	PageSize int
}

// 列表分页的默认与上限值。
const (
	DefaultListPageSize = 10
	MaxListPageSize     = 100
)

// ListResult 分页列表结果。JSON 结构即 my_links 接口的响应体。
type ListResult struct {
	Links      []model.Link       `json:"links"`
	Counts     model.LinkOverview `json:"counts"`
	Total      int64              `json:"total"`
	Page       int                `json:"page"`
	PageSize   int                `json:"page_size"`
	TotalPages int64              `json:"total_pages"`
}

// clampListParams 钳制列表参数：页码 ≥1，页大小 1..100，非法 status/sort 回落默认。
func clampListParams(p ListParams) ListParams {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.PageSize < 1 {
		p.PageSize = DefaultListPageSize
	}
	if p.PageSize > MaxListPageSize {
		p.PageSize = MaxListPageSize
	}
	switch p.Status {
	case "active", "disabled", "expired":
	default:
		p.Status = "all"
	}
	switch p.Sort {
	case "clicks":
	default:
		p.Sort = "newest"
	}
	return p
}

// GetUserLinksPage 分页查询某用户的短链，附带标签计数。
// status/search/sort 全部在数据库层完成，前端只渲染当前页——
// 这样分页才是真分页，而不是"拉全量在前端切片"。
func (s *LinkService) GetUserLinksPage(ctx context.Context, userID uint64, p ListParams) (ListResult, error) {
	p = clampListParams(p)

	links, total, err := s.repo.ListByUserPage(ctx, repository.LinkListQuery{
		UserID:   userID,
		Status:   p.Status,
		Search:   p.Search,
		Sort:     p.Sort,
		Page:     p.Page,
		PageSize: p.PageSize,
	})
	if err != nil {
		return ListResult{}, err
	}

	overview, err := s.repo.OverviewByUser(ctx, userID)
	if err != nil {
		return ListResult{}, err
	}

	return ListResult{
		Links:      links,
		Counts:     overview,
		Total:      total,
		Page:       p.Page,
		PageSize:   p.PageSize,
		TotalPages: (total + int64(p.PageSize) - 1) / int64(p.PageSize),
	}, nil
}

// GetUserOverview 用户的聚合概览（控制台统计与"最受欢迎"榜）。
func (s *LinkService) GetUserOverview(ctx context.Context, userID uint64) (model.LinkOverview, error) {
	overview, err := s.repo.OverviewByUser(ctx, userID)
	if err != nil {
		return model.LinkOverview{}, err
	}
	top, err := s.repo.TopByUser(ctx, userID, 3)
	if err != nil {
		return model.LinkOverview{}, err
	}
	overview.Top = top
	return overview, nil
}

func (s *LinkService) Delete(ctx context.Context, code string) error {
	if err := s.repo.DeleteByCode(ctx, code); err != nil {
		return err
	}
	_ = s.cache.Del(ctx, code)
	return nil
}

// SetEnabled 启用或禁用短链。禁用后跳转立即视为不存在,可随时恢复。
// 与 Delete 的契约一致:存在性与归属校验由 handler 层先行完成(先 Get 再操作),
// 本方法对不存在的短码返回 nil 且无副作用危害。
// 两个方向都清缓存:禁用要清掉热缓存(缓存里只有目标 URL,没有启用状态,
// 不清则已禁用的短链仍会继续 302);启用要清掉可能残留的"不存在"空值标记,
// 否则最长会在 EmptyCacheTTL 内无法恢复跳转。
func (s *LinkService) SetEnabled(ctx context.Context, code string, enabled bool) error {
	if err := s.repo.SetEnabledByCode(ctx, code, enabled); err != nil {
		return err
	}
	_ = s.cache.Del(ctx, code)
	return nil
}

func (s *LinkService) Close() {
	close(s.stopCh)
	s.wg.Wait()
}

// ---------- 访问统计(异步批量) ----------

func (s *LinkService) recordClick(code string) {
	select {
	case s.stats <- code:
	default:
		// 队列满则丢弃,跳转链路不能因此变慢
	}
}

func (s *LinkService) statsWorker() {
	defer s.wg.Done()

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	buf := make(map[string]int64, 256)

	flush := func() {
		if len(buf) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		for code, n := range buf {
			if err := s.repo.IncrClick(ctx, code, n); err != nil {
				log.Printf("incr click %s: %v", code, err)
			}
		}
		cancel()
		buf = make(map[string]int64, 256)
	}

	for {
		select {
		case code := <-s.stats:
			buf[code]++
			if len(buf) >= 500 {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-s.stopCh:
			// 排空 channel 后刷库
			for {
				select {
				case code := <-s.stats:
					buf[code]++
				default:
					flush()
					return
				}
			}
		}
	}
}

// ---------- 工具函数 ----------

func normalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return "", ErrInvalidURL
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", ErrInvalidURL
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", ErrInvalidURL
	}
	if u.Host == "" {
		return "", ErrInvalidURL
	}
	// 拒绝单标签主机名（如 https://abc）：URL 规范允许解析，但公网不可访问，
	// 会被滥用来生成"看起来合法"的垃圾短链。有效的目标只有三种：
	// 带点的域名、localhost（本地/内网调试）、含冒号的 IPv6 字面量。
	host := u.Hostname()
	if host != "localhost" && !strings.Contains(host, ".") && !strings.Contains(host, ":") {
		return "", ErrInvalidURL
	}
	// 拒绝指向内网/保留地址的目标：短链会隐藏真实目的地，若允许指向私网 IP
	// 或特殊后缀域名，就成了打访客局域网设备（路由器后台等）的跳板。
	// 已知边界（不在此层覆盖）：解析到内网的公网域名与 DNS rebinding——
	// 创建时做 DNS 解析有 TOCTOU，且服务端解析视角≠访客浏览器视角；
	// 严防需在跳转层（302 前）判定，代价是主路径引入 DNS 依赖，暂缓。
	if isForbiddenHost(host) {
		return "", ErrForbiddenTarget
	}
	return u.String(), nil
}

// isForbiddenHost 判定 host 是否为不允许作为短链目标的内网/保留地址。
// 只做字符串层判定（不发起 DNS 解析），覆盖三类：
//  1. IP 字面量中的回环/私网/链路本地/未指定/CGNAT——IPv4-mapped（::ffff:a.b.c.d）
//     先 To4 归一化再判定；net.ParseIP 本身会拒绝带前导零的写法
//  2. 纯数字 host——浏览器会按十进制 IP 解析（如 http://3232235777 = 192.168.1.1），
//     而 net.ParseIP 不认这种形式，必须显式拦截
//  3. 特殊解析后缀 .local/.internal/.lan/.home/.corp
//
// 显式放行：localhost——本地调试建测试短链是合理用途，不属于攻击面。
func isForbiddenHost(host string) bool {
	lower := strings.ToLower(host)
	for _, suffix := range []string{".local", ".internal", ".lan", ".home", ".corp"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}

	// 纯数字 host：浏览器按十进制 IP 解析的混淆形式（如 3232235777）
	if isNumericHost(host) {
		return true
	}

	// IPv6 字面量带端口时 Hostname() 已剥掉 []，ParseIP 可直接解析
	if ip := net.ParseIP(host); ip != nil {
		if ipv4 := ip.To4(); ipv4 != nil {
			// CGNAT 100.64.0.0/10：IsPrivate() 不覆盖此段，需单独判定
			if ipv4[0] == 100 && ipv4[1] >= 64 && ipv4[1] <= 127 {
				return true
			}
			ip = ipv4
		}
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsUnspecified() || ip.IsLinkLocalMulticast()
	}
	return false
}

// isNumericHost 判断 host 是否为纯数字（十进制 IP 混淆形式）。
func isNumericHost(host string) bool {
	if host == "" {
		return false
	}
	for i := 0; i < len(host); i++ {
		if host[i] < '0' || host[i] > '9' {
			return false
		}
	}
	return true
}

func validCustomCode(code string) error {
	if !codeRe.MatchString(code) {
		return ErrInvalidCode
	}
	if _, ok := reserved[strings.ToLower(code)]; ok {
		return ErrReservedCode
	}
	return nil
}
