// crack_internal_test.go 覆盖 crack 的三块核心：
//   - 离线摘要计算是否与 RFC 2617 / WS-Security 规范一致（算错等于白破解）；
//   - 参数解析与模式前置校验（拼错开关时要立刻报错，而不是跑一半）；
//   - 目标字典推导的确定性（同一目标每次生成必须一致，便于 diff）。
package tests

import (
	"crypto/sha1"
	"encoding/base64"
	. "github.com/ctkqiang/pwncamera/internal/functions"
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/network/onvif"
	"github.com/ctkqiang/pwncamera/internal/network/rtsp"
)

// TestDigestResponseRFC2617Vector 用 RFC 2617 §3.5 的官方算例钉住
// Digest 摘要：这条向量算不对，说明哈希链路被改坏了。
func TestDigestResponseRFC2617Vector(t *testing.T) {
	params := map[string]string{
		"realm":     "testrealm@host.com",
		"nonce":     "dcd98b7102dd2f0e8b11d0f600bfb0c093",
		"qop":       "auth",
		"nc":        "00000001",
		"cnonce":    "0a4f113b",
		"algorithm": "MD5",
	}

	got := rtsp.DigestResponse("Mufasa", "Circle Of Life", "GET", "/dir/index.html", params)

	const want = "6629fae49393a05397450978507c4ef1"
	if got != want {
		t.Errorf("DigestResponse = %q，期望 RFC 2617 算例 %q", got, want)
	}
}

// TestDigestResponseNoQop 覆盖无 qop 的老式摘要
// （HA1:nonce:HA2），大量老固件仍用这种写法。
func TestDigestResponseNoQop(t *testing.T) {
	params := map[string]string{
		"realm": "IP Camera",
		"nonce": "abcdef",
	}

	got := rtsp.DigestResponse("admin", "1234", "DESCRIBE", "/", params)
	if len(got) != 32 {
		t.Fatalf("无 qop 摘要应是 32 位十六进制，得到 %q", got)
	}

	// 同一组输入必须稳定复现。
	if again := rtsp.DigestResponse("admin", "1234", "DESCRIBE", "/", params); again != got {
		t.Errorf("同输入两次结果不一致: %q vs %q", got, again)
	}
}

// TestDigestResponseUnsupportedReturnsEmpty 不支持的算法 / qop
// 必须返回空串，让上层放弃该组合而不是算出一个错的摘要。
func TestDigestResponseUnsupportedReturnsEmpty(t *testing.T) {
	cases := []map[string]string{
		{"realm": "r", "nonce": "n", "algorithm": "SHA-256"},
		{"realm": "r", "nonce": "n", "qop": "auth-int", "nc": "1", "cnonce": "c"},
		{"nonce": "n"}, // 缺 realm
		{"realm": "r"}, // 缺 nonce
		{"realm": "r", "nonce": "n", "qop": "auth"}, // 缺 nc / cnonce
	}

	for index, params := range cases {
		if got := rtsp.DigestResponse("u", "p", "GET", "/", params); got != "" {
			t.Errorf("用例 %d 应返回空串，得到 %q", index, got)
		}
	}
}

// TestWssePasswordDigest 用独立实现（不在测试里复用被测函数）核对
// WS-Security PasswordDigest = Base64(SHA1(nonce||created||password))。
func TestWssePasswordDigest(t *testing.T) {
	nonceRaw, err := base64.StdEncoding.DecodeString("Tnl7WlQ0b1pUaw==")
	if err != nil {
		t.Fatalf("测试向量解码失败: %v", err)
	}

	created := "2026-01-02T03:04:05Z"
	password := "admin123"

	// 独立算一遍期望值。
	digestInput := append(append(append([]byte{}, nonceRaw...), created...), password...)
	expectedSum := sha1Sum(digestInput)
	expected := base64.StdEncoding.EncodeToString(expectedSum)

	got := onvif.WssePasswordDigest(nonceRaw, created, password)
	if got != expected {
		t.Errorf("WssePasswordDigest = %q，期望 %q", got, expected)
	}

	// 摘要必须随口令变化，否则字典遍历永远命中不了。
	other := onvif.WssePasswordDigest(nonceRaw, created, "other")
	if other == got {
		t.Error("不同口令得到相同摘要")
	}
}

