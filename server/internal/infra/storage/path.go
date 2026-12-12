package storage

import (
	"context"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// IsPlatformContext 是否为平台后台自身发起的请求（平台账号且未模拟租户）。
// 平台上传与平台生成的资产应使用平台存储配置，不落到默认租户的 OSS 上。
func IsPlatformContext(ctx context.Context) bool {
	auth := core.AuthFrom(ctx)
	if auth == nil || auth.SubjectType != core.SubjectPlatform {
		return false
	}
	return strings.TrimSpace(auth.TenantID) == ""
}

// ObjectTenantID 从对象路径前缀解析所属租户：tenants/{id}/... 与 plugins/{id}/...；
// 平台对象（platform/...）与无法识别的历史路径返回空串。
func ObjectTenantID(path string) string {
	parts := strings.Split(strings.Trim(strings.TrimSpace(path), "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	switch parts[0] {
	case "tenants", "plugins":
		return parts[1]
	}
	return ""
}

// MediaURL 返回稳定的中转访问地址：数据库只保存对象路径，由 /api/media 按当前存储配置实时跳转，
// 避免云存储预签名地址过期后无法访问。
func MediaURL(path string) string {
	p := strings.Trim(strings.TrimSpace(path), "/")
	if p == "" {
		return ""
	}
	return "/api/media/" + p
}

// TenantObjectPath 生成带租户命名空间的对象路径：
// tenants/{tenantId}/{module}/{yyyyMM}/{fileId}.{ext}；平台上下文为 platform/{module}/...
func TenantObjectPath(ctx context.Context, module, fileID, ext string) string {
	prefix := "platform"
	if !IsPlatformContext(ctx) {
		if tc := core.TenantFrom(ctx); tc != nil && tc.ID != "" {
			prefix = "tenants/" + tc.ID
		}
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
