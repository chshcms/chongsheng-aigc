package iam

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// CommitView 仓库最近提交记录。
type CommitView struct {
	Hash        string    `json:"hash"`
	ShortHash   string    `json:"shortHash"`
	Message     string    `json:"message"`
	Author      string    `json:"author"`
	CommittedAt time.Time `json:"committedAt"`
}

// ListCommits 读取 Gitee 公开仓库的最近提交记录。
func (s *Service) ListCommits(ctx context.Context, limit int) ([]CommitView, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	endpoint := fmt.Sprintf("%s%s/commits?per_page=%d", giteeReleaseAPI, giteeRepo, limit)
	var rows []giteeCommit
	if err := getJSON(ctx, endpoint, &rows); err != nil {
		return nil, core.BadRequest("获取提交记录失败: " + err.Error())
	}
	out := make([]CommitView, 0, len(rows))
	for _, item := range rows {
		at, _ := time.Parse(time.RFC3339, item.Commit.Author.Date)
		message := strings.TrimSpace(strings.SplitN(item.Commit.Message, "\n", 2)[0])
		short := item.SHA
		if len(short) > 7 {
			short = short[:7]
		}
		out = append(out, CommitView{
			Hash:        item.SHA,
			ShortHash:   short,
			Message:     message,
			Author:      item.Commit.Author.Name,
			CommittedAt: at,
		})
	}
	return out, nil
}

// giteeCommit Gitee 提交接口返回结构。
type giteeCommit struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message string `json:"message"`
		Author  struct {
			Name string `json:"name"`
			Date string `json:"date"`
		} `json:"author"`
	} `json:"commit"`
}
