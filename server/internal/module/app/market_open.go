package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

// 应用市场后端地址：固定在服务端，不支持通过环境变量覆盖；更换域名只需改这一处。
const marketOpenBaseURL = "https://aigc.chshsaas.net"

const (
	marketOpenMaxBody = 8 << 20
	marketOpenTimeout = 60 * time.Second
)

// MarketProxyResult 转发结果，保持上游状态码与响应体。
type MarketProxyResult struct {
	StatusCode  int
	ContentType string
	Body        []byte
}

// siteDomainOf 取当前请求的站点域名：优先反向代理透传的 X-Forwarded-Host，其次 Host。
func siteDomainOf(forwardedHost, host string) string {
	domain := forwardedHost
	if i := strings.Index(domain, ","); i >= 0 {
		domain = domain[:i]
	}
	domain = strings.TrimSpace(domain)
	if domain == "" {
		domain = strings.TrimSpace(host)
	}
	if h, _, err := net.SplitHostPort(domain); err == nil {
		domain = h
	}
	return domain
}

// ProxyMarket 将前端请求转发到应用市场后端。
// 站点域名直接取当前请求域名，作为 X-Site-Domain 上报，无需后台配置。
func (s *Service) ProxyMarket(
	ctx context.Context,
	method, pathWithQuery, siteDomain, userToken string,
	body []byte,
) (*MarketProxyResult, error) {
	res, err := s.marketCall(ctx, method, pathWithQuery, siteDomain, userToken, body)
	if err != nil {
		return nil, err
	}
	// 市场返回相对下载/支付地址时补全为完整地址，浏览器不在市场域名下也能直接打开。
	res.Body = absolutizeMarketURLs(res.Body)
	return res, nil
}

// marketCall 底层转发：补齐站点域名与市场用户 Token。
func (s *Service) marketCall(
	ctx context.Context,
	method, pathWithQuery, siteDomain, userToken string,
	body []byte,
) (*MarketProxyResult, error) {
	if !strings.HasPrefix(pathWithQuery, "/") {
		pathWithQuery = "/" + pathWithQuery
	}
	req, err := http.NewRequestWithContext(ctx, method, marketOpenBaseURL+pathWithQuery, bytes.NewReader(body))
	if err != nil {
		return nil, core.BadRequest("应用市场请求地址不合法: " + err.Error())
	}
	req.Header.Set("Accept", "application/json")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if domain := strings.TrimSpace(siteDomain); domain != "" {
		req.Header.Set("X-Site-Domain", domain)
	}
	if userToken != "" {
		req.Header.Set("X-User-Token", userToken)
	}
	client := &http.Client{Timeout: marketOpenTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, core.BadRequest("访问应用市场失败: " + err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, marketOpenMaxBody))
	if err != nil {
		return nil, core.BadRequest("读取应用市场响应失败: " + err.Error())
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json; charset=utf-8"
	}
	return &MarketProxyResult{StatusCode: resp.StatusCode, ContentType: contentType, Body: raw}, nil
}

// OpenMarketFileDownload 转发下载请求并返回原始响应，供调用方流式透传。
// 下载文件体积不可控，不设置整体超时，由请求上下文取消控制。
func (s *Service) OpenMarketFileDownload(
	ctx context.Context,
	pathWithQuery, siteDomain, userToken string,
) (*http.Response, error) {
	if !strings.HasPrefix(pathWithQuery, "/") {
		pathWithQuery = "/" + pathWithQuery
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, marketOpenBaseURL+pathWithQuery, nil)
	if err != nil {
		return nil, core.BadRequest("应用市场请求地址不合法: " + err.Error())
	}
	if domain := strings.TrimSpace(siteDomain); domain != "" {
		req.Header.Set("X-Site-Domain", domain)
	}
	if userToken != "" {
		req.Header.Set("X-User-Token", userToken)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, core.BadRequest("访问应用市场失败: " + err.Error())
	}
	return resp, nil
}

// absolutizeMarketURLs 把响应里的相对 download_url / short_url 补全为市场完整地址。
func absolutizeMarketURLs(body []byte) []byte {
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		return body
	}
	walkMarketURLs(payload)
	out, err := json.Marshal(payload)
	if err != nil {
		return body
	}
	return out
}

