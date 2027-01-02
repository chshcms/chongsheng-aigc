package ai

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/gorilla/websocket"
)

const (
	qwenRealtimeTTSDefaultVoice      = "longanhuan_v4"
	qwenRealtimeTTSDefaultSampleRate = 22050
	qwenRealtimeTTSDefaultWSPath     = "/api-ws/v1/inference"
	qwenInstructionMaxWeight         = 100
)

// isQwenAudioRealtimeTTSModel 判断是否使用 Qwen-Audio-TTS 双向流式 WebSocket 协议。
// 当前按官方文档接入 qwen-audio-4-tts（含日期后缀版本）。
func isQwenAudioRealtimeTTSModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(m, "qwen-audio-4-tts")
}

// dashscopeQwenTTS 通过百炼 Qwen-Audio-TTS WebSocket 接口实现实时流式语音合成。
// 支持方言（language_hints）、情感/角色/语气（instruction 与情感控制标签）。
type dashscopeQwenTTS struct {
	baseURL  string
	apiKey   string
	endpoint string
	model    string
	params   map[string]any
}

func (q *dashscopeQwenTTS) Name() string { return "dashscope-qwen-tts" }

// Speech 非流式合成：聚合 WebSocket 返回的音频分片。
func (q *dashscopeQwenTTS) Speech(ctx context.Context, req SpeechRequest) (*SpeechResult, error) {
	var buf bytes.Buffer
	mime, err := q.stream(ctx, req, func(chunk []byte) error {
		_, werr := buf.Write(chunk)
		return werr
	})
	if err != nil {
		return nil, err
	}
	if buf.Len() == 0 {
		return nil, fmt.Errorf("语音合成未返回音频数据")
	}
	return &SpeechResult{Data: buf.Bytes(), Mime: mime}, nil
}

// StreamSpeech 流式合成：收到二进制音频帧即回调 emit。
func (q *dashscopeQwenTTS) StreamSpeech(ctx context.Context, req SpeechRequest, emit func([]byte) error) (string, error) {
	return q.stream(ctx, req, emit)
}

