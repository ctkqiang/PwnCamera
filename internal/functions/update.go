// update.go 实现版本自检与就地升级。
//
// 发布通道是 GitHub Releases：CI 在 tag 上产出
//
//	pwncamera_<版本>_<os>_<arch>.tar.gz / .zip
//	pwncamera_<版本>_checksums.txt
//
// 这里的升级流程是「下载 → 校验 → 解出二进制 → 原子替换」：
//   - 校验失败不写盘，避免半截二进制把工具变砖；
//   - 先写到目标同目录的临时文件再 rename，rename 是原子的；
//   - Windows 无法覆盖运行中的 exe，退化为写 <name>.new 并提示。
package functions

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/ctkqiang/pwncamera/internal/constants"
	"github.com/ctkqiang/pwncamera/internal/utilities"
	"github.com/ctkqiang/pwncamera/internal/version"
)

// defaultReleaseAPI 是发布查询的基础地址。
//
// 可以用 PWNCAMERA_RELEASE_API 覆盖（指向镜像、代理或本地测试服务器）：
//
//	PWNCAMERA_RELEASE_API=https://ghproxy.example/repos/... pwncamera update
//
// 路径后缀固定为 /releases/latest 或 /releases/tags/<tag>。
const DefaultReleaseAPI = "https://api.github.com/repos/ctkqiang/PwnCamera"

// releaseAPIBase 返回当前生效的发布 API 基础地址（去掉结尾斜杠）。
func ReleaseAPIBase() string {
	if override := strings.TrimSpace(os.Getenv("PWNCAMERA_RELEASE_API")); override != "" {
		return strings.TrimRight(override, "/")
	}

	return DefaultReleaseAPI
}

// httpTimeout 覆盖下载大文件的整体上限；12MB 左右的二进制在慢网下也够。
const httpTimeout = 120 * time.Second

// releaseAsset 是发布里的单个资产。
type ReleaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// release 是发布信息里用到的字段。
type Release struct {
	TagName string         `json:"tag_name"`
	HTMLURL string         `json:"html_url"`
	Name    string         `json:"name"`
	Assets  []ReleaseAsset `json:"assets"`
}

// updateOptions 是 update 子命令的运行参数。
type updateOptions struct {
	CheckOnly     bool
	TargetVersion string
	Force         bool
	JSON          bool
	// ViaGo 用 `go install <module>@latest` 升级，而不是下载发布包。
	// go install 安装的用户更熟悉这条路，也不需要预编译资产。
	ViaGo bool
}

// updateReport 是 --json 的输出结构，供脚本消费。
type updateReport struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	UpdateAvailable bool   `json:"update_available"`
	Asset           string `json:"asset,omitempty"`
	URL             string `json:"url,omitempty"`
	Platform        string `json:"platform"`
}

// Update 是 update 子命令的实现。
func Update(arguments []string) error {
	options, done, err := ParseUpdateOptions(arguments)
	if err != nil {
		return err
	}

	// 帮助已经打印过：不能再往下走，否则 `update --help` 会真的下载并替换二进制。
	if done {
		return nil
	}

	current := version.Normalize(constants.EffectiveVersion())

	// go install 安装的用户：直接用同一套工具链重装，不依赖发布资产。
	if options.ViaGo {
		return upgradeViaGo(options)
	}

	Info, err := FetchRelease(options.TargetVersion)
	if err != nil {
		return fmt.Errorf("检查更新失败: %w\n提示：离线或代理环境可用 PWNCAMERA_RELEASE_API 指向镜像", err)
	}

	latest := version.Normalize(Info.TagName)
	available := version.Compare(latest, current) > 0

	assetName := AssetNameFor(runtime.GOOS, runtime.GOARCH, strings.TrimPrefix(latest, "v"))

	if options.JSON {
		report := updateReport{
			Current:         current,
			Latest:          latest,
			UpdateAvailable: available,
			Asset:           assetName,
			URL:             Info.HTMLURL,
			Platform:        runtime.GOOS + "/" + runtime.GOARCH,
		}

		encoded, encodeError := json.MarshalIndent(report, "", "  ")
		if encodeError != nil {
			return encodeError
		}

		utilities.Println(string(encoded))

		return nil
	}

	utilities.Heading("版本", constants.TOOL_NAME)
	utilities.Block([]utilities.KeyValue{
		{Key: "当前", Value: current},
		{Key: "最新", Value: latest},
		{Key: "平台", Value: runtime.GOOS + "/" + runtime.GOARCH},
		{Key: "发布页", Value: Info.HTMLURL},
	}, 2)

	// go install 安装的二进制，换发布包也可以，但继续用 go install 更自然。
	if installedViaGo() {
		utilities.Note("当前是 go install 安装：可用 pwncamera update --via-go（等价 go install %s@latest）",
			constants.MODULE_PATH)
	}

	if !available && !options.Force {
		utilities.Success("已是最新版本 %s", latest)
		utilities.Info("用 --force 可强制重装当前版本")

		return nil
	}

	if !available && options.Force {
		utilities.Warn("当前已是最新版本，按 --force 重新安装 %s", latest)
	} else if version.IsDev(current) {
		utilities.Warn("当前是开发构建，将安装发布版 %s", latest)
	} else {
		utilities.Warn("发现新版本 %s（当前 %s）", latest, current)
	}

	if options.CheckOnly {
		utilities.Info("升级命令：pwncamera update（或 %s update --via-go）", constants.TOOL_NAME)

		return nil
	}

	return upgrade(Info, latest)
}

