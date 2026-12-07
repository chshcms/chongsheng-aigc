package tenant

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
)

// verifyChannelOf 按注册方式返回验证码通道；对应发送通道未启用时返回空。
func verifyChannelOf(cfg SiteConfig, registerType string) (string, bool) {
	if registerType == RegisterTypeEmail {
		if cfg.Mail.Enabled {
			return "email", true
		}
		return "", false
	}
	if cfg.SMS.Enabled {
		return "sms", true
	}
	return "", false
}

// VerifyCodeChannel 当前站点注册所需的验证码通道（sms / email），未开启时返回空串。
func (s *Service) VerifyCodeChannel(ctx context.Context) (string, bool, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return "", false, err
	}
	regType := firstNonEmpty(cfg.RegisterType, RegisterTypePhone)
	channel, required := verifyChannelOf(cfg, regType)
	return channel, required, nil
}

// ResetCodeChannel 找回密码使用的验证码通道：按账号类型选择已启用的邮箱 / 短信通道。
func (s *Service) ResetCodeChannel(ctx context.Context, account string) (string, error) {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return "", err
	}
	if strings.Contains(strings.TrimSpace(account), "@") {
		if cfg.Mail.Enabled {
			return "email", nil
		}
		return "", fmt.Errorf("站点未开启邮箱通道，无法通过邮箱找回密码")
	}
	if cfg.SMS.Enabled {
		return "sms", nil
	}
	return "", fmt.Errorf("站点未开启短信通道，无法通过短信找回密码")
}

// SendVerifyCode 通过站点配置的短信或邮箱通道发送验证码，scene 区分注册与找回密码。
func (s *Service) SendVerifyCode(ctx context.Context, channel, account, code, scene string) error {
	cfg, err := s.currentSiteConfig(ctx)
	if err != nil {
		return err
	}
	switch channel {
	case "email":
		password, err := s.decryptSecret(cfg.Mail.PasswordEnc)
		if err != nil {
			return err
		}
		return sendVerifyMail(cfg.Mail, password, account, code, scene)
	case "sms":
		secret, err := s.decryptSecret(cfg.SMS.SecretEnc)
		if err != nil {
			return err
		}
		switch strings.ToLower(strings.TrimSpace(cfg.SMS.Provider)) {
		case "smsbao":
			return sendSmsbao(cfg.SMS, secret, account, code)
		case "tencent":
			return fmt.Errorf("腾讯云短信暂未接入，请改用阿里云短信或短信宝")
		default:
			return sendAliyunSMS(cfg.SMS, secret, account, code)
		}
	default:
		return fmt.Errorf("验证码通道未配置")
	}
}

func (s *Service) decryptSecret(enc string) (string, error) {
	if strings.TrimSpace(enc) == "" {
		return "", fmt.Errorf("发送通道密钥未配置")
	}
	if s.cipher == nil {
		return "", core.Internal(fmt.Errorf("未配置加密组件，无法解密发送密钥"))
	}
	plain, err := s.cipher.Decrypt(enc)
	if err != nil {
		return "", core.Internal(err)
	}
	return plain, nil
}

var verifyHTTPClient = &http.Client{Timeout: 10 * time.Second}

// ---------- 短信 ----------