func walkMarketURLs(node any) {
	switch value := node.(type) {
	case map[string]any:
		for key, item := range value {
			if text, ok := item.(string); ok {
				if (key == "download_url" || key == "short_url" || key == "source_download_url") && strings.HasPrefix(text, "/") {
					value[key] = marketOpenBaseURL + text
					continue
				}
			}
			walkMarketURLs(item)
		}
	case []any:
		for _, item := range value {
			walkMarketURLs(item)
		}
	}
}

// MarketLocalInstallResult 市场安装结果：授权信息 + 本地已安装的应用。
type MarketLocalInstallResult struct {
	License map[string]any `json:"license"`
	App     *View          `json:"app"`
	Action  string         `json:"action"`
}

// InstallFromMarket 从市场安装应用：签发授权码 → 下载版本包 → 解压安装到本框架。
func (s *Service) InstallFromMarket(
	ctx context.Context,
	appID, orderID, siteDomain, userToken string,
) (*MarketLocalInstallResult, error) {
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return nil, core.BadRequest("缺少应用 ID")
	}
	if strings.TrimSpace(userToken) == "" {
		return nil, core.BadRequest("请先登录应用市场")
	}

	// 1. 市场侧安装并签发授权码（免费应用也需先下单，由前端保证）。
	// 带上本实例设备标识，市场侧安装即完成授权激活，开发者中心不再显示未激活。
	deviceID, deviceName := s.deviceIdentity()
	osName, arch := deviceSystemInfo()
	installBody, _ := json.Marshal(map[string]any{
		"app_id": appID, "order_id": strings.TrimSpace(orderID),
		"device_id": deviceID, "device_name": deviceName,
		"device_os": osName, "device_arch": arch,
	})
	res, err := s.marketCall(ctx, http.MethodPost, "/api/open/market/install", siteDomain, userToken, installBody)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		return nil, core.BadRequest(marketErrorMessage(res.Body))
	}
	license := map[string]any{}
	if err := json.Unmarshal(res.Body, &license); err != nil {
		return nil, core.BadRequest("应用市场安装响应格式错误")
	}

	// 2. 取版本包下载地址。
	downloadPath := "/api/open/market/versions/" + url.PathEscape(appID) + "/download"
	dl, err := s.marketCall(ctx, http.MethodGet, downloadPath, siteDomain, userToken, nil)
	if err != nil {
		return nil, err
	}
	if dl.StatusCode >= 300 {
		return nil, core.BadRequest(marketErrorMessage(dl.Body))
	}
	var dlInfo struct {
		DownloadURL string `json:"download_url"`
	}
	if err := json.Unmarshal(dl.Body, &dlInfo); err != nil || strings.TrimSpace(dlInfo.DownloadURL) == "" {
		return nil, core.BadRequest("应用市场未返回安装包下载地址，可能版本包尚未上传")
	}

	// 3. 服务端下载安装包并解压安装。
	// 市场签发的下载链接绑定当前市场用户，需携带同一个 X-User-Token 才能通过校验。
	zipData, err := s.downloadMarketPackage(ctx, resolveMarketURL(dlInfo.DownloadURL), userToken)
	if err != nil {
		return nil, err
	}
	appRow, action, err := s.ImportZip(ctx, zipData, SourceMarket)
	if err != nil {
		return nil, err
	}
	// 同步市场应用作者；新安装（非覆盖升级）时下载市场图标覆盖本地应用封面。
	s.syncMarketMeta(ctx, appRow, appID, siteDomain, userToken, action == "created")
	view, err := s.Get(ctx, appRow.ID)
	if err != nil {
		return nil, err
	}
	// 把市场授权写入平台授权表，并立即联网校验取得签名令牌。
	if err := s.saveMarketLicense(ctx, appRow, license); err != nil {
		return nil, err
	}
	s.refreshMarketLicenseByApp(ctx, appRow.ID)
	return &MarketLocalInstallResult{License: license, App: view, Action: action}, nil
}

