package app

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

const defaultPackageSecret = "cs-dev-app-package-secret"

func packageSecret() string {
	if v := strings.TrimSpace(os.Getenv("APP_PACKAGE_SECRET")); v != "" {
		return v
	}
	return defaultPackageSecret
}

// Package 离线应用包：包含目录元数据与签名，可导出后在其他环境导入。
type Package struct {
	Format      string         `json:"format"`
	Code        string         `json:"code"`
	Name        string         `json:"name"`
	Icon        string         `json:"icon"`
	Category    string         `json:"category"`
	Summary     string         `json:"summary"`
	Description string         `json:"description"`
	Author      string         `json:"author"`
	Version     string         `json:"version"`
	EntryPath   string         `json:"entryPath"`
	Settings    []SettingField `json:"settings"`
	ExportedAt  string         `json:"exportedAt"`
	Signature   string         `json:"signature"`
}

const packageFormat = "csapp/v1"

func signPackage(pkg *Package) string {
	unsigned := *pkg
	unsigned.Signature = ""
	raw, _ := json.Marshal(unsigned)
	mac := hmac.New(sha256.New, []byte(packageSecret()))
	_, _ = mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyPackage 校验离线包签名。
func VerifyPackage(pkg *Package) error {
	if pkg == nil {
		return core.BadRequest("应用包为空")
	}
	if pkg.Format != packageFormat {
		return core.BadRequest("不支持的应用包格式：" + pkg.Format)
	}
	expected := signPackage(pkg)
	if !hmac.Equal([]byte(strings.ToLower(pkg.Signature)), []byte(expected)) {
		return core.BadRequest("应用包签名校验失败，包可能被篡改")
	}
	return nil
}

// ExportPackage 导出应用为离线包（带 HMAC 签名）。
func (s *Service) ExportPackage(ctx context.Context, id string) (*Package, error) {
	var row App
	if err := s.db.WithContext(core.WithPlatform(ctx)).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.NotFound("应用不存在")
		}
		return nil, core.Internal(err)
	}
	settings := []SettingField{}
	if strings.TrimSpace(row.SettingsSchemaJSON) != "" {
		_ = json.Unmarshal([]byte(row.SettingsSchemaJSON), &settings)
	}
	pkg := &Package{
		Format: packageFormat, Code: row.Code, Name: row.Name, Icon: row.Icon,
		Category: row.Category, Summary: row.Summary, Description: row.Description,
		Author: row.Author, Version: row.Version, EntryPath: row.EntryPath,
		Settings: settings, ExportedAt: time.Now().UTC().Format(time.RFC3339),
	}
	pkg.Signature = signPackage(pkg)
	return pkg, nil
}

// ImportPackage 导入离线包；已存在同 code 应用时按版本升级。
func (s *Service) ImportPackage(ctx context.Context, pkg *Package) (*App, string, error) {
	if err := VerifyPackage(pkg); err != nil {
		return nil, "", err
	}
	code := strings.TrimSpace(pkg.Code)
	name := strings.TrimSpace(pkg.Name)
	if code == "" || name == "" {
		return nil, "", core.BadRequest("应用包缺少 code 或 name")
	}
	settings := pkg.Settings
	if settings == nil {
		settings = []SettingField{}
	}
	rawSettings, _ := json.Marshal(settings)
	db := s.db.WithContext(core.WithPlatform(ctx))
	now := nowUTC()
	var row App
	action := "created"
	if err := db.Unscoped().Where("code = ?", code).First(&row).Error; err == nil {
		action = "upgraded"
		row.DeletedAt = gorm.DeletedAt{}
		row.Version = pkg.Version
		row.Name = name
		row.Icon = pkg.Icon
		row.Category = pkg.Category
		row.Summary = pkg.Summary
		row.Description = pkg.Description
		row.Author = pkg.Author
		row.EntryPath = pkg.EntryPath
		row.SettingsSchemaJSON = string(rawSettings)
		row.UpdatedAt = now
		if err := db.Unscoped().Save(&row).Error; err != nil {
			return nil, "", core.Internal(err)
		}
		s.syncPermissions(ctx)
		return &row, action, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "", core.Internal(err)
	}
	row = App{
		ID: core.NewID(), Code: code, Name: name, Icon: pkg.Icon, Category: pkg.Category,
		Source: SourcePrivate, Summary: pkg.Summary, Description: pkg.Description,
		Author: pkg.Author, Version: pkg.Version, Status: StatusPublished,
		EntryPath: pkg.EntryPath, SettingsSchemaJSON: string(rawSettings),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&row).Error; err != nil {
		return nil, "", core.Internal(err)
	}
	// 离线包属于平台自有应用，导入即视为已获得授权。
	if err := s.ensureLicense(ctx, &row, LicenseSourceLocal); err != nil {
		return nil, "", err
	}
	s.syncPermissions(ctx)
	return &row, action, nil
}

