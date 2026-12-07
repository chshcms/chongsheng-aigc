package storage

import (
	"context"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// TenantObjectPath 生成带租户命名空间的对象路径：
// tenants/{tenantId}/{module}/{yyyyMM}/{fileId}.{ext}；平台上下文为 platform/{module}/...
func TenantObjectPath(ctx context.Context, module, fileID, ext string) string {
	prefix := "platform"
	if tc := core.TenantFrom(ctx); tc != nil && tc.ID != "" {
		prefix = "tenants/" + tc.ID
	}
	month := time.Now().UTC().Format("200601")
	ext = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".")
	id := strings.Trim(fileID, "/")
	if ext != "" {
		id += "." + ext
	}
	parts := []string{prefix}
	if m := strings.Trim(module, "/"); m != "" {
		parts = append(parts, m)
	}
	parts = append(parts, month, id)
	return strings.Join(parts, "/")
}
