package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// 授权防护参数：
//   - 每 6 小时向市场续签一次授权令牌；
//   - 离线宽限期 72 小时，超过后必须联网校验，否则授权失效；
//   - 允许 5 分钟时钟误差，超出即判定为时间回拨，授权失效。
const (
	marketLicenseRefreshInterval = 30 * time.Minute
	marketLicenseOfflineGrace    = 12 * time.Hour
	marketLicenseClockSkew       = 5 * time.Minute
	marketLicensePubKeyFile      = "market_license_pubkey"
	marketDeviceKeyFile          = "market_device_key"
)

// activationTokenClaims 市场签发的授权令牌载荷（Ed25519 签名，v2）。
type activationTokenClaims struct {
	LicenseID string `json:"l"`
	AppID     string `json:"a"`
	UserID    int64  `json:"u"`
	DeviceID  string `json:"d"`
	IssuedAt  int64  `json:"i"`
	ExpiresAt int64  `json:"e"`
}

// licenseUsable 判断平台授权当前是否可用：状态、到期时间、防时间回拨、签名令牌与离线宽限。
func (s *Service) licenseUsable(row PlatformLicense) bool {
	if row.Status != LicenseStatusActive {
		return false
	}
	now := time.Now().UTC()
	if row.ExpireAt != nil && !row.ExpireAt.After(now) {
		return false
	}
	// 防时间回拨：本地记录的最后校验时间只增不减，当前时间明显早于它即为回拨。
	if row.LastSeenAt != nil && now.Add(marketLicenseClockSkew).Before(row.LastSeenAt.UTC()) {
		return false
	}
	// 自建/离线授权不参与市场校验。
	// 官方 Registry 下发的应用同样没有 license_key，属于市场目录授权的合法形态，
	// 不能仅凭空 key 判无效；真正能改库伪造授权的前提已是数据库写权限（全量失陷）。
	if row.Source != LicenseSourceHub || strings.TrimSpace(row.LicenseKey) == "" {
		return true
	}
	// 优先使用市场签名的令牌做本地验签，改库无法伪造有效令牌。
	// 已持有 v2 令牌且公钥已就绪时，验签/设备/时间任一不通过即判定无效，避免换设备或篡改。
	if strings.HasPrefix(strings.TrimSpace(row.ActivationToken), "v2.") && len(s.cachedMarketPublicKey()) > 0 {
		return s.verifyActivationToken(row, now)
	}
	// 令牌无法本地验签时（如市场尚未升级到 v2），退化为“最近一次成功联网校验 + 离线宽限”。
	if row.VerifiedAt != nil {
		verified := row.VerifiedAt.UTC()
		if verified.After(now.Add(marketLicenseClockSkew)) {
			return false
		}
		return now.Sub(verified) <= marketLicenseOfflineGrace
	}
	// 升级过渡：存量授权从未校验过，从取得时间起给一次宽限，等待后台校验。
	if row.AcquiredAt != nil {
		acquired := row.AcquiredAt.UTC()
		if acquired.After(now.Add(marketLicenseClockSkew)) {
			return false
		}
		return now.Sub(acquired) <= marketLicenseOfflineGrace
	}
	return false
}

