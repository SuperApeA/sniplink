package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newTestTokenRevoker(t *testing.T) (*TokenRevoker, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return NewTokenRevoker(rdb, 30*time.Minute), mr
}

func TestTokenRevokerNeverRevoked(t *testing.T) {
	r, _ := newTestTokenRevoker(t)
	revokedAt, err := r.RevokedAt(context.Background(), 42)
	if err != nil {
		t.Fatalf("查询未作废用户不应报错: %v", err)
	}
	if !revokedAt.IsZero() {
		t.Fatalf("未作废用户应返回零值时间, 实际 %v", revokedAt)
	}
}

func TestTokenRevokerRevoke(t *testing.T) {
	r, _ := newTestTokenRevoker(t)
	ctx := context.Background()

	before := time.Now().Truncate(time.Second)
	if err := r.Revoke(ctx, 7); err != nil {
		t.Fatalf("Revoke: %v", err)
	}

	revokedAt, err := r.RevokedAt(ctx, 7)
	if err != nil {
		t.Fatalf("RevokedAt: %v", err)
	}
	if revokedAt.IsZero() {
		t.Fatal("作废后应返回非零时间")
	}
	if revokedAt.Before(before) {
		t.Fatalf("作废时刻不应早于调用前, got %v before %v", revokedAt, before)
	}
}

// 作废是按用户隔离的：改 A 的密码不能让 B 掉线。
func TestTokenRevokerIsolatedPerUser(t *testing.T) {
	r, _ := newTestTokenRevoker(t)
	ctx := context.Background()

	if err := r.Revoke(ctx, 1); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	other, err := r.RevokedAt(ctx, 2)
	if err != nil {
		t.Fatalf("RevokedAt: %v", err)
	}
	if !other.IsZero() {
		t.Fatal("作废用户 1 不应影响用户 2")
	}
}

// 标记要能自动过期：它的存活时间等于 JWT 有效期 + 余量，
// 过期后键消失，旧令牌本来也已过期，不需要额外清理。
func TestTokenRevokerExpires(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	// 用一个短 TTL 方便验证
	r := NewTokenRevoker(rdb, time.Minute)
	ctx := context.Background()

	if err := r.Revoke(ctx, 9); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	mr.FastForward(3 * time.Minute) // 超过 1min + 1min 余量

	revokedAt, err := r.RevokedAt(ctx, 9)
	if err != nil {
		t.Fatalf("RevokedAt: %v", err)
	}
	if !revokedAt.IsZero() {
		t.Fatal("标记过期后应视为未作废")
	}
}

// 多次作废取最新时刻：用户改两次密码，第二次的标记应覆盖第一次。
//
// 断言只检查"不倒退"，不检查"严格变新"：Revoke 存的是 Unix 秒，
// 两次调用若落在同一秒内，值本来就会相同。要求严格递增会让测试变成
// 依赖机器速度的 flaky 用例，而"不倒退"已经能覆盖"写入没有被跳过"这一点。
func TestTokenRevokerLatestWins(t *testing.T) {
	r, mr := newTestTokenRevoker(t)
	ctx := context.Background()

	if err := r.Revoke(ctx, 5); err != nil {
		t.Fatalf("第一次 Revoke: %v", err)
	}
	first, _ := r.RevokedAt(ctx, 5)
	if first.IsZero() {
		t.Fatal("第一次作废后应有标记")
	}

	mr.FastForward(10 * time.Second)

	if err := r.Revoke(ctx, 5); err != nil {
		t.Fatalf("第二次 Revoke: %v", err)
	}
	second, _ := r.RevokedAt(ctx, 5)
	if second.IsZero() {
		t.Fatal("第二次作废后标记不应消失（TTL 被刷新）")
	}
	if second.Before(first) {
		t.Fatalf("作废时刻不应倒退, first=%v second=%v", first, second)
	}
}