type qwenTTSHeader struct {
	Action       string `json:"action,omitempty"`
	TaskID       string `json:"task_id,omitempty"`
	Streaming    string `json:"streaming,omitempty"`
	Event        string `json:"event,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
}

type qwenTTSEnvelope struct {
	Header qwenTTSHeader `json:"header"`
}

func (q *dashscopeQwenTTS) stream(ctx context.Context, req SpeechRequest, emit func([]byte) error) (string, error) {
	text := strings.TrimSpace(req.Input)
	if text == "" {
		return "", fmt.Errorf("语音合成文本不能为空")
	}
	if strings.TrimSpace(q.apiKey) == "" {
		return "", fmt.Errorf("阿里云百炼 API Key 未配置")
	}
	params, speechText, format, err := q.buildParameters(req, text)
	if err != nil {
		return "", err
	}
	mime := qwenSpeechMime(format)
	wsURL, workspace := q.wsEndpoint()
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+strings.TrimSpace(q.apiKey))
	headers.Set("user-agent", "chongsheng-aigc/1.0")
	if workspace != "" {
		headers.Set("X-DashScope-WorkSpace", workspace)
	}
	dialer := &websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
		Proxy:            http.ProxyFromEnvironment,
	}
	conn, resp, err := dialer.DialContext(ctx, wsURL, headers)
	if err != nil {
		msg := err.Error()
		if resp != nil {
			if resp.Body != nil {
				data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
				if b := strings.TrimSpace(string(data)); b != "" {
					msg = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, b)
				} else {
					msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
				}
			}
		}
		return "", fmt.Errorf("连接阿里云实时语音服务失败: %s", msg)
	}
	defer conn.Close()
	conn.SetReadLimit(16 << 20)
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()

	taskID := qwenTaskID()
	runTask := map[string]any{
		"header": map[string]any{
			"action":    "run-task",
			"task_id":   taskID,
			"streaming": "duplex",
		},
		"payload": map[string]any{
			"task_group": "audio",
			"task":       "tts",
			"function":   "SpeechSynthesizer",
			"model":      q.model,
			"parameters": params,
			"input":      map[string]any{},
		},
	}
	if err := qwenWriteJSON(conn, runTask); err != nil {
		return "", fmt.Errorf("发送实时语音任务失败: %w", err)
	}
	// 等待 task-started。
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	started := false
	for !started {
		mt, data, rerr := conn.ReadMessage()
		if rerr != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("阿里云实时语音服务初始化失败: %v", rerr)
		}
		if mt != websocket.TextMessage {
			continue
		}
		var env qwenTTSEnvelope
		if json.Unmarshal(data, &env) != nil {
			continue
		}
		switch env.Header.Event {
		case "task-started":
			started = true
		case "task-failed":
			return "", qwenTTSFailure(env.Header)
		}
	}
	if err := qwenWriteJSON(conn, map[string]any{
		"header": map[string]any{
			"action":    "continue-task",
			"task_id":   taskID,
			"streaming": "duplex",
		},
		"payload": map[string]any{"input": map[string]any{"text": speechText}},
	}); err != nil {
		return "", fmt.Errorf("发送实时语音文本失败: %w", err)
	}
	if err := qwenWriteJSON(conn, map[string]any{
		"header": map[string]any{
			"action":    "finish-task",
			"task_id":   taskID,
			"streaming": "duplex",
		},
		"payload": map[string]any{"input": map[string]any{}},
	}); err != nil {
		return "", fmt.Errorf("结束实时语音任务失败: %w", err)
	}
	for {
		_ = conn.SetReadDeadline(time.Now().Add(120 * time.Second))
		mt, data, rerr := conn.ReadMessage()
		if rerr != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("阿里云实时语音连接中断: %v", rerr)
		}
		switch mt {
		case websocket.BinaryMessage:
			if len(data) == 0 {
				continue
			}
			if err := emit(data); err != nil {
				return "", err
			}
		case websocket.TextMessage:
			var env qwenTTSEnvelope
			if json.Unmarshal(data, &env) != nil {
				continue
			}
			switch env.Header.Event {
			case "task-finished":
				return mime, nil
			case "task-failed":
				return "", qwenTTSFailure(env.Header)
			}
		}
	}
}

func qwenWriteJSON(conn *websocket.Conn, payload any) error {
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteJSON(payload)
}

func qwenTTSFailure(h qwenTTSHeader) error {
	code := strings.TrimSpace(h.ErrorCode)
	msg := strings.TrimSpace(h.ErrorMessage)
	switch {
	case msg != "" && code != "":
		return fmt.Errorf("语音合成失败: %s (%s)", msg, code)
	case msg != "":
		return fmt.Errorf("语音合成失败: %s", msg)
	case code != "":
		return fmt.Errorf("语音合成失败: %s", code)
	default:
		return fmt.Errorf("语音合成失败")
	}
}

func qwenTaskID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("tts-%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func qwenSpeechMime(format string) string {
	switch format {
	case "wav":
		return "audio/wav"
	case "pcm":
		return "audio/pcm"
	case "opus":
		return "audio/ogg"
	default:
		return "audio/mpeg"
	}
}

var qwenDialectCodePattern = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8}){0,3}$`)

