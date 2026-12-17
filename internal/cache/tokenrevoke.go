package cache

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

const tokenRevokePrefix = "sniplink:auth:revoked:" // 用户级"令牌作废时刻"标记

// TokenRevoker 记录"某用户的旧令牌从何时起作废"。
//
// 为什么需要它：JWT 是无状态的，服务端不存令牌，签发出去之后在过期前一直有效。
// 改密码的语义要求"旧登录态立刻失效"，纯无状态做不到，必须引入一点服务端状态。
//
// 为什么用 Redis 而不是给 user 表加 token_version：
//   - 中间件当前"只验签不查库"，这是跳转链路之外所有受保护请求的共同前置，
//     加一次 DB 查询会让每个请求都多一次数据库往返；
//   - Redis 一次 GET 通常 <1ms，且已有连接池；
//   - 标记本身有天然过期时间（等于 JWT 有效期），过期即自动清理，不需要维护字段。
//
// 代价：Redis 里多一类键。相比"每次请求查库"或"改密不生效"，这个代价最小。
type TokenRevoker struct {
	rdb *redis.Client
	ttl time.Duration
}

// NewTokenRevoker 构造吊销器。jwtTTL 为登录令牌有效期——
// 标记只需在"旧令牌可能仍有效"的窗口内存在，窗口一过标记自动过期。
func NewTokenRevoker(rdb *redis.Client, jwtTTL time.Duration) *TokenRevoker {
	if jwtTTL <= 0 {
		jwtTTL = 30 * time.Minute
	}
	// 多留一分钟余量：令牌的 exp 与本地时钟可能有秒级偏差，
	// 标记若先于旧令牌失效，就会出现"旧令牌还能用、标记已消失"的窗口。
	return &TokenRevoker{rdb: rdb, ttl: jwtTTL + time.Minute}
}

func revokeKey(userID uint64) string {
	return tokenRevokePrefix + strconv.FormatUint(userID, 10)
}

// Revoke 把该用户的令牌全部作废，此刻之后签发的令牌不受影响。
// 实现上用 SET 覆盖而不是 INCR：只需要"最近一次作废时刻"，多次改密取最新的即可。
func (r *TokenRevoker) Revoke(ctx context.Context, userID uint64) error {
	return r.rdb.Set(ctx, revokeKey(userID), time.Now().Unix(), r.ttl).Err()
}

// RevokedAt 返回该用户令牌的作废时刻；从未作废过时返回零值时间。
//
// 注意：调用方必须用"签发时间 < 作废时刻"来判定，不能用 <=。
// JWT 的 iat 只有秒级精度，而改密后用户可能在同一秒内重新登录，
// 用 <= 会把刚签发的新令牌一起判死，表现为"改完密码登录后立刻又掉线"。
// 代价是同秒内签发的旧令牌能多活一瞬间，几乎不可能被利用。
func (r *TokenRevoker) RevokedAt(ctx context.Context, userID uint64) (time.Time, error) {
	val, err := r.rdb.Get(ctx, revokeKey(userID)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	sec, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		// 键存在但内容异常（例如被人工写坏）：当作未作废，不阻断服务。
		return time.Time{}, nil
	}
	return time.Unix(sec, 0), nil
}
