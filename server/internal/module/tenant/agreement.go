package tenant

import (
	"fmt"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
)

const (
	maxAgreements            = 20
	maxAgreementContentBytes = 20000
)

// 内置协议默认正文：站点未配置时直接下发，避免 C 端协议页空白。
const (
	defaultTermsContent = "欢迎使用本平台提供的 AI 创作服务，使用前请仔细阅读并同意本协议。\n" +
		"一、您应保证账号信息真实、有效，并对账号下的全部行为负责。\n" +
		"二、您上传、生成或发布的内容不得违反法律法规与公序良俗，不得侵犯他人合法权益。\n" +
		"三、平台可能根据服务需要调整功能或条款，重大变更将提前公告。\n" +
		"四、如您不同意本协议，请停止使用本服务。"
	defaultPrivacyContent = "我们仅在提供服务的必要范围内收集账号、联系方式和创作内容等信息。\n" +
		"一、收集的信息用于账号登录、内容生成、服务改进与安全保障。\n" +
		"二、除法律法规要求或经您授权外，我们不会向第三方提供您的个人信息。\n" +
		"三、您可以通过账号设置管理个人信息，或联系我们申请导出、删除。\n" +
		"四、我们采用加密存储、访问控制等措施保护您的信息安全。"
)

// 内置协议：用户协议、隐私政策与充值协议固定存在，后台不可删除，C 端可直接使用
// /agreements/terms、/agreements/privacy、/agreements/payment 固定路由访问。
var builtinAgreements = []struct{ Key, Title, Content string }{
	{Key: "terms", Title: "用户协议", Content: defaultTermsContent},
	{Key: "privacy", Title: "隐私政策", Content: defaultPrivacyContent},
	{Key: "payment", Title: "充值协议"},
}

func isBuiltinAgreementKey(key string) bool {
	for _, item := range builtinAgreements {
		if item.Key == key {
			return true
		}
	}
	return false
}

// withBuiltinAgreements 补齐缺失的内置协议（正文为空时 C 端使用默认文本）。
func withBuiltinAgreements(list []Agreement) []Agreement {
	out := append([]Agreement{}, list...)
	for _, builtin := range builtinAgreements {
		found := false
		for i := range out {
			if out[i].Key != builtin.Key {
				continue
			}
			// 站点保留了内置协议但正文为空时，下发默认正文。
			if strings.TrimSpace(out[i].Title) == "" {
				out[i].Title = builtin.Title
			}
			if strings.TrimSpace(out[i].Content) == "" {
				out[i].Content = builtin.Content
			}
			found = true
			break
		}
		if !found {
			out = append(out, Agreement{Key: builtin.Key, Title: builtin.Title, Content: builtin.Content})
		}
	}
	return out
}

// siteAgreements 返回站点协议列表，兼容早期的单协议字段，并始终包含内置协议。
func siteAgreements(cfg SiteConfig) []Agreement {
	if len(cfg.Agreements) > 0 {
		return withBuiltinAgreements(cfg.Agreements)
	}
	return withBuiltinAgreements([]Agreement{
		{Key: "terms", Title: "用户协议", Content: strings.TrimSpace(cfg.TermsContent)},
		{Key: "privacy", Title: "隐私政策", Content: strings.TrimSpace(cfg.PrivacyContent)},
	})
}

// normalizeAgreements 清洗协议列表：去空项、补协议标识、限制数量与正文长度，
// 并强制保留内置协议（不可删除）。
func normalizeAgreements(in []Agreement) ([]Agreement, error) {
	out := make([]Agreement, 0, len(in))
	seen := make(map[string]bool, len(in))
	for i, item := range in {
		title := strings.TrimSpace(item.Title)
		content := strings.TrimSpace(item.Content)
		if title == "" && content == "" {
			continue
		}
		if title == "" {
			return nil, core.BadRequest("协议名称不能为空")
		}
		if len(content) > maxAgreementContentBytes {
			return nil, core.BadRequest("协议正文过长，单个协议不超过 20000 字")
		}
		key := strings.TrimSpace(item.Key)
		// 老数据或手工录入的内置协议按名称归一到固定标识。
		if key == "" || (isBuiltinAgreementKey(key) && seen[key]) {
			if !seen["terms"] && (strings.Contains(title, "用户协议") || strings.Contains(title, "服务协议")) {
				key = "terms"
			} else if !seen["privacy"] && strings.Contains(title, "隐私政策") {
				key = "privacy"
			}
		}
		if key == "" || seen[key] {
			key = fmt.Sprintf("agreement-%d", i+1)
			for seen[key] {
				key += "x"
			}
		}
		seen[key] = true
		out = append(out, Agreement{Key: key, Title: title, Content: content})
		if len(out) > maxAgreements {
			return nil, core.BadRequest("协议数量不能超过 20 个")
		}
	}
	return withBuiltinAgreements(out), nil
}
