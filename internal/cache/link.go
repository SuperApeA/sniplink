package cache

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	linkCachePrefix = "sniplink:link:" // 短链缓存键名
	emptyMark       = "\x00"           // 空值标记,防止缓存穿透}
)

// LinkCache 短链跳转缓存。
//
// TTL 策略由构造时注入而不是每次 Set 时由调用方传参：缓存存多久是缓存层的决策，
// 业务层只该表达"这条链接什么时候过期"。
type LinkCache struct {
	rdb      *redis.Client
	prefix   string
	ttl      time.Duration // 命中回填的默认缓存时长
	emptyTTL time.Duration // "不存在"空值标记的缓存时长，防穿透
}

// NewLinkCache 构造短链缓存。
// ttl 为回填缓存的默认时长，emptyTTL 为"不存在"空值标记的时长。
// 非法值(<=0)回退内置默认值，与 GuestQuota 的约定一致。
func NewLinkCache(rdb *redis.Client, ttl, emptyTTL time.Duration) *LinkCache {
	if ttl <= 0 {
		ttl = time.Hour
	}
	if emptyTTL <= 0 {
		emptyTTL = time.Minute
	}
	return &LinkCache{rdb: rdb, prefix: linkCachePrefix, ttl: ttl, emptyTTL: emptyTTL}
}

func (c *LinkCache) key(code string) string { return c.prefix + code }

// Get 返回 (url, hit, err)。hit=true 且 url=="" 表示命中了"不存在"的缓存。
func (c *LinkCache) Get(ctx context.Context, code string) (string, bool, error) {
	v, err := c.rdb.Get(ctx, c.key(code)).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if v == emptyMark {
		return "", true, nil
	}
	return v, true, nil
}

// Set 写入目标 URL。
// expireAt 非空且早于默认 TTL 时按剩余时间设置，避免链接已过期而缓存还留着。
// 剩余时间已耗尽则不写——缓存一条已失效的链接没有意义。
func (c *LinkCache) Set(ctx context.Context, code, url string, expireAt *time.Time) error {
	ttl := c.ttl
	if expireAt != nil {
		if remain := time.Until(*expireAt); remain < ttl {
			ttl = remain
		}
	}
	if ttl <= 0 {
		return nil
	}
	return c.rdb.Set(ctx, c.key(code), url, ttl).Err()
}

// SetNotFound 写入"不存在"空值标记，挡住对同一短码的重复穿透查询。
func (c *LinkCache) SetNotFound(ctx context.Context, code string) error {
	return c.rdb.Set(ctx, c.key(code), emptyMark, c.emptyTTL).Err()
}

func (c *LinkCache) Del(ctx context.Context, code string) error {
	return c.rdb.Del(ctx, c.key(code)).Err()
}