// deviceIdentity 返回本实例的稳定设备标识：首次调用生成并同时落盘与落库。
// 文件被误删时优先从数据库恢复原标识，避免设备身份漂移导致市场授权失效。
func (s *Service) deviceIdentity() (string, string) {
	s.deviceMu.Lock()
	defer s.deviceMu.Unlock()
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		host = "chongsheng-aigc"
	}
	dir := s.storageDir()
	idFile := filepath.Join(dir, "instance_id")
	var fileID string
	if data, readErr := os.ReadFile(idFile); readErr == nil {
		fileID = strings.TrimSpace(string(data))
	}
	storedID := s.loadPlatformSetting(settingInstanceID)
	switch {
	case fileID != "":
		// 以文件为准（可能从备份或原机器迁移而来），并补齐数据库记录。
		if fileID != storedID {
			s.savePlatformSetting(settingInstanceID, fileID)
		}
		return fileID, host
	case storedID != "":
		slog.Warn("instance_id missing, restored from database", "instance_id", storedID)
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(idFile, []byte(storedID), 0o644)
		return storedID, host
	default:
		id := "device-" + core.NewID()
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(idFile, []byte(id), 0o644)
		s.savePlatformSetting(settingInstanceID, id)
		return id, host
	}
}

// saveMarketLicense 将市场签发的授权写入平台授权表，来源标记为官方市场。
func (s *Service) saveMarketLicense(ctx context.Context, appRow *App, license map[string]any) error {
	expire, trial := marketLicenseWindow(license)
	key, _ := license["license_key"].(string)
	marketAppID, _ := license["app_id"].(string)
	marketAppID = strings.TrimSpace(marketAppID)
	now := nowUTC()
	var row PlatformLicense
	err := s.platform(ctx).Where("app_id = ?", appRow.ID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row = PlatformLicense{
			ID: core.NewID(), AppID: appRow.ID, AppCode: appRow.Code, MarketAppID: marketAppID,
			Status: LicenseStatusActive, Source: LicenseSourceHub,
			LicenseKey: key, Trial: trial, AcquiredAt: &now, ExpireAt: expire,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := s.platform(ctx).Create(&row).Error; err != nil {
			return core.Internal(err)
		}
		return nil
	}
	if err != nil {
		return core.Internal(err)
	}
	row.Status = LicenseStatusActive
	row.Source = LicenseSourceHub
	row.LicenseKey = key
	if marketAppID != "" {
		row.MarketAppID = marketAppID
	}
	row.Trial = trial
	row.ExpireAt = expire
	row.AcquiredAt = &now
	row.UpdatedAt = now
	if err := s.platform(ctx).Save(&row).Error; err != nil {
		return core.Internal(err)
	}
	return nil
}

// marketLicenseWindow 解析市场授权里的到期时间与试用标记。
func marketLicenseWindow(license map[string]any) (*time.Time, bool) {
	trial := false
	if value, ok := license["trial"].(bool); ok {
		trial = value
	}
	nested, _ := license["license"].(map[string]any)
	if value, ok := nested["is_trial"].(bool); ok && value {
		trial = true
	}
	raw := ""
	// trial_expires_at 为授权到期时间；顶层 expires_at 是令牌租约（24 小时），不能当作授权期限。
	if value, ok := license["trial_expires_at"].(string); ok && strings.TrimSpace(value) != "" {
		raw = value
	}
	if raw == "" {
		if value, ok := nested["expires_at"].(string); ok && strings.TrimSpace(value) != "" {
			raw = value
		}
	}
	if raw == "" {
		return nil, trial
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			utc := parsed.UTC()
			return &utc, trial
		}
	}
	return nil, trial
}

