// Package mail 负责通过 SMTP 投递邮件。
//
// 设计要点：
//   - 对外只暴露 Mailer 接口，service 层依赖接口而非具体实现，
//     单测可注入 fake，无需真实 SMTP 服务器。
//   - 只依赖标准库 net/smtp，不引第三方发信库。
//   - 端口决定加密方式：465 走隐式 TLS（连上即加密），其他端口走 STARTTLS。
//     国内机房与云厂商普遍封禁 25 端口，不要使用。
package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// ErrNotConfigured SMTP 未配置（host 为空）时返回，调用方据此给出可读提示。
var ErrNotConfigured = errors.New("smtp not configured")

// Scene 邮件场景，决定主题与正文文案。
// 之所以由 mail 包定义而不是让调用方传标题和正文：正文模板属于"发信体验"，
// 集中在发信层才能保证几封邮件风格一致；service 只表达"为什么发"。
type Scene string

const (
	SceneRegister      Scene = "register"       // 注册验证
	SceneResetPassword Scene = "reset_password" // 重置密码
)

// Mailer 发信能力抽象。service 层依赖本接口，便于测试替身。
type Mailer interface {
	SendVerifyCode(ctx context.Context, to, code string, scene Scene, ttl time.Duration) error
}

// Sender SMTP 发信实现。
type Sender struct {
	host     string
	addr     string // host:port
	username string
	password string
	fromName string
	timeout  time.Duration
}

// New 构造 Sender。返回的错误只在配置缺失/非法时出现，
// 不在这里建连——建连放在每次投递时，避免启动阶段被 SMTP 可用性阻塞。
func New(host string, port int, username, password, fromName string, timeout time.Duration) (*Sender, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, ErrNotConfigured
	}
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("invalid smtp port: %d", port)
	}
	if username == "" {
		return nil, errors.New("smtp username is required")
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if fromName == "" {
		fromName = "Sniplink"
	}
	return &Sender{
		host:     host,
		addr:     net.JoinHostPort(host, fmt.Sprint(port)),
		username: username,
		password: password,
		fromName: fromName,
		timeout:  timeout,
	}, nil
}

// SendVerifyCode 投递一封验证码邮件。
// 尊重 ctx 的取消：ctx 到期时立即断开连接，而不是等满 timeout。
func (s *Sender) SendVerifyCode(ctx context.Context, to, code string, scene Scene, ttl time.Duration) error {
	to = strings.TrimSpace(to)
	if _, err := mail.ParseAddress(to); err != nil {
		return fmt.Errorf("invalid recipient address %q: %w", to, err)
	}
	if code == "" {
		return errors.New("empty verify code")
	}

	client, err := s.dial(ctx)
	if err != nil {
		return err
	}
	defer client.Close()

	// 认证。部分内网 SMTP 不需要认证，此时 password 为空可直接跳过。
	if s.password != "" {
		if ok, _ := client.Extension("AUTH"); ok {
			if err := client.Auth(smtp.PlainAuth("", s.username, s.password, s.host)); err != nil {
				return fmt.Errorf("smtp auth failed: %w", err)
			}
		}
	}

	if err := client.Mail(s.username); err != nil {
		return fmt.Errorf("smtp MAIL FROM failed: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("smtp RCPT TO failed: %w", err)
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA failed: %w", err)
	}
	if _, err := w.Write(buildMessage(s.username, s.fromName, to, code, scene, ttl)); err != nil {
		w.Close()
		return fmt.Errorf("smtp write body failed: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close body failed: %w", err)
	}

	return client.Quit()
}

// dial 建立连接并完成握手，同时把 ctx 与 timeout 交织成统一截止时间。
func (s *Sender) dial(ctx context.Context) (*smtp.Client, error) {
	deadline := time.Now().Add(s.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}

	dialer := &net.Dialer{Deadline: deadline}
	tlsCfg := &tls.Config{ServerName: s.host}

	var (
		conn net.Conn
		err  error
	)
	if isImplicitTLS(s.addr) {
		// 465：连上即加密。
		conn, err = tls.DialWithDialer(dialer, "tcp", s.addr, tlsCfg)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", s.addr)
	}
	if err != nil {
		return nil, fmt.Errorf("smtp dial %s failed: %w", s.addr, err)
	}
	_ = conn.SetDeadline(deadline)

	client, err := smtp.NewClient(conn, s.host)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("smtp handshake failed: %w", err)
	}

	if !isImplicitTLS(s.addr) {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			client.Close()
			return nil, errors.New("smtp server does not support STARTTLS")
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			client.Close()
			return nil, fmt.Errorf("smtp STARTTLS failed: %w", err)
		}
		// STARTTLS 之后连接参数重置，需重新设置截止时间。
		_ = conn.SetDeadline(deadline)
	}
	return client, nil
}

