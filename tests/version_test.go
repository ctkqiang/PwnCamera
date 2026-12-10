package tests

import "testing"

import . "github.com/ctkqiang/pwncamera/internal/version"

func TestParse(t *testing.T) {
	cases := []struct {
		input               string
		major, minor, patch int
		ok                  bool
	}{
		{"v0.2.0", 0, 2, 0, true},
		{"0.2.0", 0, 2, 0, true},
		{"v1.10.3", 1, 10, 3, true},
		{"v0.2.1-0.20261130120000-abcdef123456", 0, 2, 1, true},
		{"v0.1.0-3-g1a2b3c4-dirty", 0, 1, 0, true},
		{"dev", 0, 0, 0, false},
		{"", 0, 0, 0, false},
		{"(devel)", 0, 0, 0, false},
	}

	for _, testCase := range cases {
		major, minor, patch, ok := Parse(testCase.input)

		if ok != testCase.ok {
			t.Errorf("Parse(%q) ok = %v，期望 %v", testCase.input, ok, testCase.ok)
			continue
		}

		if !ok {
			continue
		}

		if major != testCase.major || minor != testCase.minor || patch != testCase.patch {
			t.Errorf("Parse(%q) = %d.%d.%d，期望 %d.%d.%d",
				testCase.input, major, minor, patch, testCase.major, testCase.minor, testCase.patch)
		}
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		left, right string
		want        int
	}{
		{"v0.2.0", "v0.2.0", 0},
		{"v0.2.1", "v0.2.0", 1},
		{"v0.2.0", "v0.2.1", -1},
		{"v1.0.0", "v0.99.99", 1},
		{"v0.1.0-3-gabc-dirty", "v0.1.0", 0}, // 构建后缀不参与比较
		{"v0.2.0", "dev", 1},                 // dev 视为 0.0.0
		{"dev", "v0.0.1", -1},
	}

	for _, testCase := range cases {
		if got := Compare(testCase.left, testCase.right); got != testCase.want {
			t.Errorf("Compare(%q, %q) = %d，期望 %d",
				testCase.left, testCase.right, got, testCase.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"v0.2.0":                               "v0.2.0",
		"0.2.0":                                "v0.2.0",
		"v0.2.1-0.20261130120000-abcdef123456": "v0.2.1",
		"v0.1.0-3-g1a2b3c4-dirty":              "v0.1.0",
		"dev":                                  "dev",
		"":                                     "dev",
	}

	for input, want := range cases {
		if got := Normalize(input); got != want {
			t.Errorf("Normalize(%q) = %q，期望 %q", input, got, want)
		}
	}
}

func TestIsDevAndPseudoAndDirty(t *testing.T) {
	if !IsDev("dev") || !IsDev("") || !IsDev("(devel)") {
		t.Error("dev 判定错误")
	}

	if IsDev("v0.2.0") || IsDev("v0.2.0-3-gabc") {
		t.Error("正式版本不应被判为 dev")
	}

	if !IsPseudo("v0.2.1-0.20261130120000-abcdef") {
		t.Error("伪版本判定错误")
	}

	if IsPseudo("v0.2.0") || IsPseudo("v0.2.0-3-gabc") {
		t.Error("非伪版本不应命中")
	}

	if !IsDirty("v0.1.0-3-gabc-dirty") || IsDirty("v0.1.0") {
		t.Error("dirty 判定错误")
	}
}
