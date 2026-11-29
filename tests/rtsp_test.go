package tests

import (
	"testing"

	"github.com/ctkqiang/pwncamera/internal/network/rtsp"
)

func TestParseURL(t *testing.T) {
	cases := []struct {
		raw      string
		host     string
		port     int
		path     string
		username string
		password string
	}{
		{
			raw:  "rtsp://192.168.1.10:554/Streaming/Channels/101",
			host: "192.168.1.10", port: 554, path: "/Streaming/Channels/101",
		},
		{
			raw:  "rtsp://admin:admin@192.168.1.10:8554/cam/realmonitor?channel=1&subtype=0",
			host: "192.168.1.10", port: 8554, path: "/cam/realmonitor?channel=1&subtype=0",
			username: "admin", password: "admin",
		},
		{
			// 缺省端口应回落 554。
			raw:  "rtsp://admin:@192.168.1.10/live",
			host: "192.168.1.10", port: 554, path: "/live",
			username: "admin", password: "",
		},
		{
			// 无 userinfo 且无路径。
			raw:  "rtsp://1.2.3.4",
			host: "1.2.3.4", port: 554, path: "/",
		},
		{
			// 口令里含 @：应取最后一个 @ 作分隔符。
			raw:  "rtsp://user:p@ss@1.2.3.4:554/live",
			host: "1.2.3.4", port: 554, path: "/live",
			username: "user", password: "p@ss",
		},
	}

	for _, testCase := range cases {
		parts := rtsp.ParseURL(testCase.raw)

		if parts.Host != testCase.host {
			t.Errorf("%s: host = %q，期望 %q", testCase.raw, parts.Host, testCase.host)
		}
		if parts.Port != testCase.port {
			t.Errorf("%s: port = %d，期望 %d", testCase.raw, parts.Port, testCase.port)
		}
		if parts.Path != testCase.path {
			t.Errorf("%s: path = %q，期望 %q", testCase.raw, parts.Path, testCase.path)
		}
		if parts.Username != testCase.username {
			t.Errorf("%s: username = %q，期望 %q", testCase.raw, parts.Username, testCase.username)
		}
		if parts.Password != testCase.password {
			t.Errorf("%s: password = %q，期望 %q", testCase.raw, parts.Password, testCase.password)
		}
	}
}

func TestBuildURL(t *testing.T) {
	// 空凭据 = 匿名，不应出现 userinfo。
	anonymous := rtsp.BuildURL("1.2.3.4", 554, "/live", "", "")
	if anonymous != "rtsp://1.2.3.4:554/live" {
		t.Errorf("匿名 URL 错误: %s", anonymous)
	}

	// 只有用户名（口令为空）也要写 userinfo，形如 user:@host。
	usernameOnly := rtsp.BuildURL("1.2.3.4", 554, "/live", "admin", "")
	if usernameOnly != "rtsp://admin:@1.2.3.4:554/live" {
		t.Errorf("用户名 URL 错误: %s", usernameOnly)
	}

	full := rtsp.BuildURL("1.2.3.4", 8554, "live", "admin", "pass")
	if full != "rtsp://admin:pass@1.2.3.4:8554/live" {
		t.Errorf("完整 URL 错误: %s", full)
	}

	// port 为 0 时回落 554。
	fallback := rtsp.BuildURL("1.2.3.4", 0, "/", "", "")
	if fallback != "rtsp://1.2.3.4:554/" {
		t.Errorf("端口回落错误: %s", fallback)
	}
}

func TestParseWWWAuthenticate(t *testing.T) {
	scheme, params := rtsp.ParseWWWAuthenticate(`Digest realm="IP Camera", nonce="abc123", qop="auth", opaque="xyz"`)

	if scheme != "digest" {
		t.Errorf("scheme = %q，期望 digest", scheme)
	}

	expected := map[string]string{
		"realm":  "IP Camera",
		"nonce":  "abc123",
		"qop":    "auth",
		"opaque": "xyz",
	}

	for key, want := range expected {
		if params[key] != want {
			t.Errorf("参数 %s = %q，期望 %q", key, params[key], want)
		}
	}

	// Basic 无参数。
	scheme, _ = rtsp.ParseWWWAuthenticate("Basic realm=\"cam\"")
	if scheme != "basic" {
		t.Errorf("scheme = %q，期望 basic", scheme)
	}

	// 空头返回空 scheme。
	scheme, params = rtsp.ParseWWWAuthenticate("")
	if scheme != "" || len(params) != 0 {
		t.Errorf("空头应返回空值，得到 %q / %#v", scheme, params)
	}
}