// parseUpdateOptions 解析 update 的参数。
func ParseUpdateOptions(arguments []string) (updateOptions, bool, error) {
	options := updateOptions{}

	flagSet := NewFlagSet("update")

	flagSet.BoolVar(&options.CheckOnly, "check", false, "只检查是否有新版本")
	flagSet.BoolVar(&options.CheckOnly, "c", false, "只检查（简写）")
	flagSet.StringVar(&options.TargetVersion, "version", "", "安装指定版本（如 v0.2.0）")
	flagSet.BoolVar(&options.Force, "force", false, "强制重装（即使版本相同）")
	flagSet.BoolVar(&options.JSON, "json", false, "以 JSON 输出检查结果")
	flagSet.BoolVar(&options.ViaGo, "via-go", false, "用 go install 升级（go install 安装的用户适用）")

	flags, positional := SplitArguments(arguments, map[string]bool{
		"--version": true,
	})

	done, err := ParseFlagSet(flagSet, flags, updateUsage)
	if done {
		return options, true, err
	}

	if err != nil {
		return options, true, err
	}

	if len(positional) > 0 {
		return options, false, fmt.Errorf("未知参数: %s", strings.Join(positional, " "))
	}

	if options.TargetVersion != "" && !strings.HasPrefix(options.TargetVersion, "v") {
		options.TargetVersion = "v" + options.TargetVersion
	}

	return options, false, nil
}

// upgrade 下载并替换当前二进制。
func upgrade(Info *Release, tag string) error {
	versionNumber := strings.TrimPrefix(tag, "v")
	assetName := AssetNameFor(runtime.GOOS, runtime.GOARCH, versionNumber)

	asset, ok := FindAsset(Info, assetName)
	if !ok {
		// 按命名规则找不到时退化为「同 OS/架构的任意资产」，兼容改名或附加后缀。
		asset, ok = FindAssetByPlatform(Info, runtime.GOOS, runtime.GOARCH)
	}

	if !ok {
		return fmt.Errorf("发布里没有匹配 %s/%s 的资产（期望 %s）\n可用资产: %s\n可手动下载：%s",
			runtime.GOOS, runtime.GOARCH, assetName,
			strings.Join(assetNames(Info), ", "), Info.HTMLURL)
	}

	// 先确认目标目录可写，避免下载完才发现没权限。
	Target, err := executablePath()
	if err != nil {
		return err
	}

	if err := ensureWritable(filepath.Dir(Target)); err != nil {
		return fmt.Errorf("安装目录不可写：%s\n请用 sudo 重试，或改用 go install %s@latest",
			filepath.Dir(Target), constants.MODULE_PATH)
	}

	utilities.Info("下载 %s（%.1f MB）", asset.Name, float64(asset.Size)/(1024*1024))

	archive, err := downloadAsset(asset.URL)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}

	defer func() { _ = os.Remove(archive) }()

	if err := verifyChecksum(Info, asset.Name, archive); err != nil {
		return fmt.Errorf("校验失败，已中止（未修改任何文件）: %w", err)
	}

	binary, err := extractBinary(archive, asset.Name)
	if err != nil {
		return fmt.Errorf("解包失败: %w", err)
	}

	defer func() { _ = os.Remove(binary) }()

	return replaceExecutable(binary, tag)
}