// qwenDialectAliases 将常见中文/英文方言名称映射为官方 language_hints 代码。
var qwenDialectAliases = map[string]string{
	"普通话": "zh", "中文": "zh", "国语": "zh", "自动": "", "默认": "",
	"上海话": "zh-sh", "沪语": "zh-sh",
	"粤语": "zh-yue", "广东话": "zh-yue", "广州话": "zh-yue", "白话": "zh-yue",
	"香港粤语": "zh-yue-hk",
	"四川话":  "zh-sc", "四川方言": "zh-sc",
	"成都话": "zh-sc", "重庆话": "zh-cq", "重庆方言": "zh-cq",
	"河南话": "zh-ha", "河南方言": "zh-ha",
	"东北话": "zh-ne", "东北方言": "zh-ne",
	"南京话": "zh-nj", "闽南语": "zh-nan", "闽南话": "zh-nan",
	"温州话": "zh-wz", "济南话": "zh-jn", "安徽话": "zh-ah",
	"杭州话": "zh-hz", "湖北话": "zh-hb", "陕西话": "zh-sx",
	"甘肃话": "zh-gs", "青岛话": "zh-qd", "天津话": "zh-tj",
	"湖南话": "zh-hn", "长沙话": "zh-hn", "苏州话": "zh-sz",
	"山西话": "zh-shan", "云南话": "zh-yn", "江西话": "zh-jx",
	"河北话": "zh-he", "宁夏话": "zh-nx",
	"台湾腔": "zh-cmn-tw", "台湾普通话": "zh-cmn-tw", "台湾口音": "zh-cmn-tw", "台湾国语": "zh-cmn-tw",
	"香港普通话": "zh-cmn-hk", "港式普通话": "zh-cmn-hk",
	"中式英语": "zh-cmn-abc", "中英双语": "zh-cmn-abc", "中英夹杂": "zh-cmn-abc",
	"广西普通话": "zh-cmn-gx", "南宁普通话": "zh-cmn-gx",
	"英语": "en", "英文": "en", "美式英语": "en-us", "美音": "en-us", "英式英语": "en-gb", "英音": "en-gb",
	"日语": "ja", "日文": "ja", "韩语": "ko", "韩文": "ko",
	"法语": "fr", "法文": "fr", "德语": "de", "德文": "de",
	"西班牙语": "es", "俄语": "ru", "意大利语": "it", "葡萄牙语": "pt",
	"泰语": "th", "越南语": "vi", "阿拉伯语": "ar", "印尼语": "id", "马来语": "ms",
}

func normalizeQwenDialect(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	// 去掉方括号/引号等用户输入形态，如 ["zh-sh"]。
	v = strings.TrimSpace(strings.Trim(v, `[]"'`))
	lower := strings.ToLower(v)
	if mapped, ok := qwenDialectAliases[v]; ok {
		return mapped, nil
	}
	if mapped, ok := qwenDialectAliases[lower]; ok {
		return mapped, nil
	}
	if qwenDialectCodePattern.MatchString(lower) {
		return lower, nil
	}
	return "", fmt.Errorf("不支持的方言或口音: %s", raw)
}

// qwenEmotionTags 官方控制标签：既支持英文标签码，也支持常见中文情感名称。
var qwenEmotionTags = map[string]string{
	"sad": "sad", "悲伤": "sad", "难过": "sad", "伤心": "sad", "低落": "sad",
	"amazed": "amazed", "惊叹": "amazed", "惊讶": "amazed", "惊喜": "amazed", "惊奇": "amazed",
	"angry": "angry", "愤怒": "angry", "生气": "angry", "恼怒": "angry",
	"excited": "excited", "兴奋": "excited", "激动": "excited", "亢奋": "excited",
	"sarcastic": "sarcastic", "讽刺": "sarcastic", "嘲讽": "sarcastic", "阴阳怪气": "sarcastic",
	"curious": "curious", "好奇": "curious",
	"bored": "bored", "无聊": "bored", "厌烦": "bored",
	"tired": "tired", "疲倦": "tired", "疲惫": "tired", "劳累": "tired", "困倦": "tired",
	"scornful": "scornful", "轻蔑": "scornful", "不屑": "scornful", "鄙视": "scornful",
	"shouting": "shouting", "大喊": "shouting", "喊叫": "shouting", "呼喊": "shouting",
	"asmr": "asmr", "轻声": "asmr", "助眠": "asmr",
	"panicked": "panicked", "惊慌": "panicked", "恐慌": "panicked", "慌张": "panicked",
	"mischievously": "mischievously", "调皮": "mischievously", "淘气": "mischievously", "俏皮": "mischievously",
	"empathetic": "empathetic", "共情": "empathetic", "安慰": "empathetic", "体贴": "empathetic",
	"whispers": "whispers", "耳语": "whispers", "低语": "whispers",
	"reluctantly": "reluctantly", "不情愿": "reluctantly", "勉强": "reluctantly",
	"crying": "crying", "哭泣": "crying", "哭腔": "crying", "哽咽": "crying",
	"serious": "serious", "严肃": "serious", "郑重": "serious", "认真": "serious",
	"very slowly": "very slowly", "非常缓慢": "very slowly", "极慢": "very slowly",
	"very fast": "very fast", "非常快速": "very fast", "极快": "very fast",
}