// verifyActivationToken 用市场公钥校验 v2 授权令牌，并绑定应用、设备与签发时间。
func (s *Service) verifyActivationToken(row PlatformLicense, now time.Time) bool {
	token := strings.TrimSpace(row.ActivationToken)
	if token == "" {
		return false
	}
	key := s.cachedMarketPublicKey()
	if len(key) == 0 {
		return false
	}
	claims, ok := parseActivationToken(token, key)
	if !ok || claims.AppID == "" || claims.DeviceID == "" || claims.IssuedAt <= 0 {
		return false
	}
	// 市场应用 ID 与本地应用 ID 是两套体系；优先用市场 ID 匹配。
	// 旧数据尚未回填 MarketAppID 时跳过该比较，令牌仍受签名、设备与时间约束。
	if row.MarketAppID != "" && claims.AppID != row.MarketAppID {
		return false
	}
	deviceID, _ := s.deviceIdentity()
	if claims.DeviceID != deviceID {
		return false
	}
	issued := time.Unix(claims.IssuedAt, 0).UTC()
	// 当前时间早于签发时间，说明系统时间被回拨，授权立即失效。
	if now.Add(marketLicenseClockSkew).Before(issued) {
		return false
	}
	// 令牌超过离线宽限期未续签，同样视为失效。
	if claims.ExpiresAt > 0 && !time.Unix(claims.ExpiresAt, 0).UTC().After(now) {
		return false
	}
	return now.Sub(issued) <= marketLicenseOfflineGrace
}

// parseActivationToken 解析并验签 v2 令牌：v2.<base64url(payload)>.<base64url(sig)>。
func parseActivationToken(token string, key ed25519.PublicKey) (*activationTokenClaims, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "v2" {
		return nil, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, false
	}
	if !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), sig) {
		return nil, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, false
	}
	var claims activationTokenClaims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, false
	}
	return &claims, true
}

// marketPublicKey 读取市场公钥：优先内存缓存，其次本地缓存文件，最后联网拉取并落盘。
func (s *Service) marketPublicKey(ctx context.Context) (ed25519.PublicKey, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	if len(s.pubKey) > 0 {
		return s.pubKey, nil
	}
	path := filepath.Join(s.storageDir(), marketLicensePubKeyFile)
	if data, err := os.ReadFile(path); err == nil {
		if key, decodeErr := decodeMarketPublicKey(strings.TrimSpace(string(data))); decodeErr == nil {
			s.pubKey = key
			return key, nil
		}
	}
	key, err := s.fetchMarketPublicKey(ctx)
	if err != nil {
		return nil, err
	}
	s.pubKey = key
	_ = os.MkdirAll(s.storageDir(), 0o755)
	_ = os.WriteFile(path, []byte(base64.RawURLEncoding.EncodeToString(key)), 0o644)
	return key, nil
}

func (s *Service) cachedMarketPublicKey() ed25519.PublicKey {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	return s.pubKey
}

// fetchMarketPublicKey 从市场开放接口拉取 Ed25519 公钥。
func (s *Service) fetchMarketPublicKey(ctx context.Context) (ed25519.PublicKey, error) {
	res, err := s.marketCall(ctx, http.MethodGet, "/api/market/licenses/public-key", "", "", nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, core.BadRequest(fmt.Sprintf("应用市场公钥接口不可用（HTTP %d）", res.StatusCode))
	}
	var payload struct {
		Algorithm string `json:"algorithm"`
		PublicKey string `json:"public_key"`
	}
	if err := json.Unmarshal(res.Body, &payload); err != nil {
		return nil, core.BadRequest("应用市场公钥响应格式错误")
	}
	if payload.Algorithm != "" && payload.Algorithm != "ed25519" {
		return nil, core.BadRequest("应用市场公钥算法不受支持")
	}
	return decodeMarketPublicKey(payload.PublicKey)
}

func decodeMarketPublicKey(raw string) (ed25519.PublicKey, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, core.BadRequest("应用市场公钥为空")
	}
	for _, encoding := range []*base64.Encoding{base64.RawURLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if data, err := encoding.DecodeString(raw); err == nil && len(data) == ed25519.PublicKeySize {
			return ed25519.PublicKey(data), nil
		}
	}
	return nil, core.BadRequest("应用市场公钥格式无效")
}

// StartLicenseGuard 启动授权守护：启动时立即联网校验一次，此后按固定周期续签。
func (s *Service) StartLicenseGuard(ctx context.Context) {
	if _, err := s.marketPublicKey(ctx); err != nil {
		slog.Warn("load market license public key failed", "error", err)
	}
	go func() {
		s.RefreshMarketLicenses(ctx)
		ticker := time.NewTicker(marketLicenseRefreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.RefreshMarketLicenses(ctx)
			}
		}
	}()
}

