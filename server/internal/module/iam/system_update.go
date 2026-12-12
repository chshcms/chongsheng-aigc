package iam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/version"
)

// giteeRepo 官方 Gitee 仓库，系统更新固定读取该仓库的提交记录。
const giteeRepo = "chshcms/chongsheng-aigc"

// giteeReleaseAPI Gitee 接口前缀。
const giteeReleaseAPI = "https://gitee.com/api/v5/repos/"

// MigrationView 已执行的模块迁移。
type MigrationView struct {
	Module    string    `json:"module"`
	Version   int64     `json:"version"`
	Name      string    `json:"name"`
	AppliedAt time.Time `json:"appliedAt"`
}

// SystemInfoView 系统版本信息。
type SystemInfoView struct {
	Version    string          `json:"version"`
	GoVersion  string          `json:"goVersion"`
	Platform   string          `json:"platform"`
	BuildTime  string          `json:"buildTime"`
	Commit     string          `json:"commit"`
	Migrations []MigrationView `json:"migrations"`
}

// UpdateCheckView 检查更新结果：以仓库 version.go 中的版本号为准。
type UpdateCheckView struct {
	CurrentVersion string     `json:"currentVersion"`
	LatestVersion  string     `json:"latestVersion"`
	HasUpdate      bool       `json:"hasUpdate"`
	Notes          string     `json:"notes"`
	Author         string     `json:"author"`
	LatestCommit   string     `json:"latestCommit"`
	DownloadURL    string     `json:"downloadUrl"`
	CommittedAt    *time.Time `json:"committedAt,omitempty"`
	CheckedAt      time.Time  `json:"checkedAt"`
}

// currentVersion 读取当前版本：优先环境变量，其次构建信息，最后使用框架版本号。
func currentVersion() string {
	if v := strings.TrimSpace(os.Getenv("CS_VERSION")); v != "" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := strings.TrimSpace(info.Main.Version); v != "" && v != "(devel)" {
			return v
		}
	}
	return version.Version
}

// buildMeta 读取构建时间与提交号。
func buildMeta() (string, string) {
	var commit, built string
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, item := range info.Settings {
			switch item.Key {
			case "vcs.revision":
				commit = item.Value
			case "vcs.time":
				built = item.Value
			}
		}
	}
	// go run 等源码方式运行不会写入 vcs.revision，回退读取本地仓库 HEAD，
	// 否则检查更新会把「自己已经是最新提交」误判成有新版本。
	if commit == "" {
		commit = localGitHead()
	}
	if len(commit) > 12 {
		commit = commit[:12]
	}
	return built, commit
}

var (
	gitHeadOnce  sync.Once
	gitHeadValue string
)

// localGitHead 从当前工作目录向上查找 .git，读取本地仓库 HEAD 提交号。
// 只读操作且带超时，找不到仓库或没有 git 命令时返回空串。
func localGitHead() string {
	gitHeadOnce.Do(func() {
		dir, err := os.Getwd()
		if err != nil {
			return
		}
		for {
			if info, err := os.Stat(filepath.Join(dir, ".git")); err == nil && info.IsDir() {
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				return
			}
			dir = parent
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD")
		// 禁止 git 等待输入凭据，避免请求被阻塞。
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		out, err := cmd.Output()
		if err != nil {
			return
		}
		gitHeadValue = strings.TrimSpace(string(out))
	})
	return gitHeadValue
}

// SystemInfo 汇总当前版本与迁移状态。
func (s *Service) SystemInfo(ctx context.Context) (SystemInfoView, error) {
	var rows []database.SchemaMigration
	if err := s.db.WithContext(ctx).Order("module ASC, version ASC").Find(&rows).Error; err != nil {
		return SystemInfoView{}, core.Internal(err)
	}
	migrations := make([]MigrationView, 0, len(rows))
	for _, row := range rows {
		migrations = append(migrations, MigrationView{
			Module: row.Module, Version: row.Version, Name: row.Name, AppliedAt: row.AppliedAt,
		})
	}
	built, commit := buildMeta()
	return SystemInfoView{
		Version:    currentVersion(),
		GoVersion:  runtime.Version(),
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
		BuildTime:  built,
		Commit:     commit,
		Migrations: migrations,
	}, nil
}

// remoteVersionURL 远端版本号文件：读取 master 分支 version.go，匿名即可访问。
const remoteVersionURL = "https://gitee.com/" + giteeRepo + "/raw/master/server/internal/version/version.go"

// versionPattern 匹配 version.go 中的 `var Version = "x.y.z"`。
var versionPattern = regexp.MustCompile(`Version\s*=\s*"([^"]+)"`)

// RemoteVersion 读取开源仓库中的版本号常量。
func (s *Service) RemoteVersion(ctx context.Context) (string, error) {
	body, err := getText(ctx, remoteVersionURL)
	if err != nil {
		return "", core.BadRequest("获取最新版本号失败: " + err.Error())
	}
	match := versionPattern.FindSubmatch(body)
	if len(match) < 2 {
		return "", core.BadRequest("无法解析远端版本号")
	}
	return strings.TrimSpace(string(match[1])), nil
}

// compareVersions 比较点分版本号：a 小于 b 返回 -1，相等返回 0，大于返回 1。
func compareVersions(a, b string) int {
	parse := func(v string) []int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		parts := strings.Split(v, ".")
		out := make([]int, 0, len(parts))
		for _, p := range parts {
			n, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil {
				n = 0
			}
			out = append(out, n)
		}
		return out
	}
	left, right := parse(a), parse(b)
	size := len(left)
	if len(right) > size {
		size = len(right)
	}
	for i := 0; i < size; i++ {
		var l, r int
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		if l != r {
			if l < r {
				return -1
			}
			return 1
		}
	}
	return 0
}

// CheckUpdate 比对远端仓库 version.go 的版本号：远端更高即提示有新版本。
func (s *Service) CheckUpdate(ctx context.Context) (UpdateCheckView, error) {
	latestVersion, err := s.RemoteVersion(ctx)
	if err != nil {
		return UpdateCheckView{}, err
	}
	current := strings.TrimPrefix(strings.TrimSpace(version.Version), "v")
	view := UpdateCheckView{
		CurrentVersion: current,
		LatestVersion:  strings.TrimPrefix(latestVersion, "v"),
		HasUpdate:      compareVersions(latestVersion, current) > 0,
		DownloadURL:    "https://gitee.com/" + giteeRepo,
		CheckedAt:      time.Now().UTC(),
	}
	// 更新介绍取最新一次提交说明，取不到不影响版本判断。
	if commits, err := s.ListCommits(ctx, 1); err == nil && len(commits) > 0 {
		latest := commits[0]
		view.Notes = latest.Message
		view.Author = latest.Author
		view.LatestCommit = latest.ShortHash
		committedAt := latest.CommittedAt
		view.CommittedAt = &committedAt
	}
	return view, nil
}

// getJSON 发起 GET 请求并解析 JSON，限制响应体大小与超时。
func getJSON(ctx context.Context, sourceURL string, out any) error {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "chongsheng-aigc-updater")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("更新源返回状态 %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errors.New("更新源返回格式不正确")
	}
	return nil
}

// getText 拉取纯文本内容（如远端 version.go），限制超时与响应体大小。
func getText(ctx context.Context, sourceURL string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "chongsheng-aigc-updater")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("版本文件返回状态 %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}