func normalizeQwenEmotion(raw string) (tag string, remaining string) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", ""
	}
	trimmed := strings.TrimSpace(strings.Trim(v, "[]"))
	lower := strings.ToLower(trimmed)
	if tag, ok := qwenEmotionTags[trimmed]; ok {
		return tag, ""
	}
	if tag, ok := qwenEmotionTags[lower]; ok {
		return tag, ""
	}
	return "", v
}

var qwenOperationalParamKeys = map[string]struct{}{
	"voice": {}, "workspaceid": {}, "workspace_id": {}, "workspace": {},
	"region": {}, "regionid": {}, "region_id": {},
	"wsendpoint": {}, "ws_endpoint": {}, "websocketendpoint": {},
	"endpoint": {}, "baseurl": {}, "base_url": {},
}

func paramStringAny(params map[string]any, keys ...string) string {
	for _, k := range keys {
		for pk, pv := range params {
			if strings.EqualFold(pk, k) {
				if s, ok := pv.(string); ok {
					if v := strings.TrimSpace(s); v != "" {
						return v
					}
				}
			}
		}
	}
	return ""
}

func (q *dashscopeQwenTTS) buildParameters(req SpeechRequest, text string) (map[string]any, string, string, error) {
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "mp3"
	}
	switch format {
	case "mp3", "wav", "pcm", "opus":
	default:
		return nil, "", "", fmt.Errorf("qwen-audio-4-tts 不支持音频格式: %s", req.Format)
	}
	params := map[string]any{}
	for k, v := range q.params {
		if _, skip := qwenOperationalParamKeys[strings.ToLower(k)]; skip {
			continue
		}
		params[k] = v
	}
	voice := strings.TrimSpace(req.Voice)
	if pv := paramStringAny(q.params, "voice"); pv != "" {
		voice = pv
	}
	params["text_type"] = "PlainText"
	params["voice"] = normalizeQwenAudioVoice(voice)
	params["format"] = format
	if _, ok := params["sample_rate"]; !ok {
		params["sample_rate"] = qwenRealtimeTTSDefaultSampleRate
	}
	if _, ok := params["volume"]; !ok {
		params["volume"] = 50
	}
	if _, ok := params["enable_ssml"]; !ok {
		params["enable_ssml"] = false
	}
	if req.Speed > 0 {
		rate := clampFloat(req.Speed, 0.5, 2.0)
		if req.Speed == 1 {
			if _, ok := params["rate"]; !ok {
				params["rate"] = 1
			}
		} else {
			params["rate"] = math.Round(rate*100) / 100
		}
	}
	if _, ok := params["rate"]; !ok {
		params["rate"] = 1
	}
	if req.Pitch != 0 {
		ratio := clampFloat(math.Pow(2, float64(req.Pitch)/12), 0.5, 2.0)
		params["pitch"] = math.Round(ratio*100) / 100
	}
	if _, ok := params["pitch"]; !ok {
		params["pitch"] = 1
	}
	// 方言/口音：通过 language_hints 指定，不写入 instruction。
	dialectRaw := strings.TrimSpace(req.Dialect)
	if dialectRaw == "" {
		dialectRaw = paramStringAny(q.params, "dialect")
	}
	if dialectRaw != "" {
		code, err := normalizeQwenDialect(dialectRaw)
		if err != nil {
			return nil, "", "", err
		}
		if code != "" {
			params["language_hints"] = []string{code}
		} else {
			delete(params, "language_hints")
		}
	}
	// 情感：命中官方控制标签则直接写入文本前缀；其余合并进 instruction。
	tag, emotionText := normalizeQwenEmotion(req.Emotion)
	speechText := text
	if tag != "" {
		if !strings.HasPrefix(strings.ToLower(speechText), "["+strings.ToLower(tag)+"]") {
			speechText = "[" + tag + "]" + speechText
		}
	}
	var parts []string
	if existing := paramStringAny(q.params, "instruction"); existing != "" {
		parts = append(parts, existing)
	}
	if role := strings.TrimSpace(req.Role); role != "" {
		if strings.Contains(role, "角色") || strings.Contains(role, "扮演") || strings.Contains(role, "以") {
			parts = append(parts, role)
		} else {
			parts = append(parts, "以"+role+"的角色和口吻来说")
		}
	}
	if tone := strings.TrimSpace(req.Tone); tone != "" {
		parts = append(parts, "语气"+strings.TrimPrefix(tone, "语气"))
	}
	if emotionText != "" {
		parts = append(parts, "情感"+strings.TrimPrefix(emotionText, "情感"))
	}
	for _, ins := range req.Instructions {
		if v := strings.TrimSpace(ins); v != "" {
			parts = append(parts, v)
		}
	}
	if ins := strings.TrimSpace(req.Instruction); ins != "" {
		parts = append(parts, ins)
	}
	if merged := truncateQwenInstruction(strings.Join(parts, "；"), qwenInstructionMaxWeight); merged != "" {
		params["instruction"] = merged
	}
	return params, speechText, format, nil
}