func TestDigestAuthorization(t *testing.T) {
	// RFC 2617 的示例向量（无 qop 分支）：
	//   user=Mufasa, realm=testrealm@host.com,
	//   nonce=dcd98b7102dd2f0e8b11d0f600bfb0c093,
	//   password=Circle Of Life, method=GET, uri=/dir/index.html
	//   HA1=939e7578ed9e3c518a452acee763bce9
	//   HA2=39aff3a2bab6126f332b942af96d3366
	//   response=670fd8c2df070c60b045671b8b24ff02
	// 注：RFC 正文给出的 6629fae4... 是 qop=auth 且固定 cnonce 的结果，
	// 本实现的 cnonce 随机，因此不能用于断言。
	params := map[string]string{
		"realm": "testrealm@host.com",
		"nonce": "dcd98b7102dd2f0e8b11d0f600bfb0c093",
	}

	header := rtsp.DigestAuthorization("Mufasa", "Circle Of Life", "GET", "/dir/index.html", params)

	if header == "" {
		t.Fatal("应生成 Digest 认证头")
	}

	if !contains(header, `response="670fd8c2df070c60b045671b8b24ff02"`) {
		t.Errorf("Digest response 与 RFC 向量不符: %s", header)
	}

	// qop=auth 分支：cnonce 随机，改为断言结构完整。
	qopParams := map[string]string{
		"realm": "cam",
		"nonce": "abc",
		"qop":   "auth",
	}

	qopHeader := rtsp.DigestAuthorization("admin", "admin", "DESCRIBE", "/live", qopParams)
	for _, fragment := range []string{`qop="auth"`, "nc=00000001", `cnonce="`, `response="`, `uri="/live"`} {
		if !contains(qopHeader, fragment) {
			t.Errorf("qop 认证头缺少 %q: %s", fragment, qopHeader)
		}
	}

	// 缺 nonce 时无法计算，应返回空串。
	if header := rtsp.DigestAuthorization("user", "pass", "DESCRIBE", "/live", map[string]string{"realm": "x"}); header != "" {
		t.Errorf("缺 nonce 应返回空串，得到 %s", header)
	}

	// 非 MD5 算法直接放弃。
	unsupported := map[string]string{
		"realm": "x", "nonce": "y", "algorithm": "SHA-256",
	}
	if header := rtsp.DigestAuthorization("user", "pass", "DESCRIBE", "/live", unsupported); header != "" {
		t.Errorf("SHA-256 应返回空串，得到 %s", header)
	}

	// qop 非 auth（如 auth-int）同样放弃。
	authInt := map[string]string{
		"realm": "x", "nonce": "y", "qop": "auth-int",
	}
	if header := rtsp.DigestAuthorization("user", "pass", "DESCRIBE", "/live", authInt); header != "" {
		t.Errorf("auth-int 应返回空串，得到 %s", header)
	}
}

func TestBasicAuthorization(t *testing.T) {
	// admin:admin -> YWRtaW46YWRtaW4=
	header := rtsp.BasicAuthorization("admin", "admin")
	if header != "Basic YWRtaW46YWRtaW4=" {
		t.Errorf("Basic 认证头错误: %s", header)
	}
}

func TestPort(t *testing.T) {
	if port := rtsp.Port("rtsp://1.2.3.4:8554/live"); port != 8554 {
		t.Errorf("端口 = %d，期望 8554", port)
	}

	if port := rtsp.Port("rtsp://1.2.3.4/live"); port != 554 {
		t.Errorf("缺省端口 = %d，期望 554", port)
	}
}

// contains 是本地 strings.Contains 的替身：该测试只做子串判断，
// 避免为了单次调用引入 strings 依赖符号（与 rtsp 包的风格一致）。
func contains(haystack string, needle string) bool {
	if len(needle) > len(haystack) {
		return false
	}

	for index := 0; index+len(needle) <= len(haystack); index++ {
		if haystack[index:index+len(needle)] == needle {
			return true
		}
	}

	return false
}