// sendAliyunSMS 阿里云短信 SendSms（RPC 签名，HMAC-SHA1）。
func sendAliyunSMS(cfg SMSConfig, secret, phone, code string) error {
	if cfg.AccessKeyID == "" || cfg.SignName == "" || cfg.TemplateCode == "" {
		return fmt.Errorf("阿里云短信配置不完整")
	}
	params := map[string]string{
		"AccessKeyId":      cfg.AccessKeyID,
		"Action":           "SendSms",
		"Format":           "JSON",
		"PhoneNumbers":     phone,
		"RegionId":         firstNonEmpty(cfg.Region, "cn-hangzhou"),
		"SignName":         cfg.SignName,
		"SignatureMethod":  "HMAC-SHA1",
		"SignatureNonce":   strconv.FormatInt(time.Now().UnixNano(), 10),
		"SignatureVersion": "1.0",
		"TemplateCode":     cfg.TemplateCode,
		"TemplateParam":    `{"code":"` + code + `"}`,
		"Timestamp":        time.Now().UTC().Format("2006-01-02T15:04:05Z"),
		"Version":          "2017-05-25",
	}
	canonical := aliyunCanonicalQuery(params)
	stringToSign := "GET&%2F&" + aliyunPercentEncode(canonical)
	mac := hmac.New(sha1.New, []byte(secret+"&"))
	mac.Write([]byte(stringToSign))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	link := "https://dysmsapi.aliyuncs.com/?Signature=" + aliyunPercentEncode(signature) + "&" + canonical

	resp, err := verifyHTTPClient.Get(link)
	if err != nil {
		return fmt.Errorf("短信发送失败：%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var out struct {
		Code    string `json:"Code"`
		Message string `json:"Message"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return fmt.Errorf("短信发送失败：返回内容无法解析")
	}
	if out.Code != "OK" {
		return fmt.Errorf("短信发送失败：%s", firstNonEmpty(out.Message, out.Code))
	}
	return nil
}

func aliyunPercentEncode(value string) string {
	encoded := url.QueryEscape(value)
	encoded = strings.ReplaceAll(encoded, "+", "%20")
	encoded = strings.ReplaceAll(encoded, "*", "%2A")
	encoded = strings.ReplaceAll(encoded, "%7E", "~")
	return encoded
}

func aliyunCanonicalQuery(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, key := range keys {
		pairs = append(pairs, aliyunPercentEncode(key)+"="+aliyunPercentEncode(params[key]))
	}
	return strings.Join(pairs, "&")
}

// sendSmsbao 短信宝发送（HTTP 接口，密码为 MD5）。
func sendSmsbao(cfg SMSConfig, password, phone, code string) error {
	if cfg.AccessKeyID == "" {
		return fmt.Errorf("短信宝账号未配置")
	}
	content := strings.TrimSpace(cfg.TemplateCode)
	if content == "" {
		content = "您的验证码是" + code + "，5分钟内有效。"
	} else {
		content = strings.ReplaceAll(content, "{code}", code)
	}
	if cfg.SignName != "" && !strings.Contains(content, "【") {
		content = "【" + cfg.SignName + "】" + content
	}
	sum := md5.Sum([]byte(password))
	link := "https://api.smsbao.com/sms?u=" + url.QueryEscape(cfg.AccessKeyID) +
		"&p=" + hex.EncodeToString(sum[:]) +
		"&m=" + url.QueryEscape(phone) +
		"&c=" + url.QueryEscape(content)
	resp, err := verifyHTTPClient.Get(link)
	if err != nil {
		return fmt.Errorf("短信发送失败：%v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	result := strings.TrimSpace(string(body))
	if result != "0" {
		return fmt.Errorf("短信发送失败：短信宝返回 %s", result)
	}
	return nil
}

// ---------- 邮箱 ----------

func sendVerifyMail(cfg MailConfig, password, to, code, scene string) error {
	host := strings.TrimSpace(cfg.Host)
	from := firstNonEmpty(strings.TrimSpace(cfg.FromAddress), strings.TrimSpace(cfg.Username))
	if host == "" || cfg.Username == "" || from == "" {
		return fmt.Errorf("邮箱发送配置不完整")
	}
	port := cfg.Port
	if port <= 0 {
		port = 465
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	subject := "注册验证码"
	body := "您的注册验证码为 " + code + "，5 分钟内有效。如非本人操作，请忽略本邮件。"
	if scene == "reset" {
		subject = "找回密码验证码"
		body = "您正在找回账号密码，验证码为 " + code + "，5 分钟内有效。如非本人操作，请忽略本邮件。"
	}

	var client *smtp.Client
	switch strings.ToLower(firstNonEmpty(strings.TrimSpace(cfg.Encryption), "ssl")) {
	case "none":
		c, err := smtp.Dial(addr)
		if err != nil {
			return fmt.Errorf("邮箱发送失败：%v", err)
		}
		client = c
	case "tls":
		c, err := smtp.Dial(addr)
		if err != nil {
			return fmt.Errorf("邮箱发送失败：%v", err)
		}
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			_ = c.Close()
			return fmt.Errorf("邮箱发送失败：%v", err)
		}
		client = c
	default:
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		if err != nil {
			return fmt.Errorf("邮箱发送失败：%v", err)
		}
		c, err := smtp.NewClient(conn, host)
		if err != nil {
			_ = conn.Close()
			return fmt.Errorf("邮箱发送失败：%v", err)
		}
		client = c
	}
	defer client.Close()

	if err := client.Auth(smtp.PlainAuth("", cfg.Username, password, host)); err != nil {
		return fmt.Errorf("邮箱发送失败：%v", err)
	}
	if err := client.Mail(from); err != nil {
		return fmt.Errorf("邮箱发送失败：%v", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("邮箱发送失败：%v", err)
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("邮箱发送失败：%v", err)
	}
	if _, err := writer.Write(buildVerifyMail(from, cfg.FromName, to, subject, body)); err != nil {
		return fmt.Errorf("邮箱发送失败：%v", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("邮箱发送失败：%v", err)
	}
	_ = client.Quit()
	return nil
}

func buildVerifyMail(from, fromName, to, subject, body string) []byte {
	display := from
	if name := strings.TrimSpace(fromName); name != "" {
		display = "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(name)) + "?= <" + from + ">"
	}
	var builder strings.Builder
	builder.WriteString("From: " + display + "\r\n")
	builder.WriteString("To: " + to + "\r\n")
	builder.WriteString("Subject: =?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(subject)) + "?=\r\n")
	builder.WriteString("MIME-Version: 1.0\r\n")
	builder.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	builder.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	builder.WriteString(base64.StdEncoding.EncodeToString([]byte(body)))
	return []byte(builder.String())
}
