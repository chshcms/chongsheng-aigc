package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"math"
	"mime/multipart"
	"net/http"
	"sort"
	"strings"
	"time"
)

// ChatMessage 对话消息。
// Images 为图片附件（data URL 或公网地址），仅用户消息使用；带图片时按
// OpenAI 兼容的多模态 content 数组提交，供视觉模型理解。
type ChatMessage struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Images  []string `json:"images,omitempty"`
}

// MarshalJSON 无图片时输出字符串 content，有图片时输出 text + image_url 分段，
// 兼容所有 OpenAI 兼容服务商的对话接口。
func (m ChatMessage) MarshalJSON() ([]byte, error) {
	type wireMessage struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	}
	if len(m.Images) == 0 {
		return json.Marshal(wireMessage{Role: m.Role, Content: m.Content})
	}
	parts := make([]map[string]any, 0, len(m.Images)+1)
	if strings.TrimSpace(m.Content) != "" {
		parts = append(parts, map[string]any{"type": "text", "text": m.Content})
	}
	for _, url := range m.Images {
		if strings.TrimSpace(url) == "" {
			continue
		}
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]string{"url": url},
		})
	}
	return json.Marshal(wireMessage{Role: m.Role, Content: parts})
}

// Usage Token 用量。
type Usage struct {
	PromptTokens     int `json:"promptTokens"`
	CompletionTokens int `json:"completionTokens"`
	CachedTokens     int `json:"cachedTokens"`
}

// ChatChunk 流式增量。
type ChatChunk struct {
	Delta        string
	Reasoning    string
	Usage        *Usage
	FinishReason string
	Done         bool  // 上游明确结束（[DONE] 或已收到 finish_reason 后正常关闭）
	Err          error // 上游错误帧、读取失败或异常中断
}

// ChatRequest 对话请求。
type ChatRequest struct {
	Model       string
	Messages    []ChatMessage
	Temperature float64
	MaxTokens   int
}

// ChatProvider 对话能力。
type ChatProvider interface {
	Name() string
	Chat(ctx context.Context, req ChatRequest) (<-chan ChatChunk, error)
}

// ImageRequest 生图请求。
type ImageRequest struct {
	Model  string
	Prompt string
	Size   string
	N      int
	// OutputFormat 期望输出格式：gif 表示生成动图，仅支持动图的模型接受该参数。
	OutputFormat string
	// RefImage 参考图：data URL 或公网图片地址，为空表示纯文生图。
	// 保留单图字段兼容旧调用方，多图请使用 RefImages。
	RefImage string
	// RefImages 参考图列表：data URL 或公网图片地址，为空表示纯文生图。
	RefImages []string
}

// imageRefsOf 汇总参考图，兼容旧的单图字段。
func imageRefsOf(req ImageRequest) []string {
	out := make([]string, 0, len(req.RefImages)+1)
	for _, ref := range req.RefImages {
		if strings.TrimSpace(ref) != "" {
			out = append(out, ref)
		}
	}
	if len(out) == 0 && strings.TrimSpace(req.RefImage) != "" {
		out = append(out, req.RefImage)
	}
	return out
}

// ImageOutput 单张结果：URL 或内联字节二选一。
type ImageOutput struct {
	URL  string
	Data []byte
	Mime string
}

// ImageResult 生图结果。
type ImageResult struct {
	Outputs       []ImageOutput
	RevisedPrompt string
}

// ImageProvider 图像生成能力。
type ImageProvider interface {
	Name() string
	Generate(ctx context.Context, req ImageRequest) (*ImageResult, error)
}

// SpeechRequest 语音合成请求。
type SpeechRequest struct {
	Model        string
	Input        string
	Voice        string
	Format       string
	Speed        float64
	Pitch        int
	Instructions []string
	Instruction  string
	Dialect      string
	Emotion      string
	Role         string
	Tone         string
	SessionID    string
}

// SpeechResult 语音合成结果。
type SpeechResult struct {
	Data []byte
	Mime string
}

// MediaUploadFunc 把内联素材转存为厂商可访问的公网地址，由服务端按当前租户存储注入。
type MediaUploadFunc func(ctx context.Context, kind string, data []byte, mime string) (string, error)

// VideoRequest 视频生成请求。
type VideoRequest struct {
	Model    string
	Prompt   string
	Size     string
	Duration int
	// RefImages / RefVideos / RefAudios 参考素材：data URL 或公网地址。
	RefImages []string
	RefVideos []string
	RefAudios []string
	// Upload 素材转存回调；厂商只接受公网地址时使用。
	Upload MediaUploadFunc
}

// VideoResult 视频生成结果。
type VideoResult struct {
	Data     []byte
	Mime     string
	Duration int
}

// VideoProvider 视频生成能力。
type VideoProvider interface {
	Name() string
	GenerateVideo(ctx context.Context, req VideoRequest) (*VideoResult, error)
}

// DigitalHumanRequest 数字人生成请求：上传一张形象图片，文本或音频驱动。
type DigitalHumanRequest struct {
	Model  string
	Prompt string
	// ImageURL 形象图片公网地址；与 ImageData 二选一。
	ImageURL string
	// ImageData 形象图片原始字节，公网地址为空时由适配器上传到厂商开放接口。
	ImageData []byte
	ImageMime string
	// AudioURL 驱动音频公网地址；与 AudioData 二选一。
	AudioURL string
	// AudioData 驱动音频原始字节，公网地址为空时由适配器上传到厂商开放接口。
	AudioData []byte
	AudioMime string
	// Mode 清晰度档位：fast / standard / 2k / 4k。
	Mode string
	// Duration 驱动音频时长（秒）。
	Duration int
	// Upload 素材转存回调；厂商只接受公网地址时使用。
	Upload MediaUploadFunc
}

// DigitalHumanResult 数字人生成结果。
type DigitalHumanResult struct {
	Data     []byte
	Mime     string
	Duration float64
}

// DigitalHumanProvider 数字人生成能力。
type DigitalHumanProvider interface {
	Name() string
	GenerateDigitalHuman(ctx context.Context, req DigitalHumanRequest) (*DigitalHumanResult, error)
}

// SpeechProvider 语音合成能力。
type SpeechProvider interface {
	Name() string
	Speech(ctx context.Context, req SpeechRequest) (*SpeechResult, error)
}

// StreamingSpeechProvider 流式语音合成能力：逐段回调音频字节并返回音频 MIME。
type StreamingSpeechProvider interface {
	StreamSpeech(ctx context.Context, req SpeechRequest, emit func([]byte) error) (mime string, err error)
}

