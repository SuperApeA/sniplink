package cache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

const guestQuotaCachePrefix = "sniplink:guest:quota:" // 游客配额缓存键名

// guestDailyQuotaFallback 游客每日配额的兜底值。配置缺失或配了非法值(<=0)时生效,
// 保证公开接口永远有额度上限,不会因为一次配置失误而完全敞开。
const guestDailyQuotaFallback = 5

// GuestQuota 游客创建短链的每日配额：既有计数,也持有上限。
// 按"IP + 自然日"在 Redis 里原子自增,当日额度用完即判定超限;
// key 自带过期时间,隔天自动作废,不需要任何清理任务。
//
// 上限与计数放在同一个组件里,而不是由 service 层各持一半:
// "这个 IP 今天还能不能再建"是配额组件的完整职责,不该拆成
// "service 拿阈值 + cache 给计数"再由调用方自己比较。
type GuestQuota struct {
	rdb    *redis.Client
	prefix string
	// limit 游客每日配额
	limit int
}

// NewGuestQuota 构造游客配额计数器。
// dailyLimit<=0 时回退内置默认值,保证公开接口永远有额度上限。
func NewGuestQuota(rdb *redis.Client, dailyLimit int) *GuestQuota {
	if dailyLimit <= 0 {
		dailyLimit = guestDailyQuotaFallback
	}
	return &GuestQuota{rdb: rdb, prefix: guestQuotaCachePrefix, limit: dailyLimit}
}

// IncrToday 将该 IP 当日的创建计数原子 +1,并判定本次是否超限。
//
// exceeded=true 表示本次创建应被拒绝,此时计数已经占用——这是刻意的:
// 被拒绝的尝试同样消耗当日额度,防止用无效请求试探配额边界。
// 调用方在 err != nil 时应当放行(当前策略),因为发号器同样依赖 Redis,
// 创建会随即失败,不需要在这里提前拒绝。
//
// TTL 策略:48 小时不是配额窗口——配额的"一天"由 key 名中的日期保证,
// 跨越自然日后请求写入的是新 key,旧 key 不会再被读写。TTL 只是给这些
// "过气" key 安排的内存清理时间,否则每个 IP 每天都会留下一个死 key。
// 取 48h 而非 24h,是为了给多实例时钟偏差留缓冲:若 key 在某实例仍在
// 写入期间过期,Redis 会静默重建并从 1 重新计数,当日额度就被清零了。
func (q *GuestQuota) IncrToday(ctx context.Context, ip string, now time.Time) (int64, bool, error) {
	key := q.prefix + ip + ":" + now.Format("20060102")

	count, err := q.rdb.Incr(ctx, key).Result()
	if err != nil {
		return 0, false, err
	}
	if count == 1 {
		// 仅在首个请求时设置 TTL:INCR 是原子的,只有看到 1 的那个请求会执行,
		// 后续请求不重复设置,避免不断续期让计数永不过期。
		if err := q.rdb.Expire(ctx, key, 48*time.Hour).Err(); err != nil {
			return count, false, err
		}
	}
	// limit 在构造时已归一化为正数,这里直接比较。
	return count, count > int64(q.limit), nil
}