// ---- 插件 zip 包导入 ----

const (
	maxZipPackageSize = 200 << 20
	// maxZipFiles 单个安装包允许的最大文件数，避免大量小文件耗尽 inode/元数据。
	maxZipFiles = 20000
)

// errZipTooLarge 解压实际写出字节超过限制。
var errZipTooLarge = errors.New("应用包解压后体积超过限制")

var appCodePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)

// ZipManifest 插件包内 manifest.json：在插件运行时清单基础上补充目录元数据。
// workDir / routePrefix / entryPath 已废弃，不再从安装包读取。
type ZipManifest struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Category    string `json:"category"`
	Summary     string `json:"summary"`
	Description string `json:"description"`
	Author      string `json:"author"`
	Version     string `json:"version"`
	Runtime     string `json:"runtime"`
	Entry       string `json:"entry"`
	Command     string `json:"command"`
	HealthPath  string `json:"healthPath"`
}

// ImportZip 导入插件包（zip）：manifest.json 声明目录元数据与运行时，
// 其余文件解压到 <storageRoot>/apps/<code>/；子进程启动目录由宿主按存储根推导。
func (s *Service) ImportZip(ctx context.Context, data []byte, source ...string) (*App, string, error) {
	// 默认按本地导入处理；从应用市场安装时传入 market，用于区分来源展示。
	appSource := SourcePrivate
	if len(source) > 0 && strings.TrimSpace(source[0]) != "" {
		appSource = source[0]
	}
	if len(data) == 0 {
		return nil, "", core.BadRequest("应用包为空")
	}
	if len(data) > maxZipPackageSize {
		return nil, "", core.BadRequest("应用包超过 200MB 限制")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, "", core.BadRequest("应用包不是合法的 zip 文件")
	}
	prefix, manifestFile := findZipManifest(zr)
	if manifestFile == nil {
		return nil, "", core.BadRequest("应用包根目录缺少 manifest.json")
	}
	rawManifest, err := readZipFile(manifestFile, 1<<20)
	if err != nil {
		return nil, "", core.BadRequest("读取 manifest.json 失败: " + err.Error())
	}
	var zm ZipManifest
	if err := json.Unmarshal(rawManifest, &zm); err != nil {
		return nil, "", core.BadRequest("manifest.json 格式错误: " + err.Error())
	}

	code := strings.TrimSpace(zm.Code)
	if !appCodePattern.MatchString(code) {
		return nil, "", core.BadRequest("manifest.json 的 code 必须是小写字母开头的 2~64 位字母/数字/中划线")
	}
	name := strings.TrimSpace(zm.Name)
	if name == "" {
		return nil, "", core.BadRequest("manifest.json 缺少 name")
	}
	runtime := strings.TrimSpace(zm.Runtime)
	if runtime == "" {
		runtime = "none"
	}
	switch runtime {
	case "none", "process", "http", "internal":
	default:
		return nil, "", core.BadRequest("不支持的插件运行时：" + runtime)
	}
	if runtime == "process" && strings.TrimSpace(zm.Command) == "" {
		return nil, "", core.BadRequest("子进程插件需要在 manifest.json 中配置 command")
	}

	// 先解压到同目录下的临时目录，全部成功后再整体替换，避免解压中途失败留下半成品。
	dir := filepath.Join(s.storageDir(), "apps", code)
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", core.Internal(err)
	}
	absTmp := absDir + ".tmp-" + core.NewID()
	if err := os.RemoveAll(absTmp); err != nil {
		return nil, "", core.Internal(err)
	}
	if err := os.MkdirAll(absTmp, 0o755); err != nil {
		return nil, "", core.Internal(err)
	}
	// 解压失败时清理临时目录，保证旧版本目录不受影响。
	fail := func(err error) (*App, string, error) {
		_ = os.RemoveAll(absTmp)
		return nil, "", err
	}
	commandRel := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(zm.Command), "./"), "/")
	var total int64
	files := 0
	for _, f := range zr.File {
		rel := strings.ReplaceAll(strings.TrimPrefix(f.Name, prefix), "\\", "/")
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" || strings.HasSuffix(rel, "/") || f.FileInfo().IsDir() {
			continue
		}
		// 不落符号链接，避免越权读取
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		files++
		if files > maxZipFiles {
			return fail(core.BadRequest("应用包文件数量超过限制"))
		}
		// 以实际写出的字节数统计，不信任 zip 包头声明的大小（可被伪造用于 zip 炸弹）。
		remaining := 2*maxZipPackageSize - total
		if remaining <= 0 {
			return fail(core.BadRequest("应用包解压后体积超过限制"))
		}
		target := filepath.Join(absTmp, filepath.FromSlash(rel))
		if !strings.HasPrefix(target, absTmp+string(os.PathSeparator)) {
			return fail(core.BadRequest("应用包包含非法路径: " + rel))
		}
		perm := f.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		if commandRel != "" && rel == commandRel {
			perm = 0o755
		}
		written, err := extractZipFile(f, target, perm, remaining)
		total += written
		if err != nil {
			if errors.Is(err, errZipTooLarge) {
				return fail(core.BadRequest("应用包解压后体积超过限制"))
			}
			return fail(core.Internal(err))
		}
	}
	// Windows 下运行中的 .exe 无法删除，替换目录前先停掉同 code 的插件进程。
	if s.pluginStopper != nil {
		s.pluginStopper(code)
	}
	if err := removeAppDir(absDir, zm.Command); err != nil {
		return fail(core.Internal(err))
	}
	if err := os.Rename(absTmp, absDir); err != nil {
		return fail(core.Internal(err))
	}

	// 子进程启动目录由宿主按 <storage>/apps/<code> 推导；清理废弃字段，避免安装包里
	// 的旧值继续误导（workDir/routePrefix/entryPath 均不再参与运行时）。
	var manifestMap map[string]any
	if err := json.Unmarshal(rawManifest, &manifestMap); err != nil || manifestMap == nil {
		manifestMap = map[string]any{}
	}
	delete(manifestMap, "workDir")
	delete(manifestMap, "routePrefix")
	delete(manifestMap, "entryPath")
	entry := strings.TrimSpace(zm.Entry)
	if entry == "" {
		if _, err := os.Stat(filepath.Join(absDir, "module.mjs")); err == nil {
			entry = "/storage/apps/" + code + "/module.mjs"
		}
	}
	if entry != "" {
		manifestMap["entry"] = entry
	}
	manifestMap["runtime"] = runtime
	manifestJSON, _ := json.Marshal(manifestMap)

	version := strings.TrimSpace(zm.Version)
	if version == "" {
		version = "1.0.0"
	}

	db := s.db.WithContext(core.WithPlatform(ctx))
	now := nowUTC()
	var row App
	action := "created"
	// 含软删除记录一起查：code 唯一索引仍占用，重新安装时需要恢复原记录。
	if err := db.Unscoped().Where("code = ?", code).First(&row).Error; err == nil {
		action = "upgraded"
		row.DeletedAt = gorm.DeletedAt{}
		row.Name = name
		row.Icon = zm.Icon
		row.Category = zm.Category
		row.Summary = zm.Summary
		row.Description = zm.Description
		row.Author = zm.Author
		row.Version = version
		row.Source = appSource
		row.Status = StatusPublished
		row.EntryPath = entry
		row.ManifestJSON = string(manifestJSON)
		row.UpdatedAt = now
		// 软删除记录必须用 Unscoped 更新：普通 Save 会因 deleted_at IS NULL 条件匹配 0 行，
		// GORM 随即退化为 INSERT，触发 code 唯一索引冲突并返回 500。
		if err := db.Unscoped().Save(&row).Error; err != nil {
			return nil, "", core.Internal(err)
		}
		// 恢复被软删除的应用时同步授权记录；市场安装由市场授权流程单独写入。
		if appSource != SourceMarket {
			if err := s.ensureLicense(ctx, &row, LicenseSourceLocal); err != nil {
				return nil, "", err
			}
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, "", core.Internal(err)
	} else {
		row = App{
			ID: core.NewID(), Code: code, Name: name, Icon: zm.Icon, Category: zm.Category,
			Source: appSource, Summary: zm.Summary, Description: zm.Description,
			Author: zm.Author, Version: version, Status: StatusPublished,
			EntryPath: entry, ManifestJSON: string(manifestJSON),
			CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(&row).Error; err != nil {
			return nil, "", core.Internal(err)
		}
		// 导入的插件包属于平台自有应用，导入即视为已获得授权；
		// 市场安装的授权由市场流程单独写入，避免写入失败时留下本地永久授权。
		if appSource != SourceMarket {
			if err := s.ensureLicense(ctx, &row, LicenseSourceLocal); err != nil {
				return nil, "", err
			}
		}
	}
	s.syncPermissions(ctx)
	return &row, action, nil
}

// removeAppDir 删除应用安装目录。
// Windows 下插件进程把安装目录作为工作目录，RemoveAll 会因共享冲突失败；
// 失败时按目录内可执行文件名及清单 command 兜底结束残留进程，并短暂重试。
func removeAppDir(dir string, commands ...string) error {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	err := os.RemoveAll(dir)
	if err == nil {
		return nil
	}
	if runtime.GOOS != "windows" {
		return err
	}
	names := make(map[string]struct{})
	for _, name := range appExeNames(dir) {
		names[name] = struct{}{}
	}
	for _, command := range commands {
		if name := exeNameOf(command); name != "" {
			names[name] = struct{}{}
		}
	}
	for name := range names {
		_ = exec.Command("taskkill", "/F", "/T", "/IM", name).Run()
	}
	// 结束进程是异步的，重试等待文件句柄与工作目录释放。
	for i := 0; i < 5; i++ {
		time.Sleep(200 * time.Millisecond)
		if err = os.RemoveAll(dir); err == nil {
			return nil
		}
	}
	return err
}

// appExeNames 返回安装目录下的可执行文件名。
func appExeNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.EqualFold(filepath.Ext(entry.Name()), ".exe") {
			names = append(names, entry.Name())
		}
	}
	return names
}

