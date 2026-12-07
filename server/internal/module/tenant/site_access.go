package tenant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

type miniTokenEntry struct {
	Token   string
	Expires time.Time
}

var (
	miniTokenMu    sync.Mutex
	miniTokenCache = map[string]miniTokenEntry{}
)

// PrimarySiteURL 返回当前租户主域名访问地址，用于生成 H5 链接与二维码。
func (s *Service) PrimarySiteURL(ctx context.Context) (string, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return "", core.TenantRequired()
	}
	var domain Domain
	q := s.db.WithContext(ctx).Where("tenant_id = ?", tc.ID)
	if err := q.Order("is_primary DESC, created_at ASC").First(&domain).Error; err != nil {
		return "", nil
	}
	host := strings.TrimRight(strings.TrimSpace(domain.Domain), "/")
	if host == "" {
		return "", nil
	}
	if !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
		host = "https://" + host
	}
	return host, nil
}

// MiniAppCode 调用微信接口生成小程序码（getwxacodeunlimit）。
func (s *Service) MiniAppCode(ctx context.Context, page, scene string) ([]byte, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	cfg, err := s.loadMiniAppConfig(ctx, tc.ID)
	if err != nil {
		return nil, err
	}
	appID := strings.TrimSpace(cfg.AppID)
	secret := strings.TrimSpace(cfg.AppSecret)
	if appID == "" || secret == "" {
		return nil, core.BadRequest("请先在站点设置中配置小程序 AppID 与 AppSecret")
	}
	token, err := miniAccessToken(appID, secret)
	if err != nil {
		return nil, core.BadRequest(err.Error())
	}
	payload, _ := json.Marshal(map[string]any{
		"scene":       scene,
		"page":        page,
		"check_path":  false,
		"env_version": "release",
		"width":       430,
	})
	req, err := http.NewRequest(http.MethodPost,
		"https://api.weixin.qq.com/wxa/getwxacodeunlimit?access_token="+url.QueryEscape(token),
		bytes.NewReader(payload))
	if err != nil {
		return nil, core.Internal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, core.BadRequest("调用微信小程序码接口失败：" + err.Error())
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, core.Internal(err)
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "image") {
		return body, nil
	}
	var failure struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	_ = json.Unmarshal(body, &failure)
	if failure.ErrMsg == "" {
		failure.ErrMsg = "未知错误"
	}
	return nil, core.BadRequest(fmt.Sprintf("微信小程序码生成失败(%d)：%s", failure.ErrCode, failure.ErrMsg))
}

func miniAccessToken(appID, secret string) (string, error) {	key := appID + "|" + secret
	miniTokenMu.Lock()
	if entry, ok := miniTokenCache[key]; ok && time.Now().Before(entry.Expires) {
		miniTokenMu.Unlock()
		return entry.Token, nil
	}
	miniTokenMu.Unlock()

	endpoint := "https://api.weixin.qq.com/cgi-bin/token?grant_type=client_credential&appid=" +
		url.QueryEscape(appID) + "&secret=" + url.QueryEscape(secret)
	client := &http.Client{Timeout: 12 * time.Second}
	resp, err := client.Get(endpoint)
	if err != nil {
		return "", errors.New("获取微信 access_token 失败：" + err.Error())
	}
	defer resp.Body.Close()
	var result struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", errors.New("解析微信 access_token 响应失败")
	}
	if result.AccessToken == "" {
		return "", fmt.Errorf("获取微信 access_token 失败(%d)：%s", result.ErrCode, result.ErrMsg)
	}
	ttl := time.Duration(result.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	miniTokenMu.Lock()
	miniTokenCache[key] = miniTokenEntry{Token: result.AccessToken, Expires: time.Now().Add(ttl - 5*time.Minute)}
	miniTokenMu.Unlock()
	return result.AccessToken, nil
}

// ResolveMiniAppPhone 用小程序 getPhoneNumber 返回的 code 换取手机号。
// 复用站点「小程序设置」中配置的 AppID / AppSecret。
func (s *Service) ResolveMiniAppPhone(ctx context.Context, code string) (string, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return "", core.TenantRequired()
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return "", core.BadRequest("缺少手机号授权凭证")
	}
	cfg, err := s.loadMiniAppConfig(ctx, tc.ID)
	if err != nil {
		return "", err
	}
	appID := strings.TrimSpace(cfg.AppID)
	secret := strings.TrimSpace(cfg.AppSecret)
	if appID == "" || secret == "" {
		return "", core.BadRequest("请先在站点设置中配置小程序 AppID 与 AppSecret")
	}
	token, err := miniAccessToken(appID, secret)
	if err != nil {
		return "", core.BadRequest(err.Error())
	}
	payload, _ := json.Marshal(map[string]any{"code": code})
	req, err := http.NewRequest(http.MethodPost,
		"https://api.weixin.qq.com/wxa/business/getuserphonenumber?access_token="+url.QueryEscape(token),
		bytes.NewReader(payload))
	if err != nil {
		return "", core.Internal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		return "", core.BadRequest("调用微信手机号接口失败：" + err.Error())
	}
	defer resp.Body.Close()
	var result struct {
		ErrCode   int    `json:"errcode"`
		ErrMsg    string `json:"errmsg"`
		PhoneInfo struct {
			PhoneNumber     string `json:"phoneNumber"`
			PurePhoneNumber string `json:"purePhoneNumber"`
		} `json:"phone_info"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", core.BadRequest("解析微信手机号响应失败")
	}
	phone := strings.TrimSpace(result.PhoneInfo.PurePhoneNumber)
	if phone == "" {
		phone = strings.TrimSpace(result.PhoneInfo.PhoneNumber)
	}
	if phone == "" {
		errMsg := result.ErrMsg
		if errMsg == "" {
			errMsg = "未知错误"
		}
		return "", core.BadRequest(fmt.Sprintf("获取微信手机号失败(%d)：%s", result.ErrCode, errMsg))
	}
	return phone, nil
}
