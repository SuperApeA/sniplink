package mail

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestBuildMessage(t *testing.T) {
	raw := string(buildMessage("noreply@example.com", "Sniplink", "user@example.com", "123456", SceneRegister, 10*time.Minute))

	// 头部与正文之间必须有一个空行，否则邮件客户端会把正文当成头部解析。
	// 这里刻意检查 "\n\n" 而不是 "\r\n\r\n"：CRLF 由 textproto.dotWriter 统一补齐，
	// 本函数只产出 '\n'（见 buildMessage 注释）。
	if !strings.Contains(raw, "\n\n") {
		t.Fatal("邮件必须包含头部与正文之间的空行")
	}
	if strings.Contains(raw, "\r") {
		t.Fatal("buildMessage 不应自带 CR，避免 dotWriter 重复补 CR 产生 \\r\\r\\n")
	}
	if !strings.Contains(raw, "Subject: ") {
		t.Fatal("缺少 Subject 头")
	}
	// 中文主题必须编码，否则收件端乱码。
	if strings.Contains(raw, "注册验证码") {
		t.Fatal("非 ASCII 主题应经 RFC 2047 编码，不应出现原文")
	}
	if !strings.Contains(raw, "123456") {
		t.Fatal("正文应包含验证码")
	}
	if !strings.Contains(raw, "10 分钟") {
		t.Fatal("正文应包含有效期")
	}
	if !strings.Contains(raw, "Content-Type: text/html; charset=UTF-8") {
		t.Fatal("正文应声明 HTML + UTF-8")
	}
}

func TestBuildMessageTTLFallback(t *testing.T) {
	// ttl 非法时回退到 10 分钟，避免正文出现 "0 分钟有效"。
	raw := string(buildMessage("a@example.com", "S", "b@example.com", "111111", SceneRegister, 0))
	if !strings.Contains(raw, "10 分钟") {
		t.Fatalf("ttl<=0 应回退为 10 分钟, 实际 %s", raw)
	}
}

// 两种场景的文案必须不同：用户收到"注册验证码"却是在改密码，会以为被钓鱼。
func TestSceneContentDiffers(t *testing.T) {
	regSubject, regTitle, _ := sceneContent(SceneRegister)
	resetSubject, resetTitle, _ := sceneContent(SceneResetPassword)

	if regSubject == resetSubject {
		t.Fatalf("注册与重置的主题不应相同: %q", regSubject)
	}
	if regTitle == resetTitle {
		t.Fatalf("注册与重置的标题不应相同: %q", regTitle)
	}

	// 未知场景回退到注册文案，保证模板不为空
	fallbackSubject, _, _ := sceneContent(Scene("unknown"))
	if fallbackSubject != regSubject {
		t.Fatalf("未知场景应回退为注册文案, 实际 %q", fallbackSubject)
	}
}

func TestBuildMessageResetScene(t *testing.T) {
	raw := string(buildMessage("noreply@example.com", "Sniplink", "user@example.com", "654321", SceneResetPassword, 10*time.Minute))
	if !strings.Contains(raw, "重置登录密码") {
		t.Fatal("重置场景正文应包含'重置登录密码'")
	}
	if !strings.Contains(raw, "654321") {
		t.Fatal("正文应包含验证码")
	}
}

func TestNewValidation(t *testing.T) {
	if _, err := New("", 465, "u", "p", "S", time.Second); err == nil {
		t.Fatal("host 为空应报错")
	}
	if _, err := New("smtp.example.com", 0, "u", "p", "S", time.Second); err == nil {
		t.Fatal("端口非法应报错")
	}
	if _, err := New("smtp.example.com", 465, "", "p", "S", time.Second); err == nil {
		t.Fatal("用户名为空应报错")
	}

	s, err := New("smtp.example.com", 465, "u", "p", "", 0)
	if err != nil {
		t.Fatalf("合法配置不应报错: %v", err)
	}
	if s.timeout != 10*time.Second {
		t.Fatalf("timeout<=0 应回退为 10s, 实际 %v", s.timeout)
	}
	if s.fromName != "Sniplink" {
		t.Fatalf("fromName 为空应回退为 Sniplink, 实际 %q", s.fromName)
	}
}

func TestSendVerifyCodeRejectsBadRecipient(t *testing.T) {
	s, err := New("smtp.example.com", 465, "u", "p", "S", time.Second)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// 收件人非法时应在建连之前就返回，不产生网络请求。
	if err := s.SendVerifyCode(context.Background(), "not-an-email", "123456", SceneRegister, time.Minute); err == nil {
		t.Fatal("非法收件人应报错")
	}
	if err := s.SendVerifyCode(context.Background(), "a@example.com", "", SceneRegister, time.Minute); err == nil {
		t.Fatal("空验证码应报错")
	}
}

func TestIsImplicitTLS(t *testing.T) {
	cases := map[string]bool{
		"smtp.example.com:465": true,
		"smtp.example.com:587": false,
		"smtp.example.com:25":  false,
		"bad":                  false,
	}
	for addr, want := range cases {
		if got := isImplicitTLS(addr); got != want {
			t.Fatalf("isImplicitTLS(%q) = %v, want %v", addr, got, want)
		}
	}
}