// goInstallSpec 生成 go install 的目标路径（纯函数，便于测试）。
func GoInstallSpec(targetVersion string) string {
	module := constants.MODULE_PATH

	if trimmed := strings.TrimSpace(targetVersion); trimmed != "" {
		if !strings.HasPrefix(trimmed, "v") {
			trimmed = "v" + trimmed
		}

		return module + "@" + trimmed
	}

	return module + "@latest"
}

// installedViaGo 判断当前二进制是否来自 go install。
func installedViaGo() bool {
	source := version.Source(constants.BuildVersion)

	return strings.Contains(source, "go install")
}

// upgradeViaGo 用 `go install <module>@latest`（或指定版本）升级。
//
// 好处：复用用户的 Go 工具链与模块代理，不依赖当前平台是否有发布资产；
// 代价：需要本机装有 Go（能 go install 安装的用户必然满足）。
func upgradeViaGo(options updateOptions) error {
	spec := GoInstallSpec(options.TargetVersion)

	utilities.Heading("升级", "go install")
	utilities.Info("执行: go install %s", spec)
	utilities.Note("产物落在 $(go env GOBIN) 或 $(go env GOPATH)/bin，与 pwncamera update 同一路径")

	goBinary, lookErr := exec.LookPath("go")
	if lookErr != nil {
		return fmt.Errorf("未找到 go 工具链；请先用 go install %s 安装，或用 pwncamera update 下载发布包", spec)
	}

	command := exec.Command(goBinary, "install", spec)
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.Stdin = os.Stdin

	if err := command.Run(); err != nil {
		return fmt.Errorf("go install 失败: %w", err)
	}

	utilities.Success("已通过 go install 升级到 %s", spec)
	utilities.Info("重新运行 %s version 确认", constants.TOOL_NAME)

	return nil
}

// assetNames 返回发布里所有资产名，用于报错提示。
func assetNames(Info *Release) []string {
	names := make([]string, 0, len(Info.Assets))
	for _, asset := range Info.Assets {
		names = append(names, asset.Name)
	}

	sort.Strings(names)

	return names
}

// executablePath 返回当前可执行文件的真实路径（解析符号链接）。
func executablePath() (string, error) {
	current, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("无法定位当前可执行文件: %w", err)
	}

	if resolved, resolveError := filepath.EvalSymlinks(current); resolveError == nil {
		current = resolved
	}

	return current, nil
}

// ensureWritable 通过「在目录里建临时文件」判断写权限：
// 比权限位判断可靠（ACL、只读挂载、容器里的奇怪属主都能覆盖）。
func ensureWritable(directory string) error {
	probe, err := os.CreateTemp(directory, ".pwncamera-write-*")
	if err != nil {
		return err
	}

	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)

	return nil
}

// assetNameFor 生成发布资产名，规则必须与 .github/workflows/release.yml 一致。
//
// GOARCH=arm 在 Go 里有 GOARM 区分，发布侧统一打成 armv7；
// Termux 的 GOOS 是 android，因此单独列一档。
func AssetNameFor(goos string, goarch string, version string) string {
	arch := goarch
	if arch == "arm" {
		arch = "armv7"
	}

	extension := "tar.gz"
	if goos == "windows" {
		extension = "zip"
	}

	return fmt.Sprintf("%s_%s_%s_%s.%s", constants.TOOL_NAME, version, goos, arch, extension)
}

// findAsset 精确查找资产。
func FindAsset(Info *Release, name string) (*ReleaseAsset, bool) {
	for index := range Info.Assets {
		if strings.EqualFold(Info.Assets[index].Name, name) {
			return &Info.Assets[index], true
		}
	}

	return nil, false
}