// downloadMarketPackage 服务端下载市场安装包，限制 200MB。
// 市场下载链接绑定签发时的市场用户；仅在请求市场域名时附带 X-User-Token，
// 外部对象存储/CDN 地址不带，避免泄露用户凭证。
func (s *Service) downloadMarketPackage(ctx context.Context, rawURL, userToken string) ([]byte, error) {
	target, err := validateOutboundURL(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, core.BadRequest("安装包下载地址不合法")
	}
	if base, err := url.Parse(marketOpenBaseURL); err == nil &&
		strings.EqualFold(target.Host, base.Host) && strings.TrimSpace(userToken) != "" {
		req.Header.Set("X-User-Token", userToken)
	}
	client := &http.Client{
		Timeout: 2 * time.Minute,
		// 重定向目标同样做 SSRF 校验，避免市场链接跳转到内网地址。
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			_, err := validateOutboundURL(next.Context(), next.URL.String())
			return err
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, core.BadRequest("下载安装包失败: " + err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, marketOpenMaxBody))
		return nil, core.BadRequest(fmt.Sprintf("下载安装包失败（HTTP %d）: %s", resp.StatusCode, marketErrorMessage(body)))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxZipPackageSize+1))
	if err != nil {
		return nil, core.BadRequest("读取安装包失败: " + err.Error())
	}
	if int64(len(data)) > maxZipPackageSize {
		return nil, core.BadRequest("安装包超过 200MB 限制")
	}
	return data, nil
}

const maxMarketIconSize = 5 << 20

// syncMarketMeta 从市场应用详情同步本地元数据：作者始终以市场开发者信息为准；
// syncCover 为 true 时把市场图标下载到本地并覆盖本地应用封面。
// 元数据只是展示增强，获取或下载失败不回滚安装。
func (s *Service) syncMarketMeta(ctx context.Context, appRow *App, appID, siteDomain, userToken string, syncCover bool) {
	detailPath := "/api/open/market/apps/" + url.PathEscape(appID)
	res, err := s.marketCall(ctx, http.MethodGet, detailPath, siteDomain, userToken, nil)
	if err != nil || res.StatusCode >= 300 {
		slog.Warn("fetch market app detail failed", "app_id", appID, "error", err)
		return
	}
	var info struct {
		Icon      string `json:"icon"`
		Developer string `json:"developer"`
		Author    string `json:"author"`
		App       *struct {
			Icon      string `json:"icon"`
			Developer string `json:"developer"`
			Author    string `json:"author"`
		} `json:"app"`
	}
	if err := json.Unmarshal(res.Body, &info); err != nil {
		slog.Warn("parse market app detail failed", "app_id", appID, "error", err)
		return
	}
	icon := strings.TrimSpace(info.Icon)
	author := strings.TrimSpace(info.Developer)
	if author == "" {
		author = strings.TrimSpace(info.Author)
	}
	if info.App != nil {
		if icon == "" {
			icon = strings.TrimSpace(info.App.Icon)
		}
		if author == "" {
			author = strings.TrimSpace(info.App.Developer)
		}
		if author == "" {
			author = strings.TrimSpace(info.App.Author)
		}
	}
	updates := map[string]any{}
	if author != "" {
		updates["author"] = author
	}
	if syncCover && marketIconDownloadable(icon) {
		localURL, err := s.downloadMarketIcon(ctx, appRow.Code, resolveMarketURL(icon), userToken)
		if err != nil {
			slog.Warn("download market app cover failed", "app_id", appID, "code", appRow.Code, "error", err)
		} else {
			updates["cover"] = localURL
		}
	}
	if len(updates) == 0 {
		return
	}
	now := nowUTC()
	updates["updated_at"] = now
	if err := s.platform(ctx).Model(&App{}).Where("id = ?", appRow.ID).Updates(updates).Error; err != nil {
		slog.Warn("save market app meta failed", "app_id", appID, "code", appRow.Code, "error", err)
		return
	}
	if author != "" {
		appRow.Author = author
	}
	if cover, ok := updates["cover"].(string); ok {
		appRow.Cover = cover
	}
	appRow.UpdatedAt = now
}

// marketIconDownloadable 判断市场图标是否为可下载的图片地址。
func marketIconDownloadable(icon string) bool {
	if icon == "" {
		return false
	}
	lower := strings.ToLower(icon)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(icon, "/")
}

