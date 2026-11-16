package cache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

const guestQuotaCachePrefix = "sniplink:guest:quota:" // 游客配额缓存键名

// GuestQuota 游客创建短链的每日配额计数器。
// 按"IP + 自然日"在 Redis 里原子自增,当日额度用完即由 service 层拒绝;
// key 自带过期时间,隔天自动作废,不需要任何清理任务。
type GuestQuota struct {
	rdb    *redis.Client
	prefix string
}

func NewGuestQuota(rdb *redis.Client) *GuestQuota {
	return &GuestQuota{rdb: rdb, prefix: guestQuotaCachePrefix}
}

// IncrToday 将该 IP 当日的创建计数原子 +1,返回自增后的值。
// 语义约定:返回值大于配额上限即视为超限——被拒绝的尝试同样占用当日额度,
// 防止用无效请求试探配额边界。
//
// TTL 策略:48 小时不是配额窗口——配额的"一天"由 key 名中的日期保证,
// 跨越自然日后请求写入的是新 key,旧 key 不会再被读写。TTL 只是给这些
// "过气" key 安排的内存清理时间,否则每个 IP 每天都会留下一个死 key。
// 取 48h 而非 24h,是为了给多实例时钟偏差留缓冲:若 key 在某实例仍在
// 写入期间过期,Redis 会静默重建并从 1 重新计数,当日额度就被清零了。
func (q *GuestQuota) IncrToday(ctx context.Context, ip string, now time.Time) (int64, error) {
	key := q.prefix + ip + ":" + now.Format("20060102")

	count, err := q.rdb.Incr(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	if count == 1 {
		// 仅在首个请求时设置 TTL:INCR 是原子的,只有看到 1 的那个请求会执行,
		// 后续请求不重复设置,避免不断续期让计数永不过期。
		if err := q.rdb.Expire(ctx, key, 48*time.Hour).Err(); err != nil {
			return count, err
		}
	}
	return count, nil
}
