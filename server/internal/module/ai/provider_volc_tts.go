package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
)

// volcTTS 火山引擎豆包语音合成 3.0：HTTP 单向流式接口，按 JSONL 事件返回音频片段。
// 方舟（ark）兼容接口不提供语音合成，这里改走语音技术域名。
type volcTTS struct {
	baseURL  string
	apiKey   string
	endpoint string
	params   map[string]any
}

func (v *volcTTS) Name() string { return "volcengine-tts" }

const (
	volcTTSHost         = "https://voice.cn-beijing.volces.com"
	volcTTSDefaultVoice = "multi_female_tuanzi_v3_uranus_bigtts"
	volcTTSDefaultModel = "doubao-seed-tts-3.0"
)

// host 取语音服务域名：配置了方舟地址时忽略，回落到语音技术默认域名。
func (v *volcTTS) host() string {
	base := strings.TrimRight(strings.TrimSpace(v.baseURL), "/")
	if base == "" || strings.Contains(base, "ark.cn-beijing.volces.com") {
		return volcTTSHost
	}
	if i := strings.Index(base, "/api/"); i >= 0 {
		base = base[:i]
	}
	return base
}

// resolveURL 拼接合成接口地址；endpoint 可配置为带 {voice_id} 占位符的完整地址。
func (v *volcTTS) resolveURL(voice string) string {
	ep := strings.TrimSpace(v.endpoint)
	if strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return strings.ReplaceAll(ep, "{voice_id}", url.PathEscape(voice))
	}
	if ep == "" {
		return v.host() + "/api/v3/text-to-speech/" + url.PathEscape(voice) + "/streaming"
	}
	if !strings.HasPrefix(ep, "/") {
		ep = "/" + ep
	}
	return v.host() + ep
}

// volcDialectLanguages 将前端方言选项映射为豆包语音合成 3.0 的 language_code。
var volcDialectLanguages = map[string]struct {
	Code string
	Name string
}{
	"zh":        {Code: "zh", Name: "普通话"},
	"zh-yue":    {Code: "yue", Name: "粤语"},
	"zh-sh":     {Code: "zh-CN-x-shanghai", Name: "上海话"},
	"zh-sc":     {Code: "zh-CN-x-sichuan", Name: "四川话"},
	"zh-ne":     {Code: "zh-CN-x-dongbei", Name: "东北话"},
	"zh-ha":     {Code: "zh-CN-x-henan", Name: "河南话"},
	"zh-hn":     {Code: "zh-CN-x-changsha", Name: "湖南话"},
	"zh-nan":    {Code: "zh-CN-x-minnan", Name: "闽南语"},
	"zh-tj":     {Code: "zh-CN-x-tianjin", Name: "天津话"},
	"zh-sx":     {Code: "zh-CN-x-shaanxi", Name: "陕西话"},
	"zh-cmn-tw": {Code: "zh-CN-x-taiwan", Name: "台湾口音"},
	"en-us":     {Code: "en", Name: "美式英语"},
	"en-gb":     {Code: "en-GB", Name: "英式英语"},
}

var volcEmotionNames = map[string]string{
	"excited":      "兴奋",
	"sad":          "悲伤",
	"angry":        "愤怒",
	"amazed":       "惊叹",
	"curious":      "好奇",
	"bored":        "无聊",
	"tired":        "疲倦",
	"scornful":     "轻蔑",
	"shouting":     "大喊",
	"asmr":         "轻声/ASMR",
	"panicked":     "惊慌",
	"mischievously": "调皮",
	"empathetic":   "共情",
	"whispers":     "耳语",
	"reluctantly":  "不情愿",
	"crying":       "哭泣",
	"serious":      "严肃",
	"sarcastic":    "讽刺",
	"very slowly":  "非常缓慢",
	"very fast":    "非常快速",
}