// exeNameOf 从清单 command 中取可执行文件名（Windows 进程名）。
func exeNameOf(command string) string {
	base := strings.TrimSpace(strings.ReplaceAll(command, "\\", "/"))
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	if base == "" {
		return ""
	}
	if !strings.EqualFold(filepath.Ext(base), ".exe") {
		base += ".exe"
	}
	return base
}

// manifestCommand 读取应用清单中的启动命令。
func manifestCommand(raw string) string {
	var m struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return ""
	}
	return m.Command
}

// findZipManifest 定位 manifest.json：优先根目录，其次单一子目录。
func findZipManifest(zr *zip.Reader) (string, *zip.File) {
	var fallbackPrefix string
	var fallback *zip.File
	for _, f := range zr.File {
		n := strings.ReplaceAll(f.Name, "\\", "/")
		if n == "manifest.json" {
			return "", f
		}
		if strings.Count(n, "/") == 1 && strings.HasSuffix(n, "/manifest.json") {
			fallbackPrefix = n[:strings.Index(n, "/")+1]
			fallback = f
		}
	}
	return fallbackPrefix, fallback
}

func readZipFile(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, limit))
}

// extractZipFile 解压单个文件，实际写出字节数不超过 maxBytes；返回实际写入长度。
func extractZipFile(f *zip.File, target string, perm os.FileMode, maxBytes int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return 0, err
	}
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return 0, err
	}
	written, err := io.Copy(out, io.LimitReader(rc, maxBytes+1))
	if err != nil {
		out.Close()
		return written, err
	}
	if err := out.Close(); err != nil {
		return written, err
	}
	if written > maxBytes {
		return written, errZipTooLarge
	}
	return written, os.Chmod(target, perm)
}
