// Package shortcode 把发号器产生的自增 ID 混淆成不可预测的短码。
// 编解码基于 Sqids（github.com/sqids/sqids-go）：同一 ID 永远映射到同一短码，
// 相邻 ID 的短码彼此无关；映射的"密钥"是乱序字母表（configs 的 shortcode_alphabet）。
package shortcode

import (
	"fmt"
	"log"
	"strings"

	"github.com/sqids/sqids-go"
)

// base62Chars 短码允许的全部字符，与自定义短码的前端/后端校验规则保持一致。
const base62Chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// DefaultMinLength 短码最小长度。62^6 ≈ 568 亿，保证枚举空间足够大；
// 更短的码会让"全量枚举探测"变得可行。
const DefaultMinLength = 6

// Codec 短码编解码器。封装 Sqids 的多数组 API，本业务只编解码单个 ID。
type Codec struct {
	sq *sqids.Sqids
}

// NewCodec 创建编解码器。
//   - alphabet 为空：退回 Sqids 默认字母表。短码仍然乱序，但映射可被知道算法的
//     人离线推算，生产环境务必配置乱序字母表（调用方应输出告警）。
//   - alphabet 非空：必须是 62 字符的 Base62 全排列（保证短码字符集合法、
//     编码空间不缩水），否则返回错误，调用方应视作致命配置错误。
//   - minLength < 6：回退 DefaultMinLength。
func NewCodec(alphabet string, minLength uint8) (*Codec, error) {
	if minLength < DefaultMinLength {
		minLength = DefaultMinLength
	}

	opts := sqids.Options{MinLength: minLength}
	if alphabet != "" {
		if err := validateAlphabet(alphabet); err != nil {
			return nil, err
		}
		opts.Alphabet = alphabet
	}

	sq, err := sqids.New(opts)
	if err != nil {
		return nil, fmt.Errorf("初始化 Sqids: %w", err)
	}
	return &Codec{sq: sq}, nil
}

// validateAlphabet 校验字母表是 Base62 全排列：长度 62、无重复、字符集合法。
// 长度缩水会让短码空间随之缩水，字符集越界会让短码撞上自定义短码的校验规则。
func validateAlphabet(alphabet string) error {
	if len(alphabet) != len(base62Chars) {
		return fmt.Errorf("乱序字母表必须为 %d 个字符的 Base62 全排列，当前 %d 个字符", len(base62Chars), len(alphabet))
	}
	seen := make(map[byte]bool, len(alphabet))
	for i := 0; i < len(alphabet); i++ {
		c := alphabet[i]
		if strings.IndexByte(base62Chars, c) < 0 {
			return fmt.Errorf("乱序字母表含非法字符 %q", c)
		}
		if seen[c] {
			return fmt.Errorf("乱序字母表含重复字符 %q", c)
		}
		seen[c] = true
	}
	return nil
}

// MustNewCodec 同 NewCodec，但在字母表配置非法时 panic——遵循 Must* 惯例，
// 仅适用于启动期的一次性构造（进程直接快速失败，带完整堆栈）。
// 字母表留空时回退 Sqids 默认字母表并输出告警：默认配置的映射可被任何人用
// 公开库离线逐条复现（官方文档即印有固定输出示例），等于没有枚举防护。
func MustNewCodec(alphabet string, minLength uint8) *Codec {
	codec, err := NewCodec(alphabet, minLength)
	if err != nil {
		panic(fmt.Sprintf("shortcode: %v", err))
	}
	if alphabet == "" {
		log.Println("⚠️  未配置 sniplink.shortcode_alphabet：默认字母表是公开算法，" +
			"任何人可用公开库离线复现全部短码映射（等于没有枚举防护），生产环境务必配置乱序字母表")
	}
	return codec
}

// Encode 把自增 ID 混淆成短码。确定性：同一 ID 永远得到同一短码，
// 重复执行不会漂移，历史链接不受字母表变更影响（库里存的是码字符串）。
func (c *Codec) Encode(n uint64) (string, error) {
	return c.sq.Encode([]uint64{n})
}

// Decode 短码还原为 ID，仅供排查使用（跳转链路不依赖它，跳转直接查缓存/库）。
// 注意 Sqids 官方提示：多个 ID 可能解出同一串（非规范编码）——本业务把短码
// 当作不透明字符串存储与匹配，不受此影响；这里取首元素。
func (c *Codec) Decode(s string) (uint64, error) {
	numbers := c.sq.Decode(s)
	if len(numbers) == 0 {
		return 0, fmt.Errorf("无法解码短码 %q", s)
	}
	return numbers[0], nil
}