// findAssetByPlatform 按「名字里同时含 OS 与架构」宽松匹配。
func FindAssetByPlatform(Info *Release, goos string, goarch string) (*ReleaseAsset, bool) {
	arch := goarch
	if arch == "arm" {
		arch = "armv7"
	}

	for index := range Info.Assets {
		name := strings.ToLower(Info.Assets[index].Name)

		if strings.Contains(name, "_"+goos+"_") && strings.Contains(name, "_"+arch+".") {
			return &Info.Assets[index], true
		}

		if strings.Contains(name, "_"+goos+"_") && strings.HasSuffix(name, "_"+arch+".tar.gz") {
			return &Info.Assets[index], true
		}
	}

	return nil, false
}

// downloadAsset 把资产下载到临时文件并返回路径。
func downloadAsset(url string) (string, error) {
	client := &http.Client{Timeout: httpTimeout}

	request, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}

	request.Header.Set("User-Agent", constants.TOOL_NAME)

	response, err := client.Do(request)
	if err != nil {
		return "", err
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", response.StatusCode)
	}

	temporary, err := os.CreateTemp("", constants.TOOL_NAME+"-download-*")
	if err != nil {
		return "", err
	}

	path := temporary.Name()

	if _, err := io.Copy(temporary, response.Body); err != nil {
		_ = temporary.Close()
		_ = os.Remove(path)
		return "", err
	}

	if err := temporary.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}

	return path, nil
}

// verifyChecksum 用发布里的 checksums 文件校验下载内容。
// 没有 checksums 资产时跳过（不阻断升级，但会提示）。
func verifyChecksum(Info *Release, assetName string, path string) error {
	checksums, ok := FindAsset(Info, constants.TOOL_NAME+"_"+strings.TrimPrefix(Info.TagName, "v")+"_checksums.txt")
	if !ok {
		utilities.Warn("发布里没有 checksums 文件，跳过完整性校验")

		return nil
	}

	client := &http.Client{Timeout: httpTimeout}

	response, err := client.Get(checksums.URL)
	if err != nil {
		utilities.Warn("获取校验文件失败，跳过校验: %v", err)

		return nil
	}

	defer func() { _ = response.Body.Close() }()

	content, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		utilities.Warn("读取校验文件失败，跳过校验: %v", err)

		return nil
	}

	expected := ""

	for _, line := range strings.Split(string(content), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}

		// 兼容 "hash  name" 与 "hash *name" 两种 sha256sum 输出。
		name := strings.TrimPrefix(fields[1], "*")
		if filepath.Base(name) == assetName {
			expected = strings.ToLower(fields[0])
			break
		}
	}

	if expected == "" {
		utilities.Warn("校验文件里没有 %s，跳过校验", assetName)

		return nil
	}

	actual, err := fileSHA256(path)
	if err != nil {
		return err
	}

	if actual != expected {
		return fmt.Errorf("sha256 不匹配：期望 %s，实际 %s", expected, actual)
	}

	utilities.Success("校验通过（sha256 %s…）", actual[:16])

	return nil
}

// extractBinary 从 tar.gz/zip 里解出可执行文件，返回临时路径。
func extractBinary(archive string, assetName string) (string, error) {
	if strings.HasSuffix(assetName, ".zip") {
		return extractFromZip(archive)
	}

	return extractFromTarGz(archive)
}

func extractFromTarGz(archive string) (string, error) {
	file, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()

	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return "", err
	}
	defer func() { _ = gzipReader.Close() }()

	reader := tar.NewReader(gzipReader)

	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return "", err
		}

		if header.Typeflag != tar.TypeReg {
			continue
		}

		if !isBinaryEntry(header.Name) {
			continue
		}

		return writeTempBinary(reader)
	}

	return "", errors.New("压缩包里没有找到可执行文件")
}

func extractFromZip(archive string) (string, error) {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return "", err
	}
	defer func() { _ = reader.Close() }()

	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() || !isBinaryEntry(entry.Name) {
			continue
		}

		handle, err := entry.Open()
		if err != nil {
			return "", err
		}

		path, err := writeTempBinary(handle)
		_ = handle.Close()

		return path, err
	}

	return "", errors.New("压缩包里没有找到可执行文件")
}