// RefreshMarketLicenses 联网校验全部市场授权并续签令牌；网络异常时保留本地状态，由离线宽限兜底。
func (s *Service) RefreshMarketLicenses(ctx context.Context) {
	ctx = core.WithPlatform(ctx)
	// 公钥尚未就绪时重试拉取，便于市场升级后无需重启即可启用 v2 验签。
	if len(s.cachedMarketPublicKey()) == 0 {
		if _, err := s.marketPublicKey(ctx); err != nil {
			slog.Warn("load market license public key failed", "error", err)
		}
	}
	var rows []PlatformLicense
	if err := s.db.WithContext(ctx).Where("source = ? AND license_key <> ''", LicenseSourceHub).Find(&rows).Error; err != nil {
		slog.Warn("query market licenses failed", "error", err)
		return
	}
	for i := range rows {
		s.refreshMarketLicense(ctx, &rows[i])
	}
}

// fetchMarketLicenseNonce 取市场一次性随机数，用于设备私钥签名校验。
func (s *Service) fetchMarketLicenseNonce(ctx context.Context, licenseKey, deviceID string) (string, error) {
	body, _ := json.Marshal(map[string]string{"license_key": licenseKey, "device_id": deviceID})
	res, err := s.marketCall(ctx, http.MethodPost, "/api/market/licenses/nonce", "", "", body)
	if err != nil {
		return "", err
	}
	if res.StatusCode != http.StatusOK {
		return "", core.BadRequest(marketErrorMessage(res.Body))
	}
	var payload struct {
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(res.Body, &payload); err != nil || strings.TrimSpace(payload.Nonce) == "" {
		return "", core.BadRequest("应用市场随机数响应格式错误")
	}
	return strings.TrimSpace(payload.Nonce), nil
}

// marketDeviceKey 读取本实例设备私钥；不存在时生成并落盘，供市场挑战应答校验。
// 私钥使用与本机绑定的密钥加密，复制 data/storage 到其他机器无法解密使用。
// 同时把密文落库：文件被误删时可恢复同一把私钥，避免市场判定设备公钥不匹配。
func (s *Service) marketDeviceKey() (ed25519.PrivateKey, error) {
	s.deviceMu.Lock()
	defer s.deviceMu.Unlock()
	path := filepath.Join(s.storageDir(), marketDeviceKeyFile)
	decode := func(raw []byte) ed25519.PrivateKey {
		if len(raw) == 0 {
			return nil
		}
		plain := openDeviceSecret(raw)
		if plain == nil {
			return nil
		}
		decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(plain)))
		if err != nil || len(decoded) != ed25519.PrivateKeySize {
			return nil
		}
		return ed25519.PrivateKey(decoded)
	}
	if data, err := os.ReadFile(path); err == nil {
		if priv := decode(data); priv != nil {
			return priv, nil
		}
	}
	if stored := s.loadPlatformSetting(settingMarketDeviceKey); stored != "" {
		if priv := decode([]byte(stored)); priv != nil {
			if err := os.MkdirAll(s.storageDir(), 0o755); err == nil {
				_ = os.WriteFile(path, []byte(stored), 0o600)
			}
			slog.Warn("market_device_key missing, restored from database")
			return priv, nil
		}
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.storageDir(), 0o755); err != nil {
		return nil, err
	}
	sealed := sealDeviceSecret([]byte(base64.RawURLEncoding.EncodeToString(priv)))
	if sealed == nil {
		return nil, fmt.Errorf("设备密钥加密失败")
	}
	if err := os.WriteFile(path, sealed, 0o600); err != nil {
		return nil, err
	}
	s.savePlatformSetting(settingMarketDeviceKey, string(sealed))
	return priv, nil
}