// applyVolcVoiceOptions 写入豆包语音合成 3.0 的表达参数，让朗读语气更接近真人。
func applyVolcVoiceOptions(body map[string]any, req SpeechRequest) {
	settings := map[string]any{}
	if req.Speed >= 0.5 && req.Speed <= 2.0 && req.Speed != 1.0 {
		settings["speed"] = req.Speed
	}
	if req.Pitch >= -12 && req.Pitch <= 12 && req.Pitch != 0 {
		settings["pitch"] = req.Pitch
	}
	instructions := make([]string, 0, len(req.Instructions)+1)
	dialectName := ""
	if d, ok := volcDialectLanguages[strings.ToLower(strings.TrimSpace(req.Dialect))]; ok {
		body["language_code"] = d.Code
		dialectName = d.Name
		if strings.HasPrefix(d.Code, "zh-CN-x-") || d.Code == "yue" {
			settings["dialect_boost"] = true
		}
	}
	parts := make([]string, 0, 4)
	if dialectName != "" {
		parts = append(parts, "使用"+dialectName+"表达")
	}
	if role := strings.TrimSpace(req.Role); role != "" {
		parts = append(parts, "以"+role+"的角色和口吻播报")
	}
	if emotion := strings.TrimSpace(req.Emotion); emotion != "" {
		label := volcEmotionNames[strings.ToLower(emotion)]
		if label == "" {
			label = emotion
		}
		parts = append(parts, "带着"+label+"的情感")
	}
	if tone := strings.TrimSpace(req.Tone); tone != "" {
		parts = append(parts, "语气"+strings.TrimPrefix(tone, "语气"))
	}
	if len(parts) > 0 {
		// 放在首位，便于 dialect_boost 依据 instructions[0] 增强方言表现。
		instructions = append(instructions, strings.Join(parts, "，"))
	}
	instructions = append(instructions, req.Instructions...)
	if len(instructions) > 0 {
		settings["instructions"] = instructions
	}
	if len(settings) > 0 {
		body["voice_settings"] = settings
	}
	if strings.TrimSpace(req.SessionID) != "" {
		body["session_id"] = strings.TrimSpace(req.SessionID)
	}
}

// normalizeVolcVoice 未指定音色或传入通用音色名时回落到中文默认音色。
func normalizeVolcVoice(voice string) string {
	voice = strings.TrimSpace(voice)
	switch strings.ToLower(voice) {
	case "", "alloy", "echo", "fable", "onyx", "nova", "shimmer":
		return volcTTSDefaultVoice
	}
	return voice
}

// volcAudioFormat 把通用格式映射为上游支持的输出格式。
func volcAudioFormat(format string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "pcm", "wav":
		return "pcm", "audio/wav"
	case "ogg", "ogg_opus", "opus":
		return "ogg_opus", "audio/ogg"
	default:
		return "mp3", "audio/mpeg"
	}
}

// Speech 调用豆包语音合成 3.0，聚合流式音频片段后返回完整文件。
func (v *volcTTS) Speech(ctx context.Context, req SpeechRequest) (*SpeechResult, error) {
	text := strings.TrimSpace(req.Input)
	if text == "" {
		return nil, fmt.Errorf("合成文本不能为空")
	}
	voice := normalizeVolcVoice(req.Voice)
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = volcTTSDefaultModel
	}
	format, mime := volcAudioFormat(req.Format)
	audioParams := map[string]any{"format": format}
	switch format {
	case "pcm":
		audioParams["sample_rate"] = 24000
	case "ogg_opus":
		audioParams["sample_rate"] = 48000
	default:
		audioParams["sample_rate"] = 24000
		audioParams["bit_rate"] = 64000
	}
	body := map[string]any{
		"text":            text,
		"model_id":        model,
		"enable_subtitle": false,
		"output_format":   audioParams,
	}
	applyVolcVoiceOptions(body, req)
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, v.resolveURL(voice), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("X-Api-Key", v.apiKey)
	httpReq.Header.Set("X-Request-Id", core.NewID())
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		payload, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		detail := strings.TrimSpace(string(payload))
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			// 语音合成使用语音技术控制台的 API Key，与方舟（ark）的 API Key 不通用。
			return nil, fmt.Errorf("火山语音合成鉴权失败，请在平台后台为 volcengine 配置语音技术控制台的 API Key（能力勾选语音合成）：%s", detail)
		}
		return nil, fmt.Errorf("上游返回 %d: %s", resp.StatusCode, detail)
	}

	// JSONL：ready / audio（base64 片段）/ final / error。
	var audio bytes.Buffer
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var event struct {
			Event string `json:"event"`
			Audio string `json:"audio"`
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(line, &event); err != nil {
			continue
		}
		switch event.Event {
		case "audio":
			chunk, err := base64.StdEncoding.DecodeString(event.Audio)
			if err != nil {
				return nil, fmt.Errorf("解析合成音频失败: %w", err)
			}
			if audio.Len()+len(chunk) > 50<<20 {
				return nil, fmt.Errorf("合成音频超过 50MB 限制")
			}
			audio.Write(chunk)
		case "final":
			if audio.Len() == 0 {
				return nil, fmt.Errorf("语音合成未返回音频数据")
			}
			return &SpeechResult{Data: audio.Bytes(), Mime: mime}, nil
		case "error":
			message := "语音合成失败"
			if event.Error != nil && strings.TrimSpace(event.Error.Message) != "" {
				message = event.Error.Message
			}
			return nil, fmt.Errorf("%s", message)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if audio.Len() == 0 {
		return nil, fmt.Errorf("语音合成未返回音频数据")
	}
	return &SpeechResult{Data: audio.Bytes(), Mime: mime}, nil
}