// sha1Sum 是测试侧的独立 SHA-1，直接走标准库，
// 不经过 onvif 包的实现路径。
func sha1Sum(data []byte) []byte {
	sum := sha1.Sum(data) //nolint:gosec // 测试算例需要与规范一致的 SHA-1
	return sum[:]
}

// TestParseCrackOptionsDigest 校验 digest 模式的参数归位。
func TestParseCrackOptionsDigest(t *testing.T) {
	options, done, err := ParseCrackOptions(CrackModeDigest, []string{
		"--challenge", `Digest realm="IP Camera", nonce="abc", qop="auth"`,
		"--authorization", `Digest username="admin", response="deadbeef", uri="/", nc=00000001, cnonce="xyz"`,
		"--method", "OPTIONS",
	})
	if done {
		t.Fatalf("不应触发帮助退出: %v", err)
	}
	if err != nil {
		t.Fatalf("合法参数报错: %v", err)
	}

	if options.Mode != CrackModeDigest {
		t.Errorf("模式 = %q", options.Mode)
	}
	if options.Method != "OPTIONS" {
		t.Errorf("--method = %q", options.Method)
	}
	if options.Challenge == "" || options.Authorization == "" {
		t.Error("挑战与认证头未归位")
	}
}

// TestParseCrackOptionsPositionalDigest 位置参数应能直接充当目标摘要。
func TestParseCrackOptionsPositionalDigest(t *testing.T) {
	options, done, err := ParseCrackOptions(CrackModeDigest, []string{
		"--challenge", `Digest realm="r", nonce="n"`,
		"deadbeefdeadbeefdeadbeefdeadbeef",
	})
	if done || err != nil {
		t.Fatalf("done=%v err=%v", done, err)
	}

	if options.Response != "deadbeefdeadbeefdeadbeefdeadbeef" {
		t.Errorf("位置参数未归入 --response: %q", options.Response)
	}
}

// TestEnsureCrackMode 缺必需开关时必须立刻报错。
func TestEnsureCrackMode(t *testing.T) {
	if err := EnsureCrackMode(CrackOptions{Mode: CrackModeDigest}); err == nil {
		t.Error("digest 缺挑战来源应报错")
	}

	if err := EnsureCrackMode(CrackOptions{
		Mode:    CrackModeWSSE,
		Nonce:   "bm9uY2U=",
		Created: "2026-01-02T03:04:05Z",
		Digest:  "ZGlnZXN0",
	}); err != nil {
		t.Errorf("wsse 字段齐全不应报错: %v", err)
	}

	if err := EnsureCrackMode(CrackOptions{
		Mode:    CrackModeWSSE,
		Nonce:   "bm9uY2U=",
		Created: "2026-01-02T03:04:05Z",
	}); err == nil {
		t.Error("wsse 缺 digest 应报错")
	}
}

// TestDeriveTargetSecretsDeterministic 目标推导必须确定且包含
// 主机名标签与厂商变形这两类现场高频候选。
func TestDeriveTargetSecretsDeterministic(t *testing.T) {
	first := DeriveTargetSecrets("cam-301", "Hikvision")
	second := DeriveTargetSecrets("cam-301", "Hikvision")

	if len(first) == 0 {
		t.Fatal("推导结果不应为空")
	}

	if strings.Join(first, ",") != strings.Join(second, ",") {
		t.Error("同输入两次推导不一致，字典无法 diff")
	}

	joined := strings.ToLower(strings.Join(first, ","))

	for _, want := range []string{"cam", "301", "hikvision", "hikvision123"} {
		if !strings.Contains(joined, want) {
			t.Errorf("推导结果缺少候选 %q: %v", want, first)
		}
	}
}

// TestDeriveTargetSecretsIPLiteral IP 字面量没有推导价值，
// 不应把整段地址拆成候选污染字典。
func TestDeriveTargetSecretsIPLiteral(t *testing.T) {
	derived := DeriveTargetSecrets("192.168.1.10", "")

	for _, candidate := range derived {
		if strings.Contains(candidate, "192.168") {
			t.Errorf("IP 字面量不应产生候选: %q", candidate)
		}
	}
}

// TestCrackModesRegistered 三个模式必须都在注册表里，
// 否则命令入口会直接落到「未知模式」。
func TestCrackModesRegistered(t *testing.T) {
	for _, mode := range []string{CrackModeDigest, CrackModeWSSE, CrackModeWordlist} {
		if !CrackModes[mode] {
			t.Errorf("模式 %q 未注册", mode)
		}
	}
}