func clampFloat(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// truncateQwenInstruction 按官方 instruction 限制截断：中文/日文/韩文汉字计 2，其他字符计 1。
func truncateQwenInstruction(s string, maxWeight int) string {
	s = strings.TrimSpace(s)
	if s == "" || maxWeight <= 0 {
		return ""
	}
	weight := 0
	var b strings.Builder
	for _, r := range s {
		w := 1
		if isQwenWeightedRune(r) {
			w = 2
		}
		if weight+w > maxWeight {
			break
		}
		weight += w
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func isQwenWeightedRune(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

var qwenAudioVoiceAlias = map[string]string{
	"alloy":   "longanhuan_v4",
	"echo":    "xunanchuan_v4",
	"fable":   "liangmoheng_v4",
	"onyx":    "chenzhaoyang_v4",
	"nova":    "longanlingxin_v4",
	"shimmer": "longanlingxi_v4",
}

func normalizeQwenAudioVoice(voice string) string {
	v := strings.TrimSpace(voice)
	if v == "" {
		return qwenRealtimeTTSDefaultVoice
	}
	lower := strings.ToLower(v)
	if alias, ok := qwenAudioVoiceAlias[lower]; ok {
		return alias
	}
	if _, ok := dashscopeVoiceMap[lower]; ok {
		return qwenRealtimeTTSDefaultVoice
	}
	for _, old := range dashscopeVoiceMap {
		if strings.EqualFold(old, v) {
			return qwenRealtimeTTSDefaultVoice
		}
	}
	if lower == "longanyang" || strings.HasSuffix(lower, "_v2") || strings.HasSuffix(lower, "_v3") ||
		lower == "longxiaochun" || strings.HasPrefix(lower, "bigtts") || strings.HasPrefix(lower, "multi_") {
		return qwenRealtimeTTSDefaultVoice
	}
	return v
}

// wsEndpoint 计算 WebSocket 地址及业务空间 Header。
// 支持：1) 模型 Endpoint 配置完整 ws/wss 地址；2) Provider BaseURL 指向业务空间 maas 域名；
// 3) 在模型参数里配置 workspaceId/region/wsEndpoint；4) 回退到 DashScope 默认域名 + X-DashScope-WorkSpace。
func (q *dashscopeQwenTTS) wsEndpoint() (string, string) {
	base := strings.TrimSpace(q.baseURL)
	if base == "" {
		base = "https://dashscope.aliyuncs.com"
	}
	endpoint := strings.TrimSpace(q.endpoint)
	if endpoint == "" {
		endpoint = qwenRealtimeTTSDefaultWSPath
	}
	workspace := paramStringAny(q.params, "workspaceId", "workspace_id", "workspace")
	region := paramStringAny(q.params, "region", "regionId", "region_id")
	if wsOverride := paramStringAny(q.params, "wsEndpoint", "ws_endpoint", "websocketEndpoint"); wsOverride != "" {
		endpoint = wsOverride
	}
	if strings.HasPrefix(endpoint, "ws://") || strings.HasPrefix(endpoint, "wss://") ||
		strings.HasPrefix(endpoint, "http://") || strings.HasPrefix(endpoint, "https://") {
		if region == "" {
			region = "cn-beijing"
		}
		return expandQwenWSEndpoint(endpoint, workspace, region), workspace
	}
	if !strings.HasPrefix(endpoint, "/") {
		endpoint = "/" + endpoint
	}
	if strings.HasPrefix(base, "ws://") || strings.HasPrefix(base, "wss://") {
		return strings.TrimRight(base, "/") + endpoint, workspace
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		if workspace != "" {
			if region == "" {
				region = "cn-beijing"
			}
			return fmt.Sprintf("wss://%s.%s.maas.aliyuncs.com%s", workspace, region, endpoint), workspace
		}
		return "wss://dashscope.aliyuncs.com" + endpoint, workspace
	}
	host := strings.ToLower(u.Hostname())
	if region == "" {
		switch {
		case strings.Contains(host, "ap-southeast-1") || strings.Contains(host, "dashscope-intl"):
			region = "ap-southeast-1"
		case strings.Contains(host, "eu-central-1"):
			region = "eu-central-1"
		default:
			region = "cn-beijing"
		}
	}
	if strings.HasSuffix(host, ".maas.aliyuncs.com") {
		if workspace == "" {
			if i := strings.Index(host, "."); i > 0 {
				workspace = host[:i]
			}
		}
		return "wss://" + u.Host + endpoint, workspace
	}
	if host == "dashscope.aliyuncs.com" || host == "dashscope-intl.aliyuncs.com" {
		if workspace != "" {
			return fmt.Sprintf("wss://%s.%s.maas.aliyuncs.com%s", workspace, region, endpoint), workspace
		}
		return "wss://" + u.Host + endpoint, workspace
	}
	// 其他自定义域名：按原域名走 ws/wss。
	scheme := "wss"
	if u.Scheme == "http" || u.Scheme == "ws" {
		scheme = "ws"
	}
	return scheme + "://" + u.Host + endpoint, workspace
}

func expandQwenWSEndpoint(endpoint, workspace, region string) string {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return ep
	}
	if strings.HasPrefix(ep, "http://") {
		ep = "ws://" + strings.TrimPrefix(ep, "http://")
	} else if strings.HasPrefix(ep, "https://") {
		ep = "wss://" + strings.TrimPrefix(ep, "https://")
	}
	if workspace == "" {
		if u, err := url.Parse(ep); err == nil {
			h := u.Hostname()
			if strings.HasSuffix(h, ".maas.aliyuncs.com") {
				if i := strings.Index(h, "."); i > 0 {
					workspace = h[:i]
				}
			}
		}
	}
	if region == "" {
		region = "cn-beijing"
	}
	replacer := strings.NewReplacer(
		"{workspaceId}", workspace,
		"{workspace_id}", workspace,
		"{workspace}", workspace,
		"{region}", region,
	)
	return replacer.Replace(ep)
}