// TranscriptionRequest 语音识别请求。
type TranscriptionRequest struct {
	Model    string
	Filename string
	Mime     string
	Data     []byte
	Language string
}

// TranscriptionSegment 带时间戳的转写片段（秒）。
type TranscriptionSegment struct {
	Start float64
	End   float64
	Text  string
}

// TranscriptionResult 语音识别结果。
type TranscriptionResult struct {
	Text     string
	Duration float64
	Segments []TranscriptionSegment
}

// TranscriptionProvider 语音识别能力。
type TranscriptionProvider interface {
	Name() string
	Transcribe(ctx context.Context, req TranscriptionRequest) (*TranscriptionResult, error)
}

// MusicRequest 音乐生成请求。
type MusicRequest struct {
	Model        string
	Prompt       string
	Style        string
	Lyrics       string
	Title        string
	Duration     int
	Instrumental bool
}

// MusicResult 音乐生成结果。
type MusicResult struct {
	Data     []byte
	Mime     string
	Duration int
}

// MusicProvider 音乐生成能力。
type MusicProvider interface {
	Name() string
	GenerateMusic(ctx context.Context, req MusicRequest) (*MusicResult, error)
}

// EmbeddingRequest 文本向量化入参。
type EmbeddingRequest struct {
	Model string
	Input []string
}

// EmbeddingResult 文本向量化结果。
type EmbeddingResult struct {
	Vectors [][]float64
	Tokens  int
}

// EmbeddingProvider 文本向量化能力，供知识库混合检索使用。
type EmbeddingProvider interface {
	Name() string
	Embed(ctx context.Context, req EmbeddingRequest) (*EmbeddingResult, error)
}

// RerankRequest 文本重排入参。
type RerankRequest struct {
	Model     string
	Query     string
	Documents []string
	TopN      int
	// ReturnDocuments 是否要求上游回传原文，便于前端直接展示。
	ReturnDocuments bool
}

// RerankItem 单条重排结果，Index 指向请求中的文档下标。
type RerankItem struct {
	Index    int
	Score    float64
	Document string
}

// RerankResult 文本重排结果，按相关度降序。
type RerankResult struct {
	Items []RerankItem
}

// RerankProvider 文本重排能力。
type RerankProvider interface {
	Name() string
	Rerank(ctx context.Context, req RerankRequest) (*RerankResult, error)
}

// ModerationRequest 内容审核入参。
type ModerationRequest struct {
	Model string
	Input []string
}

// ModerationItem 单条审核结果。
type ModerationItem struct {
	Flagged    bool
	Categories map[string]bool
	Scores     map[string]float64
}

// ModerationResult 内容审核结果。
type ModerationResult struct {
	Items []ModerationItem
}

// ModerationProvider 内容审核能力。
type ModerationProvider interface {
	Name() string
	Moderate(ctx context.Context, req ModerationRequest) (*ModerationResult, error)
}

// AudioRequest 音频生成请求（CapAudio）：文本按指令生成语音/音频。
type AudioRequest struct {
	Model    string
	Text     string
	Voice    string
	Format   string
	Instruct string
}

// AudioResult 音频生成结果。
type AudioResult struct {
	Data     []byte
	Mime     string
	Duration float64
}

// AudioProvider 音频生成能力。
type AudioProvider interface {
	Name() string
	GenerateAudio(ctx context.Context, req AudioRequest) (*AudioResult, error)
}

// VoiceCloneRequest 音色复刻请求：上传一段样音，注册为可复用音色。
type VoiceCloneRequest struct {
	Model       string
	TargetModel string
	Name        string
	Text        string
	Audio       []byte
	Mime        string
	Filename    string
}

// VoiceCloneResult 音色复刻结果。
type VoiceCloneResult struct {
	VoiceID     string
	Provider    string
	TargetModel string
}

// VoiceCloneProvider 音色复刻能力。
type VoiceCloneProvider interface {
	Name() string
	CloneVoice(ctx context.Context, req VoiceCloneRequest) (*VoiceCloneResult, error)
}

// VoiceDesignRequest 音色设计请求：通过自然语言描述生成定制音色。
type VoiceDesignRequest struct {
	Model       string
	TargetModel string
	Name        string
	Prompt      string
	PreviewText string
	Language    string
}

// VoiceDesignResult 音色设计结果，附带试听音频。
type VoiceDesignResult struct {
	VoiceID      string
	Provider     string
	TargetModel  string
	PreviewAudio []byte
	PreviewMime  string
}

// VoiceDesignProvider 音色设计能力。
type VoiceDesignProvider interface {
	Name() string
	DesignVoice(ctx context.Context, req VoiceDesignRequest) (*VoiceDesignResult, error)
}

// resolvedProvider 路由解析后的可执行配置。
type resolvedProvider struct {
	ProviderKey string
	Adapter     string
	Model       string
	BaseURL     string
	APIKey      string
	Mock        bool
	// Endpoint / Params 来自模型配置，留空时使用适配器默认。
	Endpoint string
	Params   map[string]any
}

var httpClient = &http.Client{Transport: &captureTransport{base: &http.Transport{
	Proxy:               http.ProxyFromEnvironment,
	MaxIdleConns:        50,
	IdleConnTimeout:     90 * time.Second,
	TLSHandshakeTimeout: 10 * time.Second,
}}}

func chatProviderFor(rp resolvedProvider) (ChatProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "openai", "openai-compat":
		return &openAICompat{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpointOverride: rp.Endpoint, params: rp.Params}, nil
	default:
		return nil, fmt.Errorf("适配器 %s 暂未实现对话能力", rp.Adapter)
	}
}