// isBinaryEntry 判断压缩包内的路径是否是主程序。
func isBinaryEntry(name string) bool {
	base := filepath.Base(name)

	return base == constants.TOOL_NAME || base == constants.TOOL_NAME+".exe"
}

// writeTempBinary 把内容写到临时文件并置为可执行。
func writeTempBinary(source io.Reader) (string, error) {
	temporary, err := os.CreateTemp("", constants.TOOL_NAME+"-bin-*")
	if err != nil {
		return "", err
	}

	path := temporary.Name()

	if _, err := io.Copy(temporary, source); err != nil {
		_ = temporary.Close()
		_ = os.Remove(path)
		return "", err
	}

	if err := temporary.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}

	if err := os.Chmod(path, 0o755); err != nil {
		_ = os.Remove(path)
		return "", err
	}

	return path, nil
}

// replaceExecutable 用新二进制原子替换当前可执行文件。
func replaceExecutable(newBinary string, version string) error {
	current, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位当前可执行文件: %w", err)
	}

	if resolved, err := filepath.EvalSymlinks(current); err == nil {
		current = resolved
	}

	// Windows 不允许覆盖正在运行的 exe：写到同目录 .new，让用户手动替换。
	if runtime.GOOS == "windows" {
		Target := current + ".new"

		if err := copyFile(newBinary, Target); err != nil {
			return err
		}

		utilities.Success("新版本已下载：%s", Target)
		utilities.Warn("Windows 无法覆盖运行中的程序，请关闭本工具后把 %s 改名为 %s",
			filepath.Base(Target), filepath.Base(current))

		return nil
	}

	// 同目录临时文件 + rename：跨文件系统 rename 会失败，所以不落在 /tmp。
	staged := current + ".new"

	if err := copyFile(newBinary, staged); err != nil {
		return err
	}

	if err := os.Chmod(staged, 0o755); err != nil {
		_ = os.Remove(staged)
		return err
	}

	if err := os.Rename(staged, current); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("替换失败（可能需要 sudo 或先解除占用）: %w", err)
	}

	utilities.Success("已升级到 %s", version)
	utilities.Info("重新运行 %s version 确认；后续升级仍用 pwncamera update", constants.TOOL_NAME)

	return nil
}

// copyFile 复制文件并返回错误；不保留时间戳，仅复制内容。
func copyFile(source string, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { _ = input.Close() }()

	output, err := os.Create(destination)
	if err != nil {
		return err
	}

	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		_ = os.Remove(destination)
		return err
	}

	if err := output.Close(); err != nil {
		_ = os.Remove(destination)
		return err
	}

	return nil
}

// fileSHA256 计算文件的 sha256 十六进制值。
func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()

	digest := sha256.New()

	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}

	return hex.EncodeToString(digest.Sum(nil)), nil
}

// fetchRelease 请求 GitHub Releases API；tag 为空取 latest，否则取指定 tag。
func FetchRelease(tag string) (*Release, error) {
	return fetchReleaseWithTimeout(tag, 20*time.Second)
}

// fetchReleaseWithTimeout 与 fetchRelease 相同，但可指定超时（后台检查用更短的）。
func fetchReleaseWithTimeout(tag string, timeout time.Duration) (*Release, error) {
	endpoint := ReleaseAPIBase() + "/releases/latest"
	if tag != "" {
		endpoint = ReleaseAPIBase() + "/releases/tags/" + tag
	}

	client := &http.Client{Timeout: timeout}

	request, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}

	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", constants.TOOL_NAME)

	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode == http.StatusNotFound {
		if tag != "" {
			return nil, fmt.Errorf("发布 %s 不存在（先确认 tag 已发布）", tag)
		}

		return nil, errors.New("仓库还没有发布任何版本（先打 tag 触发 Release）")
	}

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回 HTTP %d", response.StatusCode)
	}

	payload, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, err
	}

	var Info Release
	if err := json.Unmarshal(payload, &Info); err != nil {
		return nil, err
	}

	if Info.TagName == "" {
		return nil, errors.New("发布信息里没有 tag")
	}

	return &Info, nil
}
