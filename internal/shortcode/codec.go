// Package shortcode 把发号器产生的自增 ID 混淆成不可预测的短码。
// 编解码基于 Sqids（github.com/sqids/sqids-go）：字母表在每次启动时从 Base62
// 字符集随机洗牌生成——同进程内同一 ID 永远映射到同一短码；重启后映射改变，
// 但短码作为不透明字符串存储，历史链接照常跳转，新短码与历史码的碰撞由
// DB 唯一索引兜底。公开算法 + 每次启动随机的字母表 = 短码不可预测、
// 不可离线推算、不可枚举，且不存在"字母表泄露"的攻击面（它根本不持久化）。
package shortcode

import (
	"fmt"
	"math/rand"

	"github.com/sqids/sqids-go"
)

// base62Chars 短码允许的全部字符，与自定义短码的前端/后端校验规则保持一致。
const base62Chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// DefaultMinLength 短码最小长度。62^6 ≈ 568 亿，保证枚举空间足够大；
// 更短的码会让"全量枚举探测"变得可行。
const DefaultMinLength = 6

// Codec 短码编解码器。
type Codec struct {
	sq *sqids.Sqids
}

// NewCodec 创建编解码器：字母表每次启动从 Base62 字符集随机洗牌，
// 映射关系只存在于本进程内存中——不落盘、不入配置，没有可泄露的密钥面。
// 随机化保证相邻 ID 的短码彼此无关；Sqids 的确定性保证同进程内同一 ID
// 永远得到同一短码。
func NewCodec() *Codec {
	runes := []rune(base62Chars)
	rand.Shuffle(len(runes), func(i, j int) { runes[i], runes[j] = runes[j], runes[i] })

	sq, err := sqids.New(sqids.Options{
		Alphabet:  string(runes),
		MinLength: DefaultMinLength,
	})
	if err != nil {
		// 按构造不可能发生：字母表恒为 62 个唯一 Base62 字符。
		// 保留 panic 作为防御性兜底——构造失败等于编解码器不可用，启动即失败最安全。
		panic(fmt.Sprintf("shortcode: 初始化 Sqids 失败: %v", err))
	}
	return &Codec{sq: sq}
}

// Encode 把自增 ID 混淆成短码。同进程内确定性：同一 ID 永远得到同一短码。
func (c *Codec) Encode(n uint64) (string, error) {
	return c.sq.Encode([]uint64{n})
}

// Decode 短码还原为 ID，仅供排查使用（跳转链路不依赖它，跳转直接查缓存/库）。
// 注意两点：1) Sqids 存在非规范编码（多个 ID 可解出同一串），本业务把短码
// 当作不透明字符串存储与匹配，不受影响；2) 字母表每次启动随机，历史短码
// 无法用当前字母表实例反解——需要反查时以短码查库即可。
func (c *Codec) Decode(s string) (uint64, error) {
	numbers := c.sq.Decode(s)
	if len(numbers) == 0 {
		return 0, fmt.Errorf("无法解码短码 %q", s)
	}
	return numbers[0], nil
}
