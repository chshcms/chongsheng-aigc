package iam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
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

// UpdateCheckView 检查更新结果：以仓库最新提交为准，不再依赖发行版。
type UpdateCheckView struct {
	CurrentCommit string     `json:"currentCommit"`
	LatestCommit  string     `json:"latestCommit"`
	HasUpdate     bool       `json:"hasUpdate"`
	Notes         string     `json:"notes"`
	Author        string     `json:"author"`
	DownloadURL   string     `json:"downloadUrl"`
	CommittedAt   *time.Time `json:"committedAt,omitempty"`
	CheckedAt     time.Time  `json:"checkedAt"`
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
	if len(commit) > 12 {
		commit = commit[:12]
	}
	return built, commit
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

// CheckUpdate 以仓库最新提交判断是否有新版本：
// 只要远端最新提交与当前运行的提交不一致就提示有新版本，不再比对发行版版本号。
func (s *Service) CheckUpdate(ctx context.Context) (UpdateCheckView, error) {
	_, current := buildMeta()
	commits, err := s.ListCommits(ctx, 1)
	if err != nil {
		return UpdateCheckView{}, err
	}
	if len(commits) == 0 {
		return UpdateCheckView{}, core.BadRequest("仓库暂无提交记录，无法检查更新")
	}
	latest := commits[0]
	committedAt := latest.CommittedAt
	// 读不到当前构建的提交号（如源码运行）时也提示更新，避免漏掉新提交。
	matched := current != "" && strings.HasPrefix(strings.ToLower(latest.Hash), strings.ToLower(current))
	return UpdateCheckView{
		CurrentCommit: current,
		LatestCommit:  latest.ShortHash,
		HasUpdate:     !matched,
		Notes:         latest.Message,
		Author:        latest.Author,
		// 跳开源项目主页而不是提交详情：Gitee 的提交页要求登录，主页无需登录即可查看。
		DownloadURL: "https://gitee.com/" + giteeRepo,
		CommittedAt: &committedAt,
		CheckedAt:   time.Now().UTC(),
	}, nil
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
