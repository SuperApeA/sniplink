package service

import (
	"context"
	"errors"
	"log"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"sniplink/internal/cache"
	"sniplink/internal/config"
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
	gen   *idgen.Generator
	cfg   *config.Config

	stats  chan string
	stopCh chan struct{}
	wg     sync.WaitGroup
}

func NewLinkService(repo *repository.LinkRepo, c *cache.LinkCache, gen *idgen.Generator, cfg *config.Config) *LinkService {
	s := &LinkService{
		repo:   repo,
		cache:  c,
		gen:    gen,
		cfg:    cfg,
		stats:  make(chan string, 4096),
		stopCh: make(chan struct{}),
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

	// 自动生成:Redis 发号 + Base62,DB 唯一索引兜底重试
	for i := 0; i < 5; i++ {
		id, err := s.gen.Next(ctx)
		if err != nil {
			return nil, err
		}
		link.Code = shortcode.Encode(id)
		link.ID = 0
		err = s.repo.Create(ctx, link)
		if err == nil {
			return link, nil
		}
		if !errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, err
		}
	}
	return nil, ErrGenFailed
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
			_ = s.cache.SetNotFound(ctx, code, s.cfg.Redis.EmptyCacheTTL)
			return "", ErrNotFound
		}
		return "", err
	}

	now := time.Now()
	if !link.Enabled {
		// 已禁用:按"不存在"处理,并写入空值缓存挡住后续穿透。
		// SetEnabled 在重新启用时会清掉这个标记,跳转立即恢复。
		_ = s.cache.SetNotFound(ctx, code, s.cfg.Redis.EmptyCacheTTL)
		return "", ErrNotFound
	}
	if link.IsExpired(now) {
		_ = s.cache.SetNotFound(ctx, code, s.cfg.Redis.EmptyCacheTTL)
		return "", ErrNotFound
	}

	// 3. 回填缓存(过期时间早于缓存 TTL 时按剩余时间设置)
	ttl := s.cfg.Redis.CacheTTL
	if link.ExpiresAt != nil {
		if remain := link.ExpiresAt.Sub(now); remain < ttl {
			ttl = remain
		}
	}
	_ = s.cache.Set(ctx, code, link.URL, ttl)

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

func (s *LinkService) GetUserLinks(ctx context.Context, userID uint64) (*[]model.Link, error) {
	links, err := s.repo.FindByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return links, nil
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
	return u.String(), nil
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