// downloadMarketIcon 下载市场图标到本地存储并返回可访问地址。
func (s *Service) downloadMarketIcon(ctx context.Context, code, rawURL, userToken string) (string, error) {
	target, err := validateOutboundURL(ctx, rawURL)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return "", core.BadRequest("应用图标下载地址不合法")
	}
	if base, err := url.Parse(marketOpenBaseURL); err == nil &&
		strings.EqualFold(target.Host, base.Host) && strings.TrimSpace(userToken) != "" {
		req.Header.Set("X-User-Token", userToken)
	}
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(next *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			_, err := validateOutboundURL(next.Context(), next.URL.String())
			return err
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", core.BadRequest("下载应用图标失败: " + err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return "", core.BadRequest(fmt.Sprintf("下载应用图标失败（HTTP %d）", resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMarketIconSize+1))
	if err != nil {
		return "", core.BadRequest("读取应用图标失败: " + err.Error())
	}
	if len(data) == 0 {
		return "", core.BadRequest("应用图标内容为空")
	}
	if int64(len(data)) > maxMarketIconSize {
		return "", core.BadRequest("应用图标超过 5MB 限制")
	}
	ext := marketIconExt(resp.Header.Get("Content-Type"), target.Path, data)
	if ext == "" {
		return "", core.BadRequest("应用图标不是支持的图片格式")
	}
	dir := filepath.Join(s.storageDir(), "app-icons")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", core.Internal(err)
	}
	// 清理同一应用旧的本地图标，避免重复安装残留文件。
	if entries, err := os.ReadDir(dir); err == nil {
		prefix := code + "-"
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
				_ = os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
	name := code + "-" + core.NewID() + ext
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return "", core.Internal(err)
	}
	return "/storage/app-icons/" + name, nil
}

// marketIconExt 结合响应类型、文件头与地址后缀确定图片扩展名，无法识别返回空。
func marketIconExt(contentType, urlPath string, data []byte) string {
	sniff := strings.ToLower(http.DetectContentType(data))
	if strings.HasPrefix(sniff, "text/html") {
		return ""
	}
	if ext := iconExtByMedia(strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))); ext != "" {
		return ext
	}
	if ext := iconExtByMedia(strings.TrimSpace(strings.Split(sniff, ";")[0])); ext != "" {
		return ext
	}
	return iconExtByPath(filepath.Ext(urlPath))
}

func iconExtByMedia(media string) string {
	switch media {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/svg+xml":
		return ".svg"
	case "image/x-icon", "image/vnd.microsoft.icon":
		return ".ico"
	case "image/avif":
		return ".avif"
	}
	return ""
}

func iconExtByPath(ext string) string {
	switch strings.ToLower(ext) {
	case ".png", ".gif", ".webp", ".svg", ".ico", ".avif":
		return strings.ToLower(ext)
	case ".jpg", ".jpeg":
		return ".jpg"
	}
	return ""
}

// isForbiddenIP 判断地址是否属于不应由服务端主动访问的范围。
func isForbiddenIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

