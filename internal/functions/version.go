// version.go 实现 `pwncamera version`。
//
// 输出三组信息：
//   - 版本与来源：发布包 / go install / 本地构建，命中哪个才能判断该怎么升级；
//   - 构建元数据：提交号与提交时间（来自 debug.BuildInfo 的 vcs.* 设置）；
//   - 环境：平台、Go 版本、数据目录。
//
// `--json` 给脚本用：字段稳定，不随展示文案变化。
package functions

import (
	"encoding/json"
	"fmt"
	"runtime"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/storage"
	"github.com/ctkqiang/pwncamera/internal/utilities"
	"github.com/ctkqiang/pwncamera/internal/version"
)

const versionUsage = `用法: pwncamera version [--json]

输出当前版本、构建来源、提交号、平台与数据目录。

选项
  --json                           以 JSON 输出（字段稳定，适合脚本）

示例:
  $ pwncamera version
  $ pwncamera version --json
  $ pwncamera --version`

// upgradeHint 按安装方式给出升级命令：
// go install 装出来的二进制，继续用 go install 升级最自然。
func upgradeHint() string {
	if installedViaGo() {
		return constants.TOOL_NAME + " update --via-go（或 go install " + constants.MODULE_PATH + "@latest）"
	}

	return constants.TOOL_NAME + " update"
}

// versionReport 是 --json 的输出结构。
type versionReport struct {
	Version      string `json:"version"`
	Organization string `json:"organization"`
	Source       string `json:"source"`
	Commit       string `json:"commit,omitempty"`
	BuildTime    string `json:"build_time,omitempty"`
	Platform     string `json:"platform"`
	Go           string `json:"go"`
	Repo         string `json:"repo"`
	DataDir      string `json:"data_dir"`
}

// Version 输出构建信息。
func Version(arguments []string) error {
	jsonOutput := false

	for _, argument := range arguments {
		switch argument {
		case "-h", "--help":
			printUsage(versionUsage)
			return nil
		case "--json":
			jsonOutput = true
		default:
			return fmt.Errorf("未知参数: %s（用 --json 输出 JSON）", argument)
		}
	}

	report := versionReport{
		Version:      displayVersion(),
		Organization: organizationName,
		Source:       version.Source(constants.BuildVersion),
		Commit:       version.Commit(),
		BuildTime:    version.BuildTime(),
		Platform:     runtime.GOOS + "/" + runtime.GOARCH,
		Go:           runtime.Version(),
		Repo:         constants.REPO,
		DataDir:      storage.Runtime().Root,
	}

	if jsonOutput {
		encoded, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}

		utilities.Println(string(encoded))

		return nil
	}

	pairs := []utilities.KeyValue{
		{Key: "版本", Value: report.Version},
		{Key: "组织", Value: report.Organization},
		{Key: "来源", Value: report.Source},
	}

	if report.Commit != "" {
		commit := report.Commit
		if version.IsDirty(constants.EffectiveVersion()) {
			commit += "（有未提交改动）"
		}

		pairs = append(pairs, utilities.KeyValue{Key: "提交", Value: commit})
	}

	if report.BuildTime != "" {
		pairs = append(pairs, utilities.KeyValue{Key: "提交时间", Value: report.BuildTime})
	}

	pairs = append(pairs,
		utilities.KeyValue{Key: "平台", Value: report.Platform},
		utilities.KeyValue{Key: "Go", Value: report.Go},
		utilities.KeyValue{Key: "仓库", Value: report.Repo},
		utilities.KeyValue{Key: "数据目录", Value: report.DataDir},
		utilities.KeyValue{Key: "升级", Value: upgradeHint()},
	)

	utilities.KeyValues(pairs)

	return nil
}
