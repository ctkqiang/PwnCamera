// diff_cmd.go 实现 `pwncamera diff <基线.json> <复测.json>`：整改复测对比。
//
// 自动识别两种 JSON 报告格式：
//  1. 安全态势报告（含 findings[]）：输出「已修复 / 仍存在 / 新增风险」对比；
//  2. 局域网狩猎报告（含 services[]）：输出「已收敛 / 持续暴露 / 新增服务」对比。
//
// 纯 Go 本地只读计算，零网络请求、零外部依赖，完整兼容 Termux 与 CI 脚本。
package functions

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/ctkqiang/pwncamera/internal/utilities"
)

const maxDiffFileSize = 16 << 20

// DiffFindingItem 是态势报告对比中的单条风险项。
type DiffFindingItem struct {
	ID       string `json:"id"`
	Category string `json:"category,omitempty"`
	Severity string `json:"severity,omitempty"`
	Title    string `json:"title,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// DiffServiceItem 是狩猎报告对比中的单条服务暴露项。
type DiffServiceItem struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Protocol string   `json:"protocol,omitempty"`
	Kinds    []string `json:"kinds,omitempty"`
	App      string   `json:"app,omitempty"`
}

// DiffReport 是 `pwncamera diff --json` 的结构化对比结果。
type DiffReport struct {
	Mode               string            `json:"mode"` // audit / hunt
	BaselineFile       string            `json:"baseline_file"`
	CurrentFile        string            `json:"current_file"`
	BaselineTarget     string            `json:"baseline_target,omitempty"`
	CurrentTarget      string            `json:"current_target,omitempty"`
	FixedFindings      []DiffFindingItem `json:"fixed_findings,omitempty"`
	PersistentFindings []DiffFindingItem `json:"persistent_findings,omitempty"`
	NewFindings        []DiffFindingItem `json:"new_findings,omitempty"`
	RemovedServices    []DiffServiceItem `json:"removed_services,omitempty"`
	PersistentServices []DiffServiceItem `json:"persistent_services,omitempty"`
	NewServices        []DiffServiceItem `json:"new_services,omitempty"`
	Verdict            string            `json:"verdict"`
}

type genericReportDoc struct {
	Target   string            `json:"target"`
	Findings []DiffFindingItem `json:"findings"`
	Services []DiffServiceItem `json:"services"`
}

// Diff 是 `pwncamera diff` 子命令入口。
func Diff(arguments []string) error {
	flagSet := NewFlagSet("diff")
	jsonOut := flagSet.Bool("json", false, "以 JSON 输出对比结果")
	failOnNew := flagSet.Bool("fail-on-regression", false, "存在新增风险或新增暴露面时返回非零退出码")

	flags, positional := SplitArguments(arguments, nil)
	done, err := ParseFlagSet(flagSet, flags, diffUsage)
	if done {
		return err
	}
	if err != nil {
		return err
	}

	if len(positional) != 2 {
		return errors.New("用法: pwncamera diff <基线.json> <复测.json> [--json] [--fail-on-regression]")
	}

	report, err := CompareReportFiles(positional[0], positional[1])
	if err != nil {
		return err
	}

	if *jsonOut {
		encoded, marshalErr := json.MarshalIndent(report, "", "  ")
		if marshalErr != nil {
			return marshalErr
		}
		utilities.Println(string(encoded))
	} else {
		printDiffReport(report)
	}

	if *failOnNew && (len(report.NewFindings) > 0 || len(report.NewServices) > 0) {
		return errors.New("复测存在新增风险或新增暴露服务（--fail-on-regression）")
	}

	return nil
}

// CompareReportFiles 读取并对比两份 JSON 报告文件。
func CompareReportFiles(baselinePath string, currentPath string) (DiffReport, error) {
	baseRaw, err := readBoundedJSONFile(baselinePath)
	if err != nil {
		return DiffReport{}, fmt.Errorf("读取基线文件失败: %w", err)
	}

	currRaw, err := readBoundedJSONFile(currentPath)
	if err != nil {
		return DiffReport{}, fmt.Errorf("读取复测文件失败: %w", err)
	}

	report, err := CompareReports(baseRaw, currRaw)
	if err != nil {
		return DiffReport{}, err
	}

	report.BaselineFile = baselinePath
	report.CurrentFile = currentPath
	return report, nil
}

// CompareReports 对比两份 JSON 报告字节流，自动判定 audit / hunt 模式。
func CompareReports(baselineJSON []byte, currentJSON []byte) (DiffReport, error) {
	var baseMap map[string]json.RawMessage
	if err := json.Unmarshal(baselineJSON, &baseMap); err != nil {
		return DiffReport{}, fmt.Errorf("基线文件不是合法 JSON: %w", err)
	}

	var currMap map[string]json.RawMessage
	if err := json.Unmarshal(currentJSON, &currMap); err != nil {
		return DiffReport{}, fmt.Errorf("复测文件不是合法 JSON: %w", err)
	}

	var baseDoc genericReportDoc
	if err := json.Unmarshal(baselineJSON, &baseDoc); err != nil {
		return DiffReport{}, fmt.Errorf("解析基线报告失败: %w", err)
	}

	var currDoc genericReportDoc
	if err := json.Unmarshal(currentJSON, &currDoc); err != nil {
		return DiffReport{}, fmt.Errorf("解析复测报告失败: %w", err)
	}

	_, baseHasFindings := baseMap["findings"]
	_, currHasFindings := currMap["findings"]
	if baseHasFindings && currHasFindings {
		return diffAuditReports(baseDoc, currDoc), nil
	}

	_, baseHasServices := baseMap["services"]
	_, currHasServices := currMap["services"]
	if baseHasServices && currHasServices {
		return diffHuntReports(baseDoc, currDoc), nil
	}

	return DiffReport{}, errors.New("无法识别或两份报告类型不一致（需同为 audit --json 或同为 hunt --json 产物）")
}

func diffAuditReports(base genericReportDoc, curr genericReportDoc) DiffReport {
	baseByKey := make(map[string]DiffFindingItem, len(base.Findings))
	for _, item := range base.Findings {
		baseByKey[findingDiffKey(item)] = item
	}

	currByKey := make(map[string]DiffFindingItem, len(curr.Findings))
	for _, item := range curr.Findings {
		currByKey[findingDiffKey(item)] = item
	}

	fixed := make([]DiffFindingItem, 0)
	persistent := make([]DiffFindingItem, 0)
	added := make([]DiffFindingItem, 0)

	for key, item := range baseByKey {
		if _, exists := currByKey[key]; exists {
			persistent = append(persistent, item)
		} else {
			fixed = append(fixed, item)
		}
	}

	for key, item := range currByKey {
		if _, exists := baseByKey[key]; !exists {
			added = append(added, item)
		}
	}

	sortFindings(fixed)
	sortFindings(persistent)
	sortFindings(added)

	verdict := "无变化"
	switch {
	case len(added) > 0:
		verdict = fmt.Sprintf("存在回归：新增 %d 项风险（已修复 %d 项，仍存在 %d 项）", len(added), len(fixed), len(persistent))
	case len(fixed) > 0 && len(persistent) == 0:
		verdict = fmt.Sprintf("整改完成：全部 %d 项历史风险已修复", len(fixed))
	case len(fixed) > 0:
		verdict = fmt.Sprintf("部分改善：已修复 %d 项，仍有 %d 项待整改", len(fixed), len(persistent))
	case len(persistent) > 0:
		verdict = fmt.Sprintf("尚未改善：全部 %d 项历史风险仍存在", len(persistent))
	default:
		verdict = "基线与复测均未发现风险"
	}

	return DiffReport{
		Mode:               "audit",
		BaselineTarget:     base.Target,
		CurrentTarget:      curr.Target,
		FixedFindings:      fixed,
		PersistentFindings: persistent,
		NewFindings:        added,
		Verdict:            verdict,
	}
}

func diffHuntReports(base genericReportDoc, curr genericReportDoc) DiffReport {
	baseByKey := make(map[string]DiffServiceItem, len(base.Services))
	for _, item := range base.Services {
		baseByKey[serviceDiffKey(item)] = item
	}

	currByKey := make(map[string]DiffServiceItem, len(curr.Services))
	for _, item := range curr.Services {
		currByKey[serviceDiffKey(item)] = item
	}

	removed := make([]DiffServiceItem, 0)
	persistent := make([]DiffServiceItem, 0)
	added := make([]DiffServiceItem, 0)

	for key, item := range baseByKey {
		if _, exists := currByKey[key]; exists {
			persistent = append(persistent, item)
		} else {
			removed = append(removed, item)
		}
	}

	for key, item := range currByKey {
		if _, exists := baseByKey[key]; !exists {
			added = append(added, item)
		}
	}

	sortServices(removed)
	sortServices(persistent)
	sortServices(added)

	verdict := "网段暴露面无变化"
	switch {
	case len(added) > 0:
		verdict = fmt.Sprintf("暴露面扩大：新增 %d 个服务（已收敛 %d 个，持续暴露 %d 个）", len(added), len(removed), len(persistent))
	case len(removed) > 0 && len(persistent) == 0:
		verdict = fmt.Sprintf("全部收敛：原有 %d 个暴露服务均已下线或隔离", len(removed))
	case len(removed) > 0:
		verdict = fmt.Sprintf("部分收敛：已下线 %d 个，持续暴露 %d 个", len(removed), len(persistent))
	}

	return DiffReport{
		Mode:               "hunt",
		BaselineTarget:     base.Target,
		CurrentTarget:      curr.Target,
		RemovedServices:    removed,
		PersistentServices: persistent,
		NewServices:        added,
		Verdict:            verdict,
	}
}

func printDiffReport(report DiffReport) {
	utilities.Heading("整改复测对比", report.Mode)

	pairs := []utilities.KeyValue{
		{Key: "对比模式", Value: diffModeLabel(report.Mode)},
		{Key: "基线文件", Value: report.BaselineFile},
		{Key: "复测文件", Value: report.CurrentFile},
		{Key: "复测结论", Value: report.Verdict},
	}

	if report.Mode == "audit" {
		pairs = append(pairs, utilities.KeyValue{
			Key:   "变更统计",
			Value: fmt.Sprintf("已修复 %d · 仍存在 %d · 新增风险 %d", len(report.FixedFindings), len(report.PersistentFindings), len(report.NewFindings)),
		})
	} else {
		pairs = append(pairs, utilities.KeyValue{
			Key:   "变更统计",
			Value: fmt.Sprintf("已收敛 %d · 持续暴露 %d · 新增服务 %d", len(report.RemovedServices), len(report.PersistentServices), len(report.NewServices)),
		})
	}

	utilities.Block(pairs, 2)

	if report.Mode == "audit" {
		printFindingDiffSection("已修复风险", report.FixedFindings)
		printFindingDiffSection("新增风险（回归）", report.NewFindings)
		printFindingDiffSection("仍存在风险", report.PersistentFindings)
		return
	}

	printServiceDiffSection("已收敛服务", report.RemovedServices)
	printServiceDiffSection("新增暴露服务", report.NewServices)
	printServiceDiffSection("持续暴露服务", report.PersistentServices)
}

func printFindingDiffSection(title string, items []DiffFindingItem) {
	if len(items) == 0 {
		return
	}

	rows := make([][]string, 0, len(items))
	for _, item := range items {
		rows = append(rows, []string{
			diffSeverityLabel(item.Severity),
			item.ID,
			item.Category,
			item.Title,
		})
	}

	utilities.Table(fmt.Sprintf("%s（%d）", title, len(items)), []string{"等级", "编号", "分类", "标题"}, rows)
}

func printServiceDiffSection(title string, items []DiffServiceItem) {
	if len(items) == 0 {
		return
	}

	rows := make([][]string, 0, len(items))
	for _, item := range items {
		rows = append(rows, []string{
			item.Host,
			fmt.Sprintf("%d", item.Port),
			strings.ToUpper(item.Protocol),
			strings.Join(item.Kinds, "/"),
			item.App,
		})
	}

	utilities.Table(fmt.Sprintf("%s（%d）", title, len(items)), []string{"主机", "端口", "协议", "类型", "识别"}, rows)
}

func readBoundedJSONFile(path string) ([]byte, error) {
	Info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if Info.IsDir() {
		return nil, errors.New("目标是目录而非 JSON 文件")
	}
	if Info.Size() > maxDiffFileSize {
		return nil, fmt.Errorf("文件过大（超过 %dMB 上限）", maxDiffFileSize/(1<<20))
	}

	return os.ReadFile(path)
}

func findingDiffKey(item DiffFindingItem) string {
	return strings.TrimSpace(item.ID) + "|" + strings.TrimSpace(item.Title)
}

func serviceDiffKey(item DiffServiceItem) string {
	return fmt.Sprintf("%s|%d|%s", strings.TrimSpace(item.Host), item.Port, strings.ToLower(strings.TrimSpace(item.Protocol)))
}

func sortFindings(items []DiffFindingItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].ID != items[j].ID {
			return items[i].ID < items[j].ID
		}
		return items[i].Title < items[j].Title
	})
}

func sortServices(items []DiffServiceItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Host != items[j].Host {
			return HostLess(items[i].Host, items[j].Host)
		}
		if items[i].Port != items[j].Port {
			return items[i].Port < items[j].Port
		}
		return items[i].Protocol < items[j].Protocol
	})
}

func diffModeLabel(mode string) string {
	if mode == "audit" {
		return "安全态势 / CVE 复测对比"
	}

	return "局域网狩猎暴露面对比"
}

func diffSeverityLabel(severity string) string {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "critical":
		return "严重"
	case "high":
		return "高危"
	case "medium":
		return "中危"
	case "low":
		return "低危"
	case "info":
		return "提示"
	default:
		if severity == "" {
			return "—"
		}
		return severity
	}
}