// validateOutboundURL 校验服务端主动下载地址：仅允许 http/https，
// 禁止内嵌账号密码，并解析 DNS 拒绝回环/内网/链路本地目标（SSRF 防护）。
func validateOutboundURL(ctx context.Context, raw string) (*url.URL, error) {
	target, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || target.Host == "" {
		return nil, core.BadRequest("安装包下载地址不合法")
	}
	if target.Scheme != "http" && target.Scheme != "https" {
		return nil, core.BadRequest("安装包下载地址仅支持 http/https")
	}
	if target.User != nil {
		return nil, core.BadRequest("安装包下载地址不能包含账号密码")
	}
	host := strings.TrimSuffix(strings.ToLower(target.Hostname()), ".")
	if host == "" {
		return nil, core.BadRequest("安装包下载地址不合法")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isForbiddenIP(ip) {
			return nil, core.BadRequest("安装包下载地址指向内网，已拒绝")
		}
		return target, nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
	if err != nil || len(addrs) == 0 {
		return nil, core.BadRequest("安装包下载地址无法解析")
	}
	for _, addr := range addrs {
		if isForbiddenIP(addr.IP) {
			return nil, core.BadRequest("安装包下载地址指向内网，已拒绝")
		}
	}
	return target, nil
}

// resolveMarketURL 相对地址按市场根地址补全。
func resolveMarketURL(raw string) string {
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	return marketOpenBaseURL + "/" + strings.TrimPrefix(raw, "/")
}

// marketErrorMessage 提取市场错误信息。
func marketErrorMessage(body []byte) string {
	var payload struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err == nil {
		if payload.Error != "" {
			return payload.Error
		}
		if payload.Message != "" {
			return payload.Message
		}
	}
	return "应用市场返回错误"
}

// 市场应用版本检查缓存：仅记录版本号与检查时间，列表查询直接读缓存，避免每次打开页面访问市场。
const (
	settingMarketVersionCache = "app_market_versions_cache"
	marketVersionCacheTTL     = 6 * time.Hour
)

type marketVersionCache struct {
	CheckedAt time.Time         `json:"checkedAt"`
	Versions  map[string]string `json:"versions"`
}

func (s *Service) loadMarketVersionCache() marketVersionCache {
	cache := marketVersionCache{Versions: map[string]string{}}
	raw := s.loadPlatformSetting(settingMarketVersionCache)
	if raw == "" {
		return cache
	}
	if err := json.Unmarshal([]byte(raw), &cache); err != nil {
		return marketVersionCache{Versions: map[string]string{}}
	}
	if cache.Versions == nil {
		cache.Versions = map[string]string{}
	}
	return cache
}

// CheckMarketVersions 检查市场应用最新版本：force=false 时 6 小时内直接返回缓存，不重复请求市场。
// 返回值 refreshed 表示本次是否真正访问了应用市场并刷新了缓存。
func (s *Service) CheckMarketVersions(ctx context.Context, force bool) (marketVersionCache, bool, error) {
	cache := s.loadMarketVersionCache()
	if !force && !cache.CheckedAt.IsZero() && time.Since(cache.CheckedAt) < marketVersionCacheTTL {
		return cache, false, nil
	}
	refreshed, err := s.refreshMarketVersions(ctx)
	if err != nil {
		return cache, false, err
	}
	return refreshed, true, nil
}

func (s *Service) refreshMarketVersions(ctx context.Context) (marketVersionCache, error) {
	s.marketVerMu.Lock()
	defer s.marketVerMu.Unlock()
	cache := s.loadMarketVersionCache()
	var ids []string
	if err := s.platform(ctx).Model(&PlatformLicense{}).
		Where("market_app_id <> ''").Distinct().Pluck("market_app_id", &ids).Error; err != nil {
		return cache, core.Internal(err)
	}
	failed := 0
	lastErr := ""
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		latest, err := s.fetchMarketLatestVersion(ctx, id)
		if err != nil {
			failed++
			lastErr = err.Error()
			slog.Warn("fetch market app latest version failed", "marketAppId", id, "error", err)
			continue
		}
		cache.Versions[id] = latest
	}
	if len(ids) > 0 && failed == len(ids) {
		return cache, core.BadRequest("检查应用市场更新失败: " + lastErr)
	}
	cache.CheckedAt = nowUTC()
	if raw, err := json.Marshal(cache); err == nil {
		s.savePlatformSetting(settingMarketVersionCache, string(raw))
	}
	return cache, nil
}

// fetchMarketLatestVersion 查询市场应用的已发布版本列表并取最高版本号。
func (s *Service) fetchMarketLatestVersion(ctx context.Context, marketAppID string) (string, error) {
	path := "/api/open/market/apps/" + url.PathEscape(marketAppID) + "/versions"
	res, err := s.marketCall(ctx, http.MethodGet, path, "", "", nil)
	if err != nil {
		return "", err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("market status %d: %s", res.StatusCode, marketErrorMessage(res.Body))
	}
	// 市场版本接口直接返回 {app_id, versions:[...]}；同时兼容外层包一层 data 的返回。
	var payload struct {
		Versions []struct {
			Version string `json:"version"`
			Status  string `json:"status"`
		} `json:"versions"`
		Data struct {
			Versions []struct {
				Version string `json:"version"`
				Status  string `json:"status"`
			} `json:"versions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(res.Body, &payload); err != nil {
		return "", fmt.Errorf("parse market versions: %w", err)
	}
	items := append(payload.Versions, payload.Data.Versions...)
	latest := ""
	for _, item := range items {
		version := strings.TrimSpace(item.Version)
		if version == "" {
			continue
		}
		if item.Status != "" && item.Status != "published" {
			continue
		}
		if latest == "" || versionLess(latest, version) {
			latest = version
		}
	}
	if latest == "" {
		return "", errors.New("market app has no published version")
	}
	return latest, nil
}
