package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ctkqiang/pwncamera/internal/functions"
)

func TestCompareAuditReports(t *testing.T) {
	before := []byte(`{
		"target": "192.168.1.10",
		"findings": [
			{"id": "AUTH-001", "category": "未认证暴露", "severity": "critical", "title": "ONVIF 匿名访问"},
			{"id": "AUTH-005", "category": "认证安全", "severity": "high", "title": "RTSP 弱口令"}
		]
	}`)

	after := []byte(`{
		"target": "192.168.1.10",
		"findings": [
			{"id": "AUTH-005", "category": "认证安全", "severity": "high", "title": "RTSP 弱口令"},
			{"id": "TRANSPORT-003", "category": "传输安全", "severity": "medium", "title": "弱 TLS 协议"}
		]
	}`)

	report, err := functions.CompareReports(before, after)
	if err != nil {
		t.Fatalf("对比失败: %v", err)
	}

	if report.Mode != "audit" {
		t.Fatalf("应识别为 audit 模式，实际 %q", report.Mode)
	}
	if len(report.FixedFindings) != 1 || report.FixedFindings[0].ID != "AUTH-001" {
		t.Errorf("已修复项异常: %+v", report.FixedFindings)
	}
	if len(report.PersistentFindings) != 1 || report.PersistentFindings[0].ID != "AUTH-005" {
		t.Errorf("仍存在项异常: %+v", report.PersistentFindings)
	}
	if len(report.NewFindings) != 1 || report.NewFindings[0].ID != "TRANSPORT-003" {
		t.Errorf("新增回归项异常: %+v", report.NewFindings)
	}
	if !strings.Contains(report.Verdict, "存在回归") {
		t.Errorf("复测结论异常: %q", report.Verdict)
	}
}

func TestCompareHuntReportsAndFailOnRegression(t *testing.T) {
	dir := t.TempDir()
	beforeFile := filepath.Join(dir, "before.json")
	afterFile := filepath.Join(dir, "after.json")

	before := `{"target":"192.168.1.0/24","services":[
		{"host":"192.168.1.10","port":554,"protocol":"rtsp","kinds":["rtsp"]},
		{"host":"192.168.1.20","port":8080,"protocol":"http","kinds":["mjpeg"]}
	]}`
	after := `{"target":"192.168.1.0/24","services":[
		{"host":"192.168.1.10","port":554,"protocol":"rtsp","kinds":["rtsp"]},
		{"host":"192.168.1.30","port":8000,"protocol":"onvif","kinds":["onvif"]}
	]}`

	if err := os.WriteFile(beforeFile, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(afterFile, []byte(after), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := functions.CompareReportFiles(beforeFile, afterFile)
	if err != nil {
		t.Fatalf("对比文件失败: %v", err)
	}
	if report.Mode != "hunt" || len(report.RemovedServices) != 1 || len(report.NewServices) != 1 || len(report.PersistentServices) != 1 {
		t.Fatalf("hunt 对比结果异常: %+v", report)
	}

	// 开启 --fail-on-regression 时，存在新增服务应返回错误。
	if err := functions.Diff([]string{beforeFile, afterFile, "--fail-on-regression"}); err == nil {
		t.Fatal("存在新增暴露服务时 --fail-on-regression 应返回错误")
	}
}