func imageProviderFor(rp resolvedProvider) (ImageProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "openai", "openai-compat":
		// 百炼的兼容模式不支持 /images/generations，生图走原生万相异步接口。
		if rp.ProviderKey == "dashscope" {
			return &dashscopeImage{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// MiniMax 海螺生图走原生 /image_generation 接口。
		if rp.ProviderKey == "minimax" {
			return &minimaxImage{minimaxClient{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}}, nil
		}
		// 智谱 CogView 默认在图片右下角加「AI生成」水印，这里默认关闭，模型参数可覆盖。
		if rp.ProviderKey == "zhipu" {
			params := map[string]any{}
			for k, v := range rp.Params {
				params[k] = v
			}
			if _, ok := params["watermark_enabled"]; !ok {
				params["watermark_enabled"] = false
			}
			return &openAICompat{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpointOverride: rp.Endpoint, params: params}, nil
		}
		// 火山方舟默认在图片右下角加「AI生成」水印，这里默认关闭，模型参数可覆盖。
		params := rp.Params
		if rp.ProviderKey == "volcengine" {
			params = map[string]any{}
			for k, v := range rp.Params {
				params[k] = v
			}
			if _, ok := params["watermark"]; !ok {
				params["watermark"] = false
			}
			// 方舟没有 /images/edits，参考图放在 /images/generations 的 image 字段里。
			return &openAICompat{
				baseURL:          rp.BaseURL,
				apiKey:           rp.APIKey,
				endpointOverride: rp.Endpoint,
				params:           params,
				refImageMode:     "image",
				volcImage:        true,
			}, nil
		}
		return &openAICompat{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpointOverride: rp.Endpoint, params: params}, nil
	case "kling":
		// 可灵使用 AK/SK 签发 JWT，生图走原生异步任务接口。
		return &klingImage{klingClient{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}}, nil
	default:
		return nil, fmt.Errorf("适配器 %s 暂未实现图像能力，请在目录中选用 openai-compat 厂商", rp.Adapter)
	}
}

func speechProviderFor(rp resolvedProvider) (SpeechProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "openai", "openai-compat":
		// 百炼兼容模式不提供 /audio/speech，语音合成走原生接口。
		if rp.ProviderKey == "dashscope" {
			if isQwenAudioRealtimeTTSModel(rp.Model) {
				return &dashscopeQwenTTS{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, model: rp.Model, params: rp.Params}, nil
			}
			return &dashscopeTTS{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// 火山方舟兼容模式不提供语音合成，改走豆包语音技术接口。
		if rp.ProviderKey == "volcengine" {
			return &volcTTS{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// MiniMax 语音合成走原生 T2A v2 接口（返回 hex 音频）。
		if rp.ProviderKey == "minimax" {
			return &minimaxTTS{minimaxClient{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}}, nil
		}
		return &openAICompat{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpointOverride: rp.Endpoint, params: rp.Params}, nil
	default:
		return nil, fmt.Errorf("适配器 %s 暂未实现语音能力，请在目录中选用 openai-compat 厂商", rp.Adapter)
	}
}

func videoProviderFor(rp resolvedProvider) (VideoProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "openai", "openai-compat":
		// 百炼兼容模式不提供视频接口，走万相原生异步接口。
		if rp.ProviderKey == "dashscope" {
			return &dashscopeVideo{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// MiniMax 海螺视频走 v2 原生异步接口。
		if rp.ProviderKey == "minimax" {
			return &minimaxVideo{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// 火山方舟 Seedance 走 /contents/generations/tasks 异步接口。
		if rp.ProviderKey == "volcengine" {
			return &arkVideo{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// 智谱 CogVideoX 走 /videos/generations + /async-result。
		if rp.ProviderKey == "zhipu" {
			return &zhipuVideo{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// a6api 等聚合站只接受 JSON 提交（multipart 会被判为 JSON 不完整），
		// 且不支持 fps、n 等 OpenAI 扩展字段。
		if rp.ProviderKey == "a6api" {
			return &openAIVideo{
				baseURL:  rp.BaseURL,
				apiKey:   rp.APIKey,
				endpoint: rp.Endpoint,
				params:   rp.Params,
				jsonBody: true,
			}, nil
		}
		// 其余兼容厂商（含三方中转）按 OpenAI /videos 协议提交。
		return &openAIVideo{
			baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params,
			strictOpenAI: rp.ProviderKey == "openai",
		}, nil
	case "minimax":
		return &minimaxVideo{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	case "kling":
		return &klingVideo{klingClient{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}}, nil
	case "volc-visual":
		return &volcVisual{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	default:
		return nil, fmt.Errorf("厂商 %s 的视频接口尚未接入，开发环境可使用 mock 厂商", rp.ProviderKey)
	}
}

func digitalHumanProviderFor(rp resolvedProvider) (DigitalHumanProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "image-human":
		return &imageHuman{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	case "volc-visual":
		return &volcVisual{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	case "vidu":
		return &vidu{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	case "openai-compat":
		if strings.EqualFold(rp.ProviderKey, "dashscope") || isAliyunMaasURL(rp.BaseURL) || strings.Contains(strings.ToLower(rp.Model), "liveportrait") {
			return &dashscopeLivePortrait{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		return nil, fmt.Errorf("厂商 %s 的数字人接口尚未接入，开发环境可使用 mock 厂商", rp.ProviderKey)
	default:
		return nil, fmt.Errorf("厂商 %s 的数字人接口尚未接入，开发环境可使用 mock 厂商", rp.ProviderKey)
	}
}

func transcriptionProviderFor(rp resolvedProvider) (TranscriptionProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "openai", "openai-compat":
		// 火山方舟兼容接口不提供语音转写，改走豆包语音技术接口。
		if rp.ProviderKey == "volcengine" {
			return &volcASR{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// MiniMax 语音识别走原生 /speech_to_text 接口。
		if rp.ProviderKey == "minimax" {
			return &minimaxASR{minimaxClient: minimaxClient{
				baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params,
			}}, nil
		}
		// 阿里云百炼兼容模式没有 /audio/transcriptions，改走原生语音识别接口（含 filetrans 异步任务）。
		if rp.ProviderKey == "dashscope" || strings.Contains(strings.ToLower(rp.BaseURL), "dashscope.aliyuncs.com") {
			return &dashscopeASR{
				baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params,
			}, nil
		}
		return &openAICompat{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpointOverride: rp.Endpoint, params: rp.Params}, nil
	default:
		return nil, fmt.Errorf("适配器 %s 暂未实现语音识别能力，请在目录中选用 openai-compat 厂商", rp.Adapter)
	}
}

func musicProviderFor(rp resolvedProvider) (MusicProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "yinchao":
		return &yinchaoMusic{baseURL: rp.BaseURL, apiKey: rp.APIKey}, nil
	case "openai", "openai-compat":
		// MiniMax 音乐生成走原生 /music_generation 接口。
		if rp.ProviderKey == "minimax" {
			return &minimaxMusic{minimaxClient{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}}, nil
		}
		// 火山方舟 Seed-Music 走 /contents/generations/tasks 异步接口。
		if rp.ProviderKey == "volcengine" {
			return &arkMusic{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// 阿里云百炼 HappyShrimp 走华北2业务空间专属域名的音乐异步接口。
		if rp.ProviderKey == "dashscope" || strings.Contains(strings.ToLower(rp.BaseURL), "dashscope.aliyuncs.com") || strings.Contains(strings.ToLower(rp.BaseURL), "maas.aliyuncs.com") {
			return &dashscopeMusic{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		return nil, fmt.Errorf("厂商 %s 的音乐接口尚未接入，开发环境可使用 mock 厂商", rp.ProviderKey)
	case "minimax":
		return &minimaxMusic{minimaxClient{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}}, nil
	default:
		return nil, fmt.Errorf("厂商 %s 的音乐接口尚未接入，开发环境可使用 mock 厂商", rp.ProviderKey)
	}
}

func embeddingProviderFor(rp resolvedProvider) (EmbeddingProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "openai", "openai-compat":
		// 方舟兼容模式不提供 /embeddings，走多模态向量接口。
		if rp.ProviderKey == "volcengine" {
			return &arkEmbedding{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// 百炼视觉向量模型走原生多模态向量接口。
		if rp.ProviderKey == "dashscope" && strings.Contains(strings.ToLower(rp.Model), "vision") {
			return &dashscopeEmbedding{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		return &openAICompat{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpointOverride: rp.Endpoint, params: rp.Params}, nil
	default:
		return nil, fmt.Errorf("适配器 %s 暂未实现向量化能力，请在目录中选用 openai-compat 厂商", rp.Adapter)
	}
}

func rerankProviderFor(rp resolvedProvider) (RerankProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "openai", "openai-compat":
		// 百炼兼容模式没有 /rerank，走原生文本重排接口。
		if rp.ProviderKey == "dashscope" {
			return &dashscopeRerank{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		return &rerankCompat{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	case "rerank":
		return &rerankCompat{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	default:
		return nil, fmt.Errorf("适配器 %s 暂未实现重排能力，请在目录中选用 openai-compat 厂商", rp.Adapter)
	}
}

func moderationProviderFor(rp resolvedProvider) (ModerationProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "openai", "openai-compat":
		return &moderationCompat{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	default:
		return nil, fmt.Errorf("适配器 %s 暂未实现内容审核能力，请在目录中选用 openai-compat 厂商", rp.Adapter)
	}
}

func audioProviderFor(rp resolvedProvider) (AudioProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch rp.Adapter {
	case "openai", "openai-compat":
		// 百炼兼容模式没有音频生成接口，走千问音频多模态接口。
		if rp.ProviderKey == "dashscope" {
			return &dashscopeAudio{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		// 火山方舟音频生成走同步 /contents/generations 接口。
		if rp.ProviderKey == "volcengine" {
			return &arkAudio{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
		}
		return &openAIAudio{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	default:
		return nil, fmt.Errorf("适配器 %s 暂未实现音频生成能力，请在目录中选用 openai-compat 厂商", rp.Adapter)
	}
}

func voiceCloneProviderFor(rp resolvedProvider) (VoiceCloneProvider, error) {
	if rp.Mock {
		return mockProvider{providerKey: rp.ProviderKey}, nil
	}
	switch {
	case rp.ProviderKey == "dashscope":
		return &dashscopeVoiceClone{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}, nil
	case rp.ProviderKey == "minimax":
		return &minimaxVoiceClone{minimaxClient{baseURL: rp.BaseURL, apiKey: rp.APIKey, endpoint: rp.Endpoint, params: rp.Params}}, nil
	}
	return nil, fmt.Errorf("厂商 %s 的音色复刻接口尚未接入，开发环境可使用 mock 厂商", rp.ProviderKey)
}

// openAICompat OpenAI 兼容适配器（对话 / 生图）。
type openAICompat struct {
	baseURL string
	apiKey  string
	// endpointOverride 模型级请求地址：完整 URL 或相对路径；为空时使用默认路径。
	endpointOverride string
	// params 模型级专属参数，合并进请求体。
	params map[string]any
	// refImageMode 参考图传递方式：空值走 /images/edits；"image" 走 /images/generations 的 image 字段（火山方舟）。
	refImageMode string
	// volcImage 火山方舟生图：不支持 n，多图需用 sequential_image_generation。
	volcImage bool
}

func (p *openAICompat) Name() string { return "openai-compat" }

func (p *openAICompat) endpoint(path string) string {
	base := strings.TrimRight(strings.TrimSpace(p.baseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	return base + path
}

// resolveURL 按「模型配置地址 > 默认路径」解析实际请求地址。
func (p *openAICompat) resolveURL(defPath string) string {
	ep := strings.TrimSpace(p.endpointOverride)
	if ep == "" {
		return p.endpoint(defPath)
	}
	if strings.HasPrefix(ep, "http://") || strings.HasPrefix(ep, "https://") {
		return ep
	}
	if !strings.HasPrefix(ep, "/") {
		ep = "/" + ep
	}
	return p.endpoint(ep)
}

// mergeParams 把模型级参数合并到请求体中，不覆盖已有键。
func (p *openAICompat) mergeParams(body map[string]any) {
	for k, v := range p.params {
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
}

// withParams 将模型级参数合并进序列化后的 JSON 请求体。
func (p *openAICompat) withParams(raw []byte) ([]byte, error) {
	if len(p.params) == 0 {
		return raw, nil
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	p.mergeParams(body)
	return json.Marshal(body)
}

type openAIChatBody struct {
	Model         string        `json:"model"`
	Messages      []ChatMessage `json:"messages"`
	Stream        bool          `json:"stream"`
	StreamOptions *struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options,omitempty"`
	Temperature float64 `json:"temperature,omitempty"`
	MaxTokens   int     `json:"max_tokens,omitempty"`
}

// Chat 发起 OpenAI 兼容流式对话，返回增量通道。
func (p *openAICompat) Chat(ctx context.Context, req ChatRequest) (<-chan ChatChunk, error) {
	body := openAIChatBody{
		Model:       req.Model,
		Messages:    req.Messages,
		Stream:      true,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
	}
	body.StreamOptions = &struct {
		IncludeUsage bool `json:"include_usage"`
	}{IncludeUsage: true}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	if raw, err = p.withParams(raw); err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.resolveURL("/chat/completions"), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	ch := make(chan ChatChunk, 16)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		send := func(c ChatChunk) bool {
			select {
			case ch <- c:
				return true
			case <-ctx.Done():
				return false
			}
		}
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		sawFinish := false
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, ":") {
				continue
			}
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if payload == "[DONE]" {
				send(ChatChunk{Done: true})
				return
			}
			var errFrame struct {
				Error json.RawMessage `json:"error"`
			}
			if json.Unmarshal([]byte(payload), &errFrame) == nil && len(errFrame.Error) > 0 && string(errFrame.Error) != "null" {
				message := strings.Trim(string(errFrame.Error), "\"")
				var detail struct {
					Message string `json:"message"`
					Code    any    `json:"code"`
					Type    string `json:"type"`
				}
				if json.Unmarshal(errFrame.Error, &detail) == nil && detail.Message != "" {
					message = detail.Message
				}
				send(ChatChunk{Err: fmt.Errorf("上游流错误: %s", message)})
				return
			}
			var chunk struct {
				Choices []struct {
					Delta struct {
						Content          string `json:"content"`
						ReasoningContent string `json:"reasoning_content"`
					} `json:"delta"`
					FinishReason string `json:"finish_reason"`
				} `json:"choices"`
				Usage *struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
					PromptCacheHit   int `json:"prompt_cache_hit_tokens"`
				} `json:"usage"`
			}
			if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
				continue
			}
			out := ChatChunk{}
			if len(chunk.Choices) > 0 {
				out.Delta = chunk.Choices[0].Delta.Content
				out.Reasoning = chunk.Choices[0].Delta.ReasoningContent
				out.FinishReason = chunk.Choices[0].FinishReason
				if out.FinishReason != "" {
					sawFinish = true
				}
			}
			if chunk.Usage != nil {
				out.Usage = &Usage{
					PromptTokens:     chunk.Usage.PromptTokens,
					CompletionTokens: chunk.Usage.CompletionTokens,
					CachedTokens:     chunk.Usage.PromptCacheHit,
				}
			}
			if out.Delta == "" && out.Reasoning == "" && out.Usage == nil && out.FinishReason == "" {
				continue
			}
			if !send(out) {
				return
			}
		}
		if ctx.Err() != nil {
			return
		}
		if err := scanner.Err(); err != nil {
			slog.WarnContext(ctx, "openai compat stream read failed", "error", err)
			send(ChatChunk{Err: fmt.Errorf("读取上游流失败: %w", err)})
			return
		}
		if sawFinish {
			// 部分兼容服务商在 finish_reason 后直接关闭连接，不发送 [DONE]。
			send(ChatChunk{Done: true})
			return
		}
		send(ChatChunk{Err: fmt.Errorf("上游流未正常结束")})
	}()
	return ch, nil
}

// Generate 调用 OpenAI 兼容生图接口。
func (p *openAICompat) Generate(ctx context.Context, req ImageRequest) (*ImageResult, error) {
	refs := imageRefsOf(req)
	if len(refs) > 0 && p.refImageMode != "image" {
		return p.generateEdit(ctx, req)
	}
	n := req.N
	if n <= 0 {
		n = 1
	}
	// 方舟不支持 n，且部分模型不支持组图：多张时拆成多次单图请求再合并
	if p.volcImage && n > 1 {
		merged := &ImageResult{}
		for i := 0; i < n; i++ {
			one := req
			one.N = 1
			res, err := p.generateOnce(ctx, one)
			if err != nil {
				return nil, err
			}
			merged.Outputs = append(merged.Outputs, res.Outputs...)
		}
		return merged, nil
	}
	return p.generateOnce(ctx, req)
}

// generateOnce 发起一次生图请求。
func (p *openAICompat) generateOnce(ctx context.Context, req ImageRequest) (*ImageResult, error) {
	refs := imageRefsOf(req)
	n := req.N
	if n <= 0 {
		n = 1
	}
	// 动图输出由模型自行决定画面尺寸与帧数，请求里不能同时携带 size / aspect_ratio / n。
	gif := strings.EqualFold(strings.TrimSpace(req.OutputFormat), "gif")
	body := map[string]any{
		"model":  req.Model,
		"prompt": req.Prompt,
	}
	if gif {
		body["output_format"] = "gif"
	} else {
		if !p.volcImage {
			body["n"] = n
		}
		if req.Size != "" {
			body["size"] = req.Size
		}
	}
	// 支持 image 字段的厂商（火山方舟）：图生图仍走 /images/generations
	if !gif && len(refs) > 0 {
		images := make([]string, 0, len(refs))
		for _, ref := range refs {
			value, err := p.refImageValue(ctx, ref)
			if err != nil {
				return nil, err
			}
			images = append(images, value)
		}
		if len(images) == 1 {
			body["image"] = images[0]
		} else {
			body["image"] = images
		}
	}
	p.mergeParams(body)
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	resp, err := doUpstream(ctx, func() (*http.Request, error) {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.resolveURL("/images/generations"), bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if p.apiKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
		}
		return httpReq, nil
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return parseImageResponse(resp)
}

// parseImageResponse 解析 OpenAI 兼容的生图 / 改图响应。
func parseImageResponse(resp *http.Response) (*ImageResult, error) {
	var parsed struct {
		Data []struct {
			URL           string `json:"url"`
			B64JSON       string `json:"b64_json"`
			RevisedPrompt string `json:"revised_prompt"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	result := &ImageResult{}
	for _, item := range parsed.Data {
		out := ImageOutput{URL: item.URL, Mime: "image/png"}
		if item.RevisedPrompt != "" {
			result.RevisedPrompt = item.RevisedPrompt
		}
		if out.URL == "" && item.B64JSON != "" {
			decoded, err := decodeBase64(item.B64JSON)
			if err != nil {
				continue
			}
			out.Data = decoded
			// 部分模型返回 GIF 动图，按实际内容识别 MIME，避免按 PNG 落库。
			if detected := http.DetectContentType(decoded); strings.HasPrefix(detected, "image/") {
				out.Mime = detected
			}
		}
		if out.URL != "" || len(out.Data) > 0 {
			result.Outputs = append(result.Outputs, out)
		}
	}
	if len(result.Outputs) == 0 {
		return nil, fmt.Errorf("上游未返回图像结果")
	}
	return result, nil
}

// generateEdit 走 OpenAI 兼容的图片编辑接口，参考图以 multipart 上传。
func (p *openAICompat) generateEdit(ctx context.Context, req ImageRequest) (*ImageResult, error) {
	refs := imageRefsOf(req)
	if len(refs) == 0 {
		return nil, fmt.Errorf("缺少参考图")
	}
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	_ = writer.WriteField("model", req.Model)
	_ = writer.WriteField("prompt", req.Prompt)
	if req.N > 0 {
		_ = writer.WriteField("n", fmt.Sprint(req.N))
	}
	if req.Size != "" {
		_ = writer.WriteField("size", req.Size)
	}
	// 模型级参数（如智谱的 watermark_enabled=false）同样需要写入表单，
	// 否则带参考图的改图请求会丢掉关闭水印等配置。
	for key, value := range p.params {
		switch key {
		case "model", "prompt", "n", "size", "image", "image[]", "output_format":
			continue
		}
		switch v := value.(type) {
		case string:
			_ = writer.WriteField(key, v)
		case bool:
			_ = writer.WriteField(key, fmt.Sprint(v))
		case float64:
			_ = writer.WriteField(key, fmt.Sprint(v))
		case int:
			_ = writer.WriteField(key, fmt.Sprint(v))
		}
	}
	// 多图时使用 image[] 字段，单图沿用 image 以兼容旧接口。
	field := "image"
	if len(refs) > 1 {
		field = "image[]"
	}
	for i, ref := range refs {
		data, mime, err := loadRefImage(ctx, ref)
		if err != nil {
			return nil, err
		}
		name := fmt.Sprintf("reference-%d.png", i+1)
		if strings.Contains(mime, "jpeg") || strings.Contains(mime, "jpg") {
			name = fmt.Sprintf("reference-%d.jpg", i+1)
		}
		part, err := writer.CreateFormFile(field, name)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(data); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	rawForm := buf.Bytes()
	resp, err := doUpstream(ctx, func() (*http.Request, error) {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.resolveURL("/images/edits"), bytes.NewReader(rawForm))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", writer.FormDataContentType())
		if p.apiKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
		}
		return httpReq, nil
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return parseImageResponse(resp)
}

// refImageValue 参考图取值：公网地址直接透传，其余转成 base64 data URL。
func (p *openAICompat) refImageValue(ctx context.Context, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw, nil
	}
	data, mime, err := loadRefImage(ctx, raw)
	if err != nil {
		return "", err
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// loadRefImage 解析参考图：data URL 直接解码，公网地址则下载。
func loadRefImage(ctx context.Context, raw string) ([]byte, string, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "data:") {
		comma := strings.Index(raw, ",")
		if comma < 0 {
			return nil, "", fmt.Errorf("参考图格式不正确")
		}
		header := raw[len("data:"):comma]
		mime := "image/png"
		if i := strings.Index(header, ";"); i >= 0 {
			mime = strings.TrimSpace(header[:i])
		}
		if !strings.HasPrefix(mime, "image/") {
			return nil, "", fmt.Errorf("参考图需为图片")
		}
		if strings.Contains(header, "base64") {
			data, err := decodeBase64(raw[comma+1:])
			if err != nil {
				return nil, "", fmt.Errorf("参考图解析失败")
			}
			return data, mime, nil
		}
		return []byte(raw[comma+1:]), mime, nil
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return nil, "", fmt.Errorf("参考图地址不合法")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("下载参考图失败: 上游返回 %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, "", err
	}
	mime := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if i := strings.Index(mime, ";"); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	if mime == "" {
		mime = "image/png"
	}
	return data, mime, nil
}

// Speech 调用 OpenAI 兼容语音合成接口。
func (p *openAICompat) Speech(ctx context.Context, req SpeechRequest) (*SpeechResult, error) {
	format := strings.TrimSpace(req.Format)
	if format == "" {
		format = "mp3"
	}
	voice := strings.TrimSpace(req.Voice)
	if voice == "" {
		voice = "alloy"
	}
	body := map[string]any{
		"model":           req.Model,
		"input":           req.Input,
		"voice":           voice,
		"response_format": format,
	}
	if req.Speed > 0 {
		body["speed"] = req.Speed
	}
	p.mergeParams(body)
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.resolveURL("/audio/speech"), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("上游未返回音频数据")
	}
	mime := "audio/mpeg"
	switch format {
	case "wav":
		mime = "audio/wav"
	case "opus":
		mime = "audio/ogg"
	case "aac":
		mime = "audio/aac"
	case "flac":
		mime = "audio/flac"
	}
	return &SpeechResult{Data: data, Mime: mime}, nil
}

// Transcribe 调用 OpenAI 兼容语音识别接口（multipart 上传音频）。
// 优先请求 verbose_json 以拿到分句时间戳，上游不支持时自动回退普通 json。
func (p *openAICompat) Transcribe(ctx context.Context, req TranscriptionRequest) (*TranscriptionResult, error) {
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "audio.wav"
	}
	var lastErr error
	for _, format := range []string{"verbose_json", ""} {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		part, err := writer.CreateFormFile("file", filename)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(req.Data); err != nil {
			return nil, err
		}
		if err := writer.WriteField("model", req.Model); err != nil {
			return nil, err
		}
		if format != "" {
			if err := writer.WriteField("response_format", format); err != nil {
				return nil, err
			}
		}
		if language := strings.TrimSpace(req.Language); language != "" {
			if err := writer.WriteField("language", language); err != nil {
				return nil, err
			}
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.resolveURL("/audio/transcriptions"), bytes.NewReader(buf.Bytes()))
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", writer.FormDataContentType())
		if p.apiKey != "" {
			httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
		}
		resp, err := httpClient.Do(httpReq)
		if err != nil {
			return nil, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			snippet := strings.TrimSpace(string(body))
			if len(snippet) > 512 {
				snippet = snippet[:512]
			}
			lastErr = fmt.Errorf("上游返回 %d: %s", resp.StatusCode, snippet)
			if format == "" || (resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusUnprocessableEntity && resp.StatusCode != http.StatusNotFound) {
				return nil, lastErr
			}
			continue
		}
		var out struct {
			Text     string  `json:"text"`
			Duration float64 `json:"duration"`
			Segments []struct {
				Start float64 `json:"start"`
				End   float64 `json:"end"`
				Text  string  `json:"text"`
			} `json:"segments"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, fmt.Errorf("解析转写结果失败: %w", err)
		}
		result := &TranscriptionResult{Text: strings.TrimSpace(out.Text), Duration: out.Duration}
		for _, seg := range out.Segments {
			text := strings.TrimSpace(seg.Text)
			if text == "" || seg.End <= seg.Start {
				continue
			}
			result.Segments = append(result.Segments, TranscriptionSegment{Start: seg.Start, End: seg.End, Text: text})
		}
		if result.Text == "" && len(result.Segments) > 0 {
			parts := make([]string, 0, len(result.Segments))
			for _, seg := range result.Segments {
				parts = append(parts, seg.Text)
			}
			result.Text = strings.Join(parts, " ")
		}
		if result.Text == "" {
			return nil, fmt.Errorf("上游未返回转写文本")
		}
		if result.Duration <= 0 && len(result.Segments) > 0 {
			result.Duration = result.Segments[len(result.Segments)-1].End
		}
		return result, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("语音识别失败")
	}
	return nil, lastErr
}

// Embed 调用 OpenAI 兼容的 /embeddings 接口。
func (p *openAICompat) Embed(ctx context.Context, req EmbeddingRequest) (*EmbeddingResult, error) {
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = "text-embedding-3-small"
	}
	raw, err := json.Marshal(map[string]any{"model": model, "input": req.Input})
	if err != nil {
		return nil, err
	}
	if raw, err = p.withParams(raw); err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.resolveURL("/embeddings"), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("上游返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	var out struct {
		Data []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			TotalTokens int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	vectors := make([][]float64, 0, len(out.Data))
	for _, item := range out.Data {
		vectors = append(vectors, item.Embedding)
	}
	return &EmbeddingResult{Vectors: vectors, Tokens: out.Usage.TotalTokens}, nil
}

// mockProvider 开发环境无密钥时的回退实现，保证链路可演示。
type mockProvider struct {
	providerKey string
}

// Embed 使用字符哈希生成确定性向量，便于本地验证混合检索链路。
func (m mockProvider) Embed(_ context.Context, req EmbeddingRequest) (*EmbeddingResult, error) {
	vectors := make([][]float64, 0, len(req.Input))
	for _, text := range req.Input {
		vec := make([]float64, 64)
		for i, r := range text {
			vec[i%64] += float64((r%97)+1) / 97
		}
		var norm float64
		for _, v := range vec {
			norm += v * v
		}
		if norm > 0 {
			norm = math.Sqrt(norm)
			for i := range vec {
				vec[i] /= norm
			}
		}
		vectors = append(vectors, vec)
	}
	return &EmbeddingResult{Vectors: vectors, Tokens: estimateTokens(strings.Join(req.Input, " "))}, nil
}

func (m mockProvider) Name() string {
	if m.providerKey == "" {
		return "mock"
	}
	return m.providerKey
}

func (m mockProvider) Chat(ctx context.Context, req ChatRequest) (<-chan ChatChunk, error) {
	last := ""
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			last = req.Messages[i].Content
			break
		}
	}
	reply := fmt.Sprintf("【演示响应】已收到：%s\n\n当前未配置厂商密钥，这是内置 Mock 适配器的流式回复，用于验证 SSE、会话与用量链路。配置厂商密钥后即可切换到真实模型。", truncateRunes(last, 60))
	ch := make(chan ChatChunk, 8)
	go func() {
		defer close(ch)
		for _, part := range splitRunes(reply, 6) {
			select {
			case ch <- ChatChunk{Delta: part}:
			case <-ctx.Done():
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		select {
		case ch <- ChatChunk{
			FinishReason: "stop",
			Done:         true,
			Usage: &Usage{
				PromptTokens:     estimateTokens(last),
				CompletionTokens: estimateTokens(reply),
			},
		}:
		case <-ctx.Done():
		}
	}()
	return ch, nil
}

func (m mockProvider) Generate(ctx context.Context, req ImageRequest) (*ImageResult, error) {
	n := req.N
	if n <= 0 {
		n = 1
	}
	if n > 4 {
		n = 4
	}
	result := &ImageResult{}
	for i := 1; i <= n; i++ {
		result.Outputs = append(result.Outputs, ImageOutput{
			Data: []byte(mockSVG(req.Prompt, i, n)),
			Mime: "image/svg+xml",
		})
	}
	return result, nil
}

func (m mockProvider) Speech(ctx context.Context, req SpeechRequest) (*SpeechResult, error) {
	seconds := len([]rune(req.Input))/8 + 1
	if seconds < 1 {
		seconds = 1
	}
	if seconds > 8 {
		seconds = 8
	}
	return &SpeechResult{Data: mockWAV(seconds), Mime: "audio/wav"}, nil
}

func (m mockProvider) GenerateVideo(ctx context.Context, req VideoRequest) (*VideoResult, error) {
	return &VideoResult{Data: mockVideo(), Mime: "video/mp4", Duration: 1}, nil
}

func (m mockProvider) GenerateDigitalHuman(ctx context.Context, req DigitalHumanRequest) (*DigitalHumanResult, error) {
	return &DigitalHumanResult{Data: mockVideo(), Mime: "video/mp4", Duration: 1}, nil
}

func (m mockProvider) Transcribe(ctx context.Context, req TranscriptionRequest) (*TranscriptionResult, error) {
	// 16bit 单声道 16kHz 的 WAV 每秒约 32KB，其余格式按 64KB/s 估算。
	bytesPerSecond := 32000
	if !strings.Contains(strings.ToLower(req.Mime), "wav") {
		bytesPerSecond = 64000
	}
	duration := float64(len(req.Data)) / float64(bytesPerSecond)
	if duration < 1 {
		duration = 1
	}
	if duration > 600 {
		duration = 600
	}
	text := fmt.Sprintf("【演示转写】这是一段由内置 Mock 适配器生成的语音识别结果，用于验证上传、转写与计费链路。识别时长约 %.0f 秒，配置厂商密钥后即可返回真实文本。", duration)
	return &TranscriptionResult{Text: text, Duration: math.Round(duration)}, nil
}

func (m mockProvider) GenerateMusic(ctx context.Context, req MusicRequest) (*MusicResult, error) {
	seconds := req.Duration
	if seconds <= 0 {
		seconds = 10
	}
	if seconds > 30 {
		seconds = 30
	}
	return &MusicResult{Data: mockMusic(seconds), Mime: "audio/wav", Duration: seconds}, nil
}

// Rerank 按查询与文档的字重合度给出确定性分数，便于本地验证重排链路。
func (m mockProvider) Rerank(_ context.Context, req RerankRequest) (*RerankResult, error) {
	queryRunes := map[rune]bool{}
	for _, r := range req.Query {
		queryRunes[r] = true
	}
	total := len([]rune(req.Query))
	if total == 0 {
		total = 1
	}
	items := make([]RerankItem, 0, len(req.Documents))
	for i, doc := range req.Documents {
		hit := 0
		for _, r := range doc {
			if queryRunes[r] {
				hit++
			}
		}
		items = append(items, RerankItem{Index: i, Score: float64(hit) / float64(total), Document: doc})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Score == items[j].Score {
			return items[i].Index < items[j].Index
		}
		return items[i].Score > items[j].Score
	})
	if req.TopN > 0 && len(items) > req.TopN {
		items = items[:req.TopN]
	}
	return &RerankResult{Items: items}, nil
}

// Moderate 演示审核：统一返回未违规，便于验证接口与计费链路。
func (m mockProvider) Moderate(_ context.Context, req ModerationRequest) (*ModerationResult, error) {
	items := make([]ModerationItem, 0, len(req.Input))
	for range req.Input {
		items = append(items, ModerationItem{
			Flagged: false, Categories: map[string]bool{"mock": false}, Scores: map[string]float64{"mock": 0},
		})
	}
	return &ModerationResult{Items: items}, nil
}

// GenerateAudio 演示音频生成：按字数估算时长返回一段 WAV。
func (m mockProvider) GenerateAudio(_ context.Context, req AudioRequest) (*AudioResult, error) {
	seconds := len([]rune(req.Text))/4 + 1
	if seconds > 10 {
		seconds = 10
	}
	return &AudioResult{Data: mockWAV(seconds), Mime: "audio/wav", Duration: float64(seconds)}, nil
}

// CloneVoice 演示音色复刻：返回一个可复用的伪音色 ID。
func (m mockProvider) CloneVoice(_ context.Context, req VoiceCloneRequest) (*VoiceCloneResult, error) {
	target := strings.TrimSpace(req.TargetModel)
	if target == "" {
		target = "mock-tts"
	}
	return &VoiceCloneResult{VoiceID: fmt.Sprintf("mock-voice-%d", time.Now().UnixNano()), Provider: m.Name(), TargetModel: target}, nil
}

func (m mockProvider) DesignVoice(_ context.Context, req VoiceDesignRequest) (*VoiceDesignResult, error) {
	target := strings.TrimSpace(req.TargetModel)
	if target == "" {
		target = "mock-tts"
	}
	return &VoiceDesignResult{
		VoiceID: fmt.Sprintf("mock-voice-design-%d", time.Now().UnixNano()), Provider: m.Name(), TargetModel: target,
	}, nil
}

// mockMusic 生成一段带简单旋律的 WAV，用于无密钥环境演示音乐生成链路。
func mockMusic(seconds int) []byte {
	const (
		sampleRate = 16000
		channels   = 1
		bits       = 16
	)
	// C 大调五声音阶，循环演奏。
	notes := []float64{523.25, 587.33, 659.25, 783.99, 880.0, 783.99, 659.25, 587.33}
	samples := sampleRate * seconds
	dataSize := samples * channels * bits / 8
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], channels)
	binary.LittleEndian.PutUint32(buf[24:28], sampleRate)
	binary.LittleEndian.PutUint32(buf[28:32], sampleRate*channels*bits/8)
	binary.LittleEndian.PutUint16(buf[32:34], channels*bits/8)
	binary.LittleEndian.PutUint16(buf[34:36], bits)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	noteSamples := sampleRate / 2 // 每个音符 0.5 秒
	for i := 0; i < samples; i++ {
		freq := notes[(i/noteSamples)%len(notes)]
		// 单个音符内做淡入淡出，避免爆音。
		pos := i % noteSamples
		envelope := math.Sin(math.Pi * float64(pos) / float64(noteSamples))
		value := int16(5000 * envelope * math.Sin(2*math.Pi*freq*float64(pos)/sampleRate))
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(value))
	}
	return buf
}

// mockWAV 生成一段可播放的 16bit PCM 提示音，用于无密钥环境演示语音链路。
func mockWAV(seconds int) []byte {
	const (
		sampleRate = 16000
		channels   = 1
		bits       = 16
	)
	samples := sampleRate * seconds
	dataSize := samples * channels * bits / 8
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], channels)
	binary.LittleEndian.PutUint32(buf[24:28], sampleRate)
	binary.LittleEndian.PutUint32(buf[28:32], sampleRate*channels*bits/8)
	binary.LittleEndian.PutUint16(buf[32:34], channels*bits/8)
	binary.LittleEndian.PutUint16(buf[34:36], bits)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	freq := 440.0
	for i := 0; i < samples; i++ {
		// 每 0.4 秒一个渐变，避免长音过于刺耳。
		envelope := math.Sin(math.Pi * float64(i%6400) / 6400)
		value := int16(6000 * envelope * math.Sin(2*math.Pi*freq*float64(i)/sampleRate))
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(value))
	}
	return buf
}

func mockSVG(prompt string, index, total int) string {
	text := html.EscapeString(truncateRunes(prompt, 40))
	label := fmt.Sprintf("MOCK %d/%d", index, total)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="768" height="768" viewBox="0 0 768 768">
<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">
<stop offset="0%%" stop-color="#2f6bff"/><stop offset="100%%" stop-color="#7ad9ff"/></linearGradient></defs>
<rect width="768" height="768" fill="url(#g)"/>
<circle cx="600" cy="160" r="120" fill="rgba(255,255,255,0.18)"/>
<text x="48" y="120" font-family="sans-serif" font-size="30" fill="#ffffff" opacity="0.85">%s</text>
<text x="48" y="400" font-family="sans-serif" font-size="40" font-weight="bold" fill="#ffffff">%s</text>
<text x="48" y="700" font-family="sans-serif" font-size="22" fill="#ffffff" opacity="0.8">chongsheng-aigc · mock image</text>
</svg>`, label, text)
}

func decodeBase64(raw string) ([]byte, error) {
	if strings.HasPrefix(raw, "data:") {
		if idx := strings.Index(raw, ","); idx >= 0 {
			raw = raw[idx+1:]
		}
	}
	return base64.StdEncoding.DecodeString(raw)
}

func truncateRunes(s string, n int) string {
	runes := []rune(strings.TrimSpace(s))
	if len(runes) <= n {
		return string(runes)
	}
	return string(runes[:n]) + "…"
}

func splitRunes(s string, size int) []string {
	runes := []rune(s)
	if size <= 0 {
		size = 8
	}
	out := make([]string, 0, len(runes)/size+1)
	for i := 0; i < len(runes); i += size {
		end := i + size
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[i:end]))
	}
	if len(out) == 0 {
		out = append(out, "")
	}
	return out
}

func estimateTokens(s string) int {
	n := len([]rune(s))
	if n == 0 {
		return 0
	}
	tokens := n / 2
	if tokens == 0 {
		tokens = 1
	}
	return tokens
}
