package main

import "testing"

func TestTranslationKeyParity(t *testing.T) {
	english := translations[langEnglish]
	chinese := translations[langChinese]

	for key := range english {
		if _, exists := chinese[key]; !exists {
			t.Errorf("中文缺少文案 key: %s", key)
		}
	}

	for key := range chinese {
		if _, exists := english[key]; !exists {
			t.Errorf("英文缺少文案 key: %s", key)
		}
	}
}

func TestTranslationValuesNonEmpty(t *testing.T) {
	for language, table := range translations {
		for key, value := range table {
			if value == "" {
				t.Errorf("%s 的文案 %q 为空", language, key)
			}
		}
	}
}

func TestResolveLanguage(t *testing.T) {
	cases := []struct {
		preference string
		system     string
		want       string
	}{
		{langSystem, "zh-Hans-CN", langChinese},
		{langSystem, "en-US", langEnglish},
		{langSystem, "", langEnglish},
		{langEnglish, "zh-CN", langEnglish},
		{langChinese, "en-US", langChinese},
	}

	for _, testCase := range cases {
		if got := resolveLanguage(testCase.preference, testCase.system); got != testCase.want {
			t.Errorf("resolveLanguage(%q,%q) = %q，期望 %q",
				testCase.preference, testCase.system, got, testCase.want)
		}
	}
}

func TestTranslateFallsBackToEnglish(t *testing.T) {
	if got := translate(langChinese, "common.ok"); got != "确定" {
		t.Errorf("中文 common.ok = %q", got)
	}

	if got := translate("unknown", "tab.discover"); got != "Discover" {
		t.Errorf("未知语言应回退英文，得到 %q", got)
	}

	if got := translate(langEnglish, "missing.key"); got != "missing.key" {
		t.Errorf("缺失 key 应原样返回，得到 %q", got)
	}
}

func TestPreferenceLabelMapping(t *testing.T) {
	for _, language := range []string{langEnglish, langChinese} {
		for preference, key := range map[string]string{
			themeSystem: "theme.system",
			themeLight:  "theme.light",
			themeDark:   "theme.dark",
		} {
			if got := preferenceFromThemeLabel(translate(language, key)); got != preference {
				t.Errorf("%s: theme 映射 %q -> %q", language, key, got)
			}
		}

		for preference, key := range map[string]string{
			langSystem:  "language.system",
			langEnglish: "language.english",
			langChinese: "language.chinese",
		} {
			if got := preferenceFromLanguageLabel(translate(language, key)); got != preference {
				t.Errorf("%s: language 映射 %q -> %q", language, key, got)
			}
		}
	}
}