// 设备密钥加密：与本机 machine-id/MachineGuid 绑定，复制存储目录到其他机器无法解密。
const deviceSecretPrefix = "cslic3:"

func deviceMachineKey() []byte {
	var id string
	for _, path := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if data, err := os.ReadFile(path); err == nil {
			if v := strings.TrimSpace(string(data)); v != "" {
				id = v
				break
			}
		}
	}
	if id == "" {
		if out, err := exec.Command("reg", "query", `HKLM\SOFTWARE\Microsoft\Cryptography`, "/v", "MachineGuid").Output(); err == nil {
			fields := strings.Fields(string(out))
			if len(fields) >= 3 {
				id = fields[len(fields)-1]
			}
		}
	}
	if id == "" {
		// 容器内可能没有 machine-id，退回实例标识（随存储卷持久化，与插件侧保持一致）。
		var candidates []string
		if root := strings.TrimSpace(os.Getenv("CS_STORAGE_ROOT")); root != "" {
			candidates = append(candidates, filepath.Join(root, "instance_id"))
		}
		candidates = append(candidates, filepath.Join("data", "storage", "instance_id"))
		for _, path := range candidates {
			if data, err := os.ReadFile(path); err == nil {
				if v := strings.TrimSpace(string(data)); v != "" {
					id = v
					break
				}
			}
		}
	}
	if id == "" {
		if host, err := os.Hostname(); err == nil {
			id = strings.TrimSpace(host)
		}
	}
	sum := sha256.Sum256([]byte("cs-license-v3|" + id + "|market-device"))
	return sum[:]
}

func sealDeviceSecret(plain []byte) []byte {
	block, err := aes.NewCipher(deviceMachineKey())
	if err != nil {
		return nil
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil
	}
	return []byte(deviceSecretPrefix + base64.RawURLEncoding.EncodeToString(gcm.Seal(nonce, nonce, plain, nil)))
}

func openDeviceSecret(raw []byte) []byte {
	text := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(text, deviceSecretPrefix) {
		return raw
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(text, deviceSecretPrefix))
	if err != nil {
		return nil
	}
	block, err := aes.NewCipher(deviceMachineKey())
	if err != nil {
		return nil
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(data) < gcm.NonceSize() {
		return nil
	}
	plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return nil
	}
	return plain
}

// deviceSystemInfo 返回设备系统展示名与架构，仅用于市场后台展示与按设备查看，不参与授权校验。
func deviceSystemInfo() (string, string) {
	return deviceOSName(), runtime.GOARCH
}

// deviceOSName 采集可读的系统名称：Windows 取注册表产品名与版本，Linux 取 os-release。
func deviceOSName() string {
	switch runtime.GOOS {
	case "windows":
		name := windowsRegValue(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "ProductName")
		version := windowsRegValue(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "DisplayVersion")
		if name != "" {
			if version != "" {
				return name + " " + version
			}
			return name
		}
		return "Windows"
	case "linux":
		if data, err := os.ReadFile("/etc/os-release"); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if !strings.HasPrefix(line, "PRETTY_NAME=") {
					continue
				}
				value := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "PRETTY_NAME=")), `"`)
				if value != "" {
					return value
				}
			}
		}
		return "Linux"
	case "darwin":
		return "macOS"
	}
	return runtime.GOOS
}

// windowsRegValue 读取注册表字符串值；reg query 输出形如 "    ProductName    REG_SZ    Windows 10 Pro"。
func windowsRegValue(path, name string) string {
	out, err := exec.Command("reg", "query", path, "/v", name).Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if !strings.Contains(line, name) {
			continue
		}
		idx := strings.Index(line, "REG_")
		if idx < 0 {
			continue
		}
		rest := line[idx:]
		if space := strings.IndexAny(rest, " \t"); space >= 0 {
			return strings.TrimSpace(rest[space:])
		}
	}
	return ""
}

