// cve.go 负责加载内建 CVE 知识库，并基于「厂商 + 型号 + 固件版本 + 横幅」做被动匹配。
//
// 严格区分「已确认」与「潜在匹配」：
//   - 当成功解析到设备固件版本，且版本号落在 [affected_min, affected_max] 区间内 → 「已确认」；
//   - 当解析到固件版本且已高于 affected_max（已打补丁） → 跳过，绝不误报；
//   - 当设备未暴露固件版本，仅命中厂商/型号指纹 → 「潜在匹配」，提示人工核实版本。
package storage

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/ctkqiang/pwncamera/internal/data"
	"github.com/ctkqiang/pwncamera/internal/model"
)

var cveBundle struct {
	once       sync.Once
	advisories []model.CveAdvisory
	err        error
}

// LoadCveAdvisories 解析编进二进制的 CVE 被动匹配知识库。
func LoadCveAdvisories() ([]model.CveAdvisory, error) {
	cveBundle.once.Do(func() {
		var raw struct {
			Advisories []model.CveAdvisory `yaml:"advisories"`
		}

		if err := yaml.Unmarshal(data.CveAdvisoriesYAML, &raw); err != nil {
			cveBundle.err = err
			return
		}

		advisories := make([]model.CveAdvisory, 0, len(raw.Advisories))
		for _, item := range raw.Advisories {
			if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.Vendor) == "" {
				continue
			}

			advisories = append(advisories, item)
		}

		cveBundle.advisories = advisories
	})

	return cveBundle.advisories, cveBundle.err
}

// MatchCveAdvisories 根据目标画像被动匹配已知高危 CVE。
func MatchCveAdvisories(manufacturer, deviceModel, firmware, banner string) []model.CveMatch {
	advisories, err := LoadCveAdvisories()
	if err != nil || len(advisories) == 0 {
		return nil
	}

	haystack := strings.ToLower(strings.Join([]string{manufacturer, deviceModel, banner}, " "))
	if strings.TrimSpace(haystack) == "" {
		return nil
	}

	parsedVersion, hasVersion := ParseFirmwareVersion(firmware)
	matches := make([]model.CveMatch, 0, 4)

	for _, advisory := range advisories {
		matchedAlias := matchAdvisoryVendor(advisory, manufacturer, haystack)
		if matchedAlias == "" {
			continue
		}

		if !matchAdvisoryModel(advisory, deviceModel, haystack) {
			continue
		}

		confidence := "潜在匹配"
		reason := fmt.Sprintf("厂商指纹命中 %s（固件版本未知，需人工核实：%s）", advisory.Vendor, advisory.VersionNote)

		if hasVersion && (advisory.AffectedMin != "" || advisory.AffectedMax != "") {
			inRange, ok := versionInRange(parsedVersion, advisory.AffectedMin, advisory.AffectedMax)
			if ok {
				if !inRange {
					// 固件版本已明确在受影响区间之外（例如已升级修复版），不误报。
					continue
				}

				confidence = "已确认"
				reason = fmt.Sprintf("固件版本 %s 落在受影响区间 [%s, %s]",
					strings.TrimSpace(firmware),
					emptyDash(advisory.AffectedMin),
					emptyDash(advisory.AffectedMax))
			}
		}

		matches = append(matches, model.CveMatch{
			Advisory:   advisory,
			Confidence: confidence,
			Reason:     reason,
		})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Confidence != matches[j].Confidence {
			return matches[i].Confidence == "已确认"
		}

		rankI := model.SeverityRank(matches[i].Advisory.Severity)
		rankJ := model.SeverityRank(matches[j].Advisory.Severity)
		if rankI != rankJ {
			return rankI > rankJ
		}

		if matches[i].Advisory.CVSS != matches[j].Advisory.CVSS {
			return matches[i].Advisory.CVSS > matches[j].Advisory.CVSS
		}

		return matches[i].Advisory.ID < matches[j].Advisory.ID
	})

	return matches
}

func matchAdvisoryVendor(advisory model.CveAdvisory, manufacturer string, haystack string) string {
	trimmedMfg := strings.TrimSpace(manufacturer)
	candidates := append([]string{advisory.Vendor}, advisory.VendorAliases...)

	// 已知明确厂商时优先在厂商字段内匹配，避免型号字符串误撞其他厂商别名。
	if trimmedMfg != "" {
		normMfg := normalizeVendorName(trimmedMfg)
		lowerMfg := strings.ToLower(trimmedMfg)

		for _, candidate := range candidates {
			needle := strings.ToLower(strings.TrimSpace(candidate))
			if needle == "" {
				continue
			}

			if normMfg != "" && normMfg == normalizeVendorName(candidate) {
				return candidate
			}
			if strings.Contains(lowerMfg, needle) {
				return candidate
			}
		}

		return ""
	}

	for _, candidate := range candidates {
		needle := strings.ToLower(strings.TrimSpace(candidate))
		if needle == "" {
			continue
		}

		if strings.Contains(haystack, needle) {
			return candidate
		}
	}

	return ""
}

func matchAdvisoryModel(advisory model.CveAdvisory, deviceModel string, haystack string) bool {
	if len(advisory.Models) == 0 {
		return true
	}

	for _, pattern := range advisory.Models {
		trimmed := strings.ToLower(strings.TrimSpace(pattern))
		if trimmed == "" || trimmed == "*" {
			return true
		}

		if strings.Contains(strings.ToLower(deviceModel), trimmed) || strings.Contains(haystack, trimmed) {
			return true
		}
	}

	return false
}

var firmwareVersionPattern = regexp.MustCompile(`(?i)(?:v|ver\.?\s*)?(\d+(?:\.\d+){1,3})`)

// ParseFirmwareVersion 从真实摄像头固件字符串中提取主数值版本段。
// 例如："V5.4.5 build 170123" → [5, 4, 5]；"2.800.0000000.16.R" → [2, 800, 0, 16]。
func ParseFirmwareVersion(raw string) ([]int, bool) {
	match := firmwareVersionPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if len(match) < 2 {
		return nil, false
	}

	parts := strings.Split(match[1], ".")
	numbers := make([]int, 0, len(parts))

	for _, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil {
			return nil, false
		}

		numbers = append(numbers, value)
	}

	return numbers, len(numbers) > 0
}

func compareVersions(left []int, right []int) int {
	maxLen := len(left)
	if len(right) > maxLen {
		maxLen = len(right)
	}

	for index := 0; index < maxLen; index++ {
		l := 0
		if index < len(left) {
			l = left[index]
		}
		r := 0
		if index < len(right) {
			r = right[index]
		}

		if l < r {
			return -1
		}
		if l > r {
			return 1
		}
	}

	return 0
}

func versionInRange(current []int, minSpec string, maxSpec string) (bool, bool) {
	checked := false

	if strings.TrimSpace(minSpec) != "" {
		minVer, ok := ParseFirmwareVersion(minSpec)
		if !ok {
			return false, false
		}

		checked = true
		if compareVersions(current, minVer) < 0 {
			return false, true
		}
	}

	if strings.TrimSpace(maxSpec) != "" {
		maxVer, ok := ParseFirmwareVersion(maxSpec)
		if !ok {
			return false, false
		}

		checked = true
		if compareVersions(current, maxVer) > 0 {
			return false, true
		}
	}

	return true, checked
}

func emptyDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}

	return value
}
