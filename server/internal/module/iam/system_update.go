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
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/version"
)

// 更新检查结果。
const (
	UpdateResultAvailable = "available"
	UpdateResultLatest    = "latest"
	UpdateResultFailed    = "failed"
)

// giteeRepo 官方 Gitee 仓库，系统更新固定读取该仓库的 Releases。
const giteeRepo = "chshcms/chongsheng-aigc"

// giteeReleaseAPI Gitee 最新 Release 接口前缀。
const giteeReleaseAPI = "https://gitee.com/api/v5/repos/"

// UpdateRecord 更新检查记录。
type UpdateRecord struct {
	ID             string    `gorm:"column:id;size:26;primaryKey" json:"id"`
	Action         string    `gorm:"column:action;size:32;not null" json:"action"`
	CurrentVersion string    `gorm:"column:current_version;size:64" json:"currentVersion"`
	LatestVersion  string    `gorm:"column:latest_version;size:64" json:"latestVersion"`
	Result         string    `gorm:"column:result;size:16;not null" json:"result"`
	Message        string    `gorm:"column:message;size:512" json:"message"`
	Notes          string    `gorm:"column:notes;type:text" json:"notes"`
	CreatedAt      time.Time `gorm:"column:created_at;not null" json:"createdAt"`
}

func (UpdateRecord) TableName() string { return "iam_update_record" }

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

// UpdateCheckView 检查更新结果。
type UpdateCheckView struct {
	CurrentVersion string     `json:"currentVersion"`
	LatestVersion  string     `json:"latestVersion"`
	HasUpdate      bool       `json:"hasUpdate"`
	Notes          string     `json:"notes"`
	DownloadURL    string     `json:"downloadUrl"`
	PublishedAt    *time.Time `json:"publishedAt,omitempty"`
	CheckedAt      time.Time  `json:"checkedAt"`
}

// remoteRelease 更新源返回的版本描述。
type remoteRelease struct {
	Version     string     `json:"version"`
	Notes       string     `json:"notes"`
	DownloadURL string     `json:"downloadUrl"`
	PublishedAt *time.Time `json:"publishedAt"`
}

// giteeRelease Gitee Releases API 返回的最新版本描述。
type giteeRelease struct {
	TagName     string     `json:"tag_name"`
	Name        string     `json:"name"`
	Body        string     `json:"body"`
	HTMLURL     string     `json:"html_url"`
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   *time.Time `json:"created_at"`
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

// ListUpdateRecords 最近的更新记录。
func (s *Service) ListUpdateRecords(ctx context.Context, limit int) ([]UpdateRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var rows []UpdateRecord
	if err := s.db.WithContext(ctx).Order("created_at DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return rows, nil
}

// CheckUpdate 访问更新源，比对最新版本并记录结果。
func (s *Service) CheckUpdate(ctx context.Context) (UpdateCheckView, error) {
	current := currentVersion()
	now := time.Now().UTC()
	record := UpdateRecord{
		ID: core.NewID(), Action: "check", CurrentVersion: current, CreatedAt: now,
	}
	release, err := s.fetchRelease(ctx)
	if err != nil {
		record.Result, record.Message = UpdateResultFailed, err.Error()
		_ = s.db.WithContext(ctx).Create(&record).Error
		return UpdateCheckView{}, core.BadRequest("检查更新失败: " + err.Error())
	}
	view := UpdateCheckView{
		CurrentVersion: current,
		LatestVersion:  release.Version,
		HasUpdate:      compareVersions(release.Version, current) > 0,
		Notes:          release.Notes,
		DownloadURL:    release.DownloadURL,
		PublishedAt:    release.PublishedAt,
		CheckedAt:      now,
	}
	record.LatestVersion = release.Version
	record.Notes = release.Notes
	if view.HasUpdate {
		record.Result, record.Message = UpdateResultAvailable, "发现新版本 "+release.Version
	} else {
		record.Result, record.Message = UpdateResultLatest, "已是最新版本"
	}
	if err := s.db.WithContext(ctx).Create(&record).Error; err != nil {
		return UpdateCheckView{}, core.Internal(err)
	}
	return view, nil
}

// fetchRelease 读取官方 Gitee 仓库的最新 Release。
func (s *Service) fetchRelease(ctx context.Context) (remoteRelease, error) {
	return s.fetchGiteeRelease(ctx)
}

// fetchGiteeRelease 读取 Gitee 仓库最新 Release，映射为统一的版本描述。
func (s *Service) fetchGiteeRelease(ctx context.Context) (remoteRelease, error) {
	endpoint := giteeReleaseAPI + giteeRepo + "/releases/latest"
	var release giteeRelease
	if err := getJSON(ctx, endpoint, &release); err != nil {
		return remoteRelease{}, err
	}
	version := strings.TrimSpace(release.TagName)
	// 统一去掉版本号前缀 v，避免 v1.0.0 与 1.0.0 被当成两个版本重复记录。
	version = strings.TrimPrefix(strings.TrimPrefix(version, "v"), "V")
	if version == "" {
		return remoteRelease{}, errors.New("Gitee 未返回版本号（tag_name），请先在仓库创建 Release")
	}
	notes := strings.TrimSpace(release.Body)
	if notes == "" {
		notes = strings.TrimSpace(release.Name)
	}
	published := release.PublishedAt
	if published == nil {
		published = release.CreatedAt
	}
	return remoteRelease{
		Version:     version,
		Notes:       notes,
		DownloadURL: strings.TrimSpace(release.HTMLURL),
		PublishedAt: published,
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

// compareVersions 比较语义化版本号：a>b 返回 1，相等 0，小于 -1。
func compareVersions(a, b string) int {
	pa, pb := splitVersion(a), splitVersion(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var na, nb int
		if i < len(pa) {
			na = pa[i]
		}
		if i < len(pb) {
			nb = pb[i]
		}
		if na > nb {
			return 1
		}
		if na < nb {
			return -1
		}
	}
	return 0
}

func splitVersion(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			n = 0
		}
		out = append(out, n)
	}
	return out
}