// refreshMarketLicenseByApp 安装完成后立即校验单个应用授权，拿到签名令牌。
func (s *Service) refreshMarketLicenseByApp(ctx context.Context, appID string) {
	ctx = core.WithPlatform(ctx)
	var row PlatformLicense
	if err := s.db.WithContext(ctx).Where("app_id = ?", appID).First(&row).Error; err != nil {
		return
	}
	s.refreshMarketLicense(ctx, &row)
}

// refreshMarketLicense 校验单个授权并在成功后落盘签名令牌、校验时间与单调时间水位。
func (s *Service) refreshMarketLicense(ctx context.Context, row *PlatformLicense) {
	if row == nil || strings.TrimSpace(row.LicenseKey) == "" {
		return
	}
	deviceID, _ := s.deviceIdentity()
	nonce, err := s.fetchMarketLicenseNonce(ctx, row.LicenseKey, deviceID)
	if err != nil {
		slog.Warn("market license nonce failed", "app", row.AppCode, "error", err)
		return
	}
	privateKey, err := s.marketDeviceKey()
	if err != nil {
		slog.Warn("load market device key failed", "error", err)
		return
	}
	signature := base64.RawURLEncoding.EncodeToString(
		ed25519.Sign(privateKey, []byte("license|"+row.LicenseKey+"|"+deviceID+"|"+nonce)))
	osName, arch := deviceSystemInfo()
	body, _ := json.Marshal(map[string]any{
		"license_key":       row.LicenseKey,
		"device_id":         deviceID,
		"device_os":         osName,
		"device_arch":       arch,
		"nonce":             nonce,
		"signature":         signature,
		"device_public_key": base64.RawURLEncoding.EncodeToString(privateKey.Public().(ed25519.PublicKey)),
	})
	res, err := s.marketCall(ctx, http.MethodPost, "/api/market/licenses/check", "", "", body)
	if err != nil {
		slog.Warn("market license check failed", "app", row.AppCode, "error", err)
		return
	}
	now := nowUTC()
	switch {
	case res.StatusCode == http.StatusOK:
		var payload map[string]any
		if err := json.Unmarshal(res.Body, &payload); err != nil {
			slog.Warn("market license response invalid", "app", row.AppCode, "error", err)
			return
		}
		if token, _ := payload["activation_token"].(string); strings.TrimSpace(token) != "" {
			row.ActivationToken = token
			// 从有效令牌中回填市场应用 ID，兼容旧数据缺失该字段的情况。
			if key := s.cachedMarketPublicKey(); len(key) > 0 {
				if claims, ok := parseActivationToken(strings.TrimSpace(token), key); ok && claims.AppID != "" {
					row.MarketAppID = claims.AppID
				}
			}
		}
		row.ExpireAt, row.Trial = marketLicenseWindow(payload)
		row.Status = LicenseStatusActive
		row.VerifiedAt = &now
		if row.LastSeenAt == nil || now.After(*row.LastSeenAt) {
			row.LastSeenAt = &now
		}
		row.UpdatedAt = now
		if err := s.platform(ctx).Save(row).Error; err != nil {
			slog.Warn("save market license failed", "app", row.AppCode, "error", err)
		}
	case res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusNotFound:
		// 市场明确拒绝（停用/到期/设备不匹配/授权码不存在）：本地立即失效。
		slog.Warn("market license rejected", "app", row.AppCode, "status", res.StatusCode, "reason", marketErrorMessage(res.Body))
		row.Status = LicenseStatusRevoked
		row.ActivationToken = ""
		row.UpdatedAt = now
		if err := s.platform(ctx).Save(row).Error; err != nil {
			slog.Warn("save revoked market license failed", "app", row.AppCode, "error", err)
		}
	default:
		slog.Warn("market license check unexpected status", "app", row.AppCode, "status", res.StatusCode)
	}
}