// isImplicitTLS 465 端口约定为隐式 TLS。
func isImplicitTLS(addr string) bool {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	return port == "465"
}

// sceneContent 返回某一场景下的主题、标题与说明文案。
func sceneContent(scene Scene) (subject, title, desc string) {
	switch scene {
	case SceneResetPassword:
		return "Sniplink 密码重置验证码",
			"重置登录密码",
			"你正在重置 Sniplink 账号密码，请在页面输入以下验证码继续。"
	default:
		return "Sniplink 注册验证码",
			"邮箱验证码",
			"你正在注册 Sniplink 账号，请在页面输入以下验证码完成验证。"
	}
}

// buildMessage 组装 RFC 5322 邮件正文。
//
// 行分隔符统一用单个 '\n'，不要自己写 "\r\n"：smtp.Client.Data() 返回的
// textproto dotWriter 会把 '\n' 规范化为 "\r\n"，并自动处理行首的 '.' 转义
// （dot-stuffing）。若这里已经写成 "\r\n"，dotWriter 仍会再补一个 '\r'，
// 产生 "\r\r\n"，部分邮件服务端会判定头部格式非法。
//
// 主题用 RFC 2047 编码、正文声明 UTF-8，避免中文乱码。
func buildMessage(fromAddr, fromName, to, code string, scene Scene, ttl time.Duration) []byte {
	minutes := int(ttl.Minutes())
	if minutes <= 0 {
		minutes = 10
	}
	subjectText, title, desc := sceneContent(scene)
	subject := mime.QEncoding.Encode("UTF-8", subjectText)

	body := fmt.Sprintf(`<!DOCTYPE html>
<html lang="zh-CN">
<body style="margin:0;padding:24px;background:#f6f7f9;font-family:-apple-system,'Segoe UI',Roboto,'Helvetica Neue',Arial,sans-serif;">
  <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" style="max-width:480px;margin:0 auto;background:#ffffff;border-radius:12px;padding:32px;">
    <tr><td>
      <p style="margin:0 0 8px;font-size:18px;font-weight:600;color:#111827;">%s</p>
      <p style="margin:0 0 20px;font-size:14px;color:#6b7280;">%s</p>
      <p style="margin:0 0 20px;font-size:32px;font-weight:700;letter-spacing:8px;color:#2563eb;text-align:center;">%s</p>
      <p style="margin:0 0 8px;font-size:13px;color:#9ca3af;">验证码 %d 分钟内有效，仅可使用一次。</p>
      <p style="margin:0;font-size:13px;color:#9ca3af;">若非本人操作，请忽略本邮件，你的账号不会发生变化。</p>
    </td></tr>
  </table>
</body>
</html>`, title, desc, code, minutes)

	var b strings.Builder
	b.WriteString("From: " + (&mail.Address{Name: fromName, Address: fromAddr}).String() + "\n")
	b.WriteString("To: " + to + "\n")
	b.WriteString("Subject: " + subject + "\n")
	b.WriteString("MIME-Version: 1.0\n")
	b.WriteString("Content-Type: text/html; charset=UTF-8\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\n")
	b.WriteString("\n")
	b.WriteString(body)
	return []byte(b.String())
}
