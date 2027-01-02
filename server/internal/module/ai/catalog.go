package ai

import (
	"encoding/json"
	"sort"
	"strings"
)

// ModelSpec 目录中的模型元数据，用于后台选型与前端下拉。
type ModelSpec struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Capability string `json:"capability"`
	Unit       string `json:"unit"`
	Spec       string `json:"spec,omitempty"`
	Default    bool   `json:"default,omitempty"`
	// Badge 模型标签：如 New、热门、优惠、超值，用于客户端模型选择展示。
	Badge string `json:"badge,omitempty"`
	// Endpoint 模型级请求地址：可填完整 URL，或相对厂商根地址的路径；留空使用适配器默认路径。
	Endpoint string `json:"endpoint,omitempty"`
	// Params 模型级专属请求参数，请求时会合并到厂商请求体中。
	Params map[string]any `json:"params,omitempty"`
	// Weight 权重：同能力模型排序与默认优先级，数值越大越优先。
	Weight int `json:"weight,omitempty"`
	// InputTypes 模型支持的输入文件类型：text / image / video / audio / file。
	InputTypes []string `json:"inputTypes,omitempty"`
	// OutputTypes 模型支持的输出文件类型：text / image / video / audio / file。
	OutputTypes []string `json:"outputTypes,omitempty"`
	// InputLimits 按输入文件类型的限制：text 为最大字数，其余为可上传数量。
	InputLimits map[string]int `json:"inputLimits,omitempty"`
	// ParamDefs 模型可配置参数（如清晰度、时长），用于后台配置与价目组合。
	ParamDefs []ModelParam `json:"paramDefs,omitempty"`
	// Prices 按参数组合配置的价目；Match 为空表示该模型的默认价格。
	Prices []ModelPrice `json:"prices,omitempty"`
}

// ModelParam 模型参数定义，参数值可作为价目组合的匹配维度。
type ModelParam struct {
	Key     string        `json:"key"`
	Name    string        `json:"name"`
	Type    string        `json:"type,omitempty"`
	Options []string      `json:"options,omitempty"`
	Items   []ParamOption `json:"items,omitempty"`
	Default string        `json:"default,omitempty"`
	Unit    string        `json:"unit,omitempty"`
	// AutoSupported 该参数是否支持「自动」：关闭后创作端不展示自动选项。
	AutoSupported bool `json:"autoSupported"`
}

// ParamOption 带描述的参数选项，用于音色等需要展示名称与属性的参数。
type ParamOption struct {
	Value       string   `json:"value"`
	Label       string   `json:"label,omitempty"`
	Description string   `json:"description,omitempty"`
	Age         string   `json:"age,omitempty"`
	Gender      string   `json:"gender,omitempty"`
	Language    string   `json:"language,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}

// PriceTier 一组价格：成本价、进件价、零售价、建议零售价。
type PriceTier struct {
	CostPrice    float64 `json:"costPrice"`
	InboundPrice float64 `json:"inboundPrice"`
	RetailPrice  float64 `json:"retailPrice"`
	SuggestPrice float64 `json:"suggestPrice"`
}

// ModelPrice 模型价目：Match 命中全部参数组合时生效，匹配键越多优先级越高。
// 基础价按输出/生成量计费；输入价格按输入类型分别配置（文本/图片/视频/音频），
// 未配置的输入类型不计算输入费用。
type ModelPrice struct {
	Match        map[string]string `json:"match,omitempty"`
	Unit         string            `json:"unit,omitempty"`
	CostPrice    float64           `json:"costPrice"`
	InboundPrice float64           `json:"inboundPrice"`
	RetailPrice  float64           `json:"retailPrice"`
	SuggestPrice float64           `json:"suggestPrice"`

	InputText  *PriceTier `json:"inputText,omitempty"`
	InputImage *PriceTier `json:"inputImage,omitempty"`
	InputVideo *PriceTier `json:"inputVideo,omitempty"`
	InputAudio *PriceTier `json:"inputAudio,omitempty"`
}

// PriceMatchKey 把价目组合键转换为稳定字符串，作为租户零售价覆盖的匹配键。
// 与 billing 模块的 modelPriceVariant 保持一致。
func PriceMatchKey(match map[string]string) string {
	if len(match) == 0 {
		return ""
	}
	keys := make([]string, 0, len(match))
	for k := range match {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+match[k])
	}
	return strings.Join(parts, ";")
}

// MatchModelPrice 在模型价目中按参数组合匹配价格：
// 优先匹配键最多的组合，其次是没有组合条件的默认价目。
func MatchModelPrice(models []ModelSpec, capability, model string, params map[string]string) (ModelPrice, bool) {
	model = strings.TrimSpace(model)
	for _, spec := range models {
		if spec.Capability != capability || spec.Key != model || len(spec.Prices) == 0 {
			continue
		}
		bestScore := -1
		var best *ModelPrice
		var fallback *ModelPrice
		for i := range spec.Prices {
			price := &spec.Prices[i]
			if len(price.Match) == 0 {
				if fallback == nil {
					fallback = price
				}
				continue
			}
			matched := true
			for key, want := range price.Match {
				if strings.TrimSpace(want) == "" {
					continue
				}
				// 规格值在不同厂商/配置里大小写不一致（720p / 720P），忽略大小写匹配。
				if !strings.EqualFold(strings.TrimSpace(params[key]), strings.TrimSpace(want)) {
					matched = false
					break
				}
			}
			if matched && len(price.Match) > bestScore {
				bestScore = len(price.Match)
				best = price
			}
		}
		if best != nil {
			return *best, true
		}
		if fallback != nil {
			return *fallback, true
		}
	}
	return ModelPrice{}, false
}

// CatalogMeta specs_json 结构。
type CatalogMeta struct {
	Notes  string      `json:"notes,omitempty"`
	Models []ModelSpec `json:"models"`
}

// catalogSeed 内置厂商目录，见 docs/02-backend.md 5.6。
type catalogSeed struct {
	Key          string
	Name         string
	Adapter      string
	BaseURL      string
	Capabilities []string
	BYOK         bool
	Notes        string
	Models       []ModelSpec
}

const catalogVersion = "2027-01"

// builtinModelSpec 按厂商与模型标识查内置目录中的模型规格，用于补齐请求地址等默认配置。
func builtinModelSpec(providerKey, modelKey string) (ModelSpec, bool) {
	for _, seed := range builtinCatalog() {
		if seed.Key != providerKey {
			continue
		}
		for _, m := range seed.Models {
			if m.Key == modelKey {
				return m, true
			}
		}
	}
	return ModelSpec{}, false
}

// builtinCatalog 市面主流厂商目录。除可灵使用专有适配器外，其余均走 OpenAI 兼容适配器；
// 模型标识以厂商控制台为准，可在平台后台随时用「新增厂商」补充自定义端点。
func builtinCatalog() []catalogSeed {
	return []catalogSeed{
		{
			Key: "openai", Name: "OpenAI", Adapter: "openai", BaseURL: "https://api.openai.com/v1",
			Capabilities: []string{CapChat, CapImage, CapTTS, CapASR, CapAudio, CapEmbedding, CapModerate},
			BYOK:         true,
			Notes:        "官方 OpenAI 接口，覆盖对话、图像、语音、音频与向量。",
			Models: []ModelSpec{
				{
					Key: "gpt-4o-mini", Name: "GPT-4o mini", Capability: CapChat, Unit: "1K tokens", Spec: "128K 上下文", Default: true,
				},
				{
					Key: "gpt-4o", Name: "GPT-4o", Capability: CapChat, Unit: "1K tokens", Spec: "128K 上下文，多模态",
				},
				{
					Key: "gpt-image-1", Name: "GPT Image 1", Capability: CapImage, Unit: "张", Spec: "1024x1024", Default: true,
				},
				{
					Key: "tts-1", Name: "TTS 1", Capability: CapTTS, Unit: "千字符", Spec: "多音色语音合成", Default: true,
				},
				{
					Key: "whisper-1", Name: "Whisper 1", Capability: CapASR, Unit: "分钟", Spec: "多语言语音转写", Default: true,
				},
				{
					Key: "gpt-4o-audio-preview", Name: "GPT-4o Audio", Capability: CapAudio, Unit: "千字符", Spec: "语音问答与音频输出", Default: true,
				},
				{
					Key: "text-embedding-3-small", Name: "Embedding 3 Small", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
				{
					Key: "omni-moderation-latest", Name: "Omni Moderation", Capability: CapModerate, Unit: "次", Default: true,
				},
			},
		},
		{
			Key: "dashscope", Name: "阿里通义（百炼）", Adapter: "openai-compat", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
			Capabilities: []string{CapChat, CapImage, CapVideo, CapTTS, CapASR, CapAudio, CapEmbedding, CapRerank, CapVoiceClone, CapDigitalHuman, CapRealtimeDigitalHuman, CapMusic},
			BYOK:         true,
			Notes:        "百炼 OpenAI 兼容端点，Qwen / 万相 / CosyVoice / Qwen-Audio / HappyShrimp 音乐生成。",
			Models: []ModelSpec{
				{
					Key: "qwen3.8-flash", Name: "Qwen 3.8 Flash", Capability: CapChat, Unit: "1K tokens", Default: true, Badge: "超值", Weight: 100, InputTypes: []string{"text", "image", "video"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", CostPrice: 0.0027, InboundPrice: 0.0037, SuggestPrice: 0.005, InputText: &PriceTier{CostPrice: 0.0008, InboundPrice: 0.0009, SuggestPrice: 0.001}},
					},
				},
				{
					Key: "qwen4-max", Name: "Qwen4 Max", Capability: CapChat, Unit: "1K tokens", Badge: "New", Weight: 100, InputTypes: []string{"text", "image", "video"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", CostPrice: 0.03, InboundPrice: 0.035, SuggestPrice: 0.045, InputText: &PriceTier{CostPrice: 0.01, InboundPrice: 0.015, SuggestPrice: 0.02}},
					},
				},
				{
					Key: "qwen3.8-omni-flash", Name: "Qwen Omni Flash", Capability: CapChat, Unit: "1K tokens", Weight: 100, InputTypes: []string{"text", "image", "video", "audio"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", CostPrice: 0.0027, InboundPrice: 0.0037, SuggestPrice: 0.005, InputText: &PriceTier{CostPrice: 0.0008, InboundPrice: 0.0009, SuggestPrice: 0.001}},
					},
				},
				{
					Key: "qwen3.7-plus", Name: "Qwen 3.7 Plus", Capability: CapChat, Unit: "1K tokens", Badge: "New", Weight: 100, InputTypes: []string{"text", "image", "video"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", CostPrice: 0.008, InboundPrice: 0.01, SuggestPrice: 0.014, InputText: &PriceTier{CostPrice: 0.002, InboundPrice: 0.0025, SuggestPrice: 0.003}},
					},
				},
				{
					Key: "qwen3.8-max", Name: "Qwen 3.8 Max", Capability: CapChat, Unit: "1K tokens", Weight: 100, InputTypes: []string{"text", "image", "video"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", CostPrice: 0.036, InboundPrice: 0.042, SuggestPrice: 0.055, InputText: &PriceTier{CostPrice: 0.012, InboundPrice: 0.015, SuggestPrice: 0.02}},
					},
				},
				{
					Key: "qwen4-35b-a3b", Name: "Qwen4 35B-A3B", Capability: CapChat, Unit: "1K tokens", Badge: "新开源", Weight: 100, InputTypes: []string{"text", "image"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", CostPrice: 0.0024, InboundPrice: 0.003, SuggestPrice: 0.004, InputText: &PriceTier{CostPrice: 0.0004, InboundPrice: 0.0006, SuggestPrice: 0.001}},
					},
				},
				{
					Key: "qwen-image-3.5", Name: "千问图像 3.5", Capability: CapImage, Unit: "张", Default: false, Badge: "New", Spec: "文生图、图生图与图像编辑，最多 10 张参考图", Endpoint: "/api/v1/services/aigc/multimodal-generation/generation", Weight: 100, InputTypes: []string{"text", "image"}, OutputTypes: []string{"image"},
					ParamDefs: []ModelParam{
						{Key: "size", Name: "清晰度", Type: "select", Options: []string{"1K", "2K"}, AutoSupported: true},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"1:1", "3:4", "4:3", "16:9", "9:16"}, AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "张", CostPrice: 0.08, InboundPrice: 0.1, SuggestPrice: 0.15, InputImage: &PriceTier{CostPrice: 0.05, InboundPrice: 0.06, SuggestPrice: 0.08}},
						ModelPrice{Match: map[string]string{"size": "2K"}, Unit: "张", CostPrice: 0.16, InboundPrice: 0.2, SuggestPrice: 0.28, InputImage: &PriceTier{CostPrice: 0.05, InboundPrice: 0.06, SuggestPrice: 0.08}},
					},
				},
				{
					Key: "qwen-image-2.1-turbo", Name: "千问图像 2.1 Turbo", Capability: CapImage, Unit: "张", Endpoint: "/api/v1/services/aigc/text2image/image-synthesis", Weight: 100, InputTypes: []string{"text", "image"}, OutputTypes: []string{"image"},
					ParamDefs: []ModelParam{
						{Key: "size", Name: "清晰度", Type: "select", Options: []string{"1K", "2K"}, AutoSupported: true},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"1:1", "3:4", "4:3", "16:9", "9:16"}, AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "张", CostPrice: 0.1, InboundPrice: 0.12, SuggestPrice: 0.2, InputImage: &PriceTier{CostPrice: 0.02, InboundPrice: 0.03, SuggestPrice: 0.05}},
					},
				},
				{
					Key: "qwen-image-3.0", Name: "千问 3.0", Capability: CapImage, Unit: "张", Default: true, Endpoint: "/api/v1/services/aigc/text2image/image-synthesis", Weight: 100, InputTypes: []string{"text", "image"}, OutputTypes: []string{"image"},
					ParamDefs: []ModelParam{
						{Key: "size", Name: "清晰度", Type: "select", Options: []string{"1K", "2K"}, AutoSupported: true},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"1:1", "3:4", "4:3", "16:9", "9:16"}, AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "张", CostPrice: 0.18, InboundPrice: 0.25, SuggestPrice: 0.4, InputImage: &PriceTier{CostPrice: 0.02, InboundPrice: 0.025, SuggestPrice: 0.03}},
					},
				},
				{
					Key: "qwen-image-2.1-pro", Name: "千问 2.1 Pro", Capability: CapImage, Unit: "张", Endpoint: "/api/v1/services/aigc/text2image/image-synthesis", Weight: 100, InputTypes: []string{"text", "image"}, OutputTypes: []string{"image"},
					ParamDefs: []ModelParam{
						{Key: "size", Name: "清晰度", Type: "select", Options: []string{"1K", "2K"}, AutoSupported: true},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"1:1", "3:4", "4:3"}, AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "张", CostPrice: 0.25, InboundPrice: 0.3, SuggestPrice: 0.4},
					},
				},
				{
					Key: "wan2.7-image", Name: "万相 2.7", Capability: CapImage, Unit: "张", Spec: "支持参考图编辑", Badge: "热门", Endpoint: "/api/v1/services/aigc/multimodal-generation/generation", Weight: 100, InputTypes: []string{"text", "image"}, OutputTypes: []string{"image"},
					ParamDefs: []ModelParam{
						{Key: "size", Name: "清晰度", Type: "select", Options: []string{"1K", "2K"}, AutoSupported: false},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"1:1", "3:4", "4:3", "16:9", "9:16"}, AutoSupported: false},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "张", CostPrice: 0.2, InboundPrice: 0.25, SuggestPrice: 0.5},
					},
				},
				{
					Key: "wan2.6-i2v-flash", Name: "万相 2.6 视频 Flash", Capability: CapVideo, Unit: "秒", Endpoint: "/api/v1/services/aigc/video-generation/video-synthesis", Weight: 100, InputTypes: []string{"text", "image", "audio"}, OutputTypes: []string{"video"},
					ParamDefs: []ModelParam{
						{Key: "resolution", Name: "清晰度", Type: "select", Options: []string{"720p", "1080p"}, AutoSupported: false},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"16:9", "9:16", "1:1"}, AutoSupported: false},
						{Key: "duration", Name: "时长", Type: "select", Options: []string{"5", "10", "15"}, Unit: "秒", AutoSupported: false},
						{Key: "audio", Name: "有声", Type: "select", Options: []string{"有", "无"}, AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.15, InboundPrice: 0.2, SuggestPrice: 0.3},
						ModelPrice{Match: map[string]string{"audio": "有"}, Unit: "秒", CostPrice: 0.3, InboundPrice: 0.35, SuggestPrice: 0.5},
					},
				},
				{
					Key: "wan3.0-video", Name: "万相 3.0 全能视频", Capability: CapVideo, Unit: "秒", Spec: "支持图片/视频/音频参考生视频", Default: true, Badge: "Hot", Endpoint: "/api/v1/services/aigc/video-generation/video-synthesis", Weight: 100, InputTypes: []string{"text", "image", "video", "audio"}, OutputTypes: []string{"video"},
					ParamDefs: []ModelParam{
						{Key: "resolution", Name: "清晰度", Type: "select", Options: []string{"480P", "720P", "1080P"}, AutoSupported: false},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"16:9", "9:16", "1:1"}, AutoSupported: false},
						{Key: "duration", Name: "时长", Type: "select", Options: []string{"5", "10", "15", "20", "25", "30"}, Unit: "秒", AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.21, InboundPrice: 0.3, SuggestPrice: 0.5},
						ModelPrice{Match: map[string]string{"resolution": "720P"}, Unit: "秒", CostPrice: 0.42, InboundPrice: 0.5, SuggestPrice: 0.7},
						ModelPrice{Match: map[string]string{"resolution": "1080P"}, Unit: "秒", CostPrice: 0.84, InboundPrice: 0.9, SuggestPrice: 1.1},
					},
				},
				{
					Key: "happywan", Name: "HappyWan 全能视频", Capability: CapVideo, Unit: "秒", Spec: "最长 45 秒，支持有声对白/配乐，480P~1080P", Default: false, Badge: "New", Endpoint: "/api/v1/services/aigc/video-generation/video-synthesis", Weight: 100, InputTypes: []string{"text", "image", "video", "audio"}, OutputTypes: []string{"video"},
					ParamDefs: []ModelParam{
						{Key: "resolution", Name: "清晰度", Type: "select", Options: []string{"480P", "720P", "1080P"}, AutoSupported: false},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"16:9", "9:16", "1:1"}, AutoSupported: false},
						{Key: "duration", Name: "时长", Type: "select", Options: []string{"5", "10", "15", "30", "45"}, Unit: "秒", AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.3, InboundPrice: 0.36, SuggestPrice: 0.5},
						ModelPrice{Match: map[string]string{"resolution": "720P"}, Unit: "秒", CostPrice: 0.6, InboundPrice: 0.7, SuggestPrice: 0.9},
						ModelPrice{Match: map[string]string{"resolution": "1080P"}, Unit: "秒", CostPrice: 1.2, InboundPrice: 1.4, SuggestPrice: 1.8},
					},
				},
				{
					Key: "happywan-prime", Name: "HappyWan Prime 优速版", Capability: CapVideo, Unit: "秒", Spec: "最快生成，支持 4K 与 HDR，最长 45 秒", Default: false, Badge: "New", Endpoint: "/api/v1/services/aigc/video-generation/video-synthesis", Weight: 100, InputTypes: []string{"text", "image", "video", "audio"}, OutputTypes: []string{"video"},
					ParamDefs: []ModelParam{
						{Key: "resolution", Name: "清晰度", Type: "select", Options: []string{"480P", "720P", "1080P", "4K"}, AutoSupported: false},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"16:9", "9:16", "1:1"}, AutoSupported: false},
						{Key: "duration", Name: "时长", Type: "select", Options: []string{"5", "10", "15", "30", "45"}, Unit: "秒", AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.45, InboundPrice: 0.55, SuggestPrice: 0.75},
						ModelPrice{Match: map[string]string{"resolution": "720P"}, Unit: "秒", CostPrice: 0.9, InboundPrice: 1.05, SuggestPrice: 1.35},
						ModelPrice{Match: map[string]string{"resolution": "1080P"}, Unit: "秒", CostPrice: 1.8, InboundPrice: 2.1, SuggestPrice: 2.7},
						ModelPrice{Match: map[string]string{"resolution": "4K"}, Unit: "秒", CostPrice: 3.3, InboundPrice: 3.8, SuggestPrice: 4.8},
					},
				},
				{
					Key: "wan3.0-video-prime", Name: "万相 3.0 优速版", Capability: CapVideo, Unit: "秒", Spec: "全能参考视频优速版，支持多模态参考输入", Default: false, Badge: "New", Endpoint: "/api/v1/services/aigc/video-generation/video-synthesis", Weight: 100, InputTypes: []string{"text", "image", "video", "audio"}, OutputTypes: []string{"video"},
					ParamDefs: []ModelParam{
						{Key: "resolution", Name: "清晰度", Type: "select", Options: []string{"480P", "720P", "1080P"}, AutoSupported: false},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"16:9", "9:16", "1:1"}, AutoSupported: false},
						{Key: "duration", Name: "时长", Type: "select", Options: []string{"5", "10", "15", "20", "25", "30"}, Unit: "秒", AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.3, InboundPrice: 0.36, SuggestPrice: 0.5},
						ModelPrice{Match: map[string]string{"resolution": "720P"}, Unit: "秒", CostPrice: 0.6, InboundPrice: 0.7, SuggestPrice: 0.9},
						ModelPrice{Match: map[string]string{"resolution": "1080P"}, Unit: "秒", CostPrice: 1.2, InboundPrice: 1.4, SuggestPrice: 1.8},
					},
				},
				{
					Key: "cosyvoice-v3-flash", Name: "CosyVoice V3 Flash", Capability: CapTTS, Unit: "千字符", Default: true, Badge: "热门", Endpoint: "/api/v1/services/audio/tts/SpeechSynthesizer", Weight: 100, InputTypes: []string{"text"}, OutputTypes: []string{"audio"},
					ParamDefs: []ModelParam{
						{
							Key: "voice", Name: "音色", Type: "select", Options: []string{"longanyang", "longanhuan_v3", "longhuhu_v3", "longjielidou_v3", "longsanshu_v3", "longyuan_v3", "longlaobo_v3", "longlaoyi_v3"}, AutoSupported: true,
							Items: []ParamOption{
								ParamOption{Value: "longanyang", Label: "安洋", Description: "阳光大男孩", Age: "青年", Gender: "中性", Language: "中英", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "longanhuan_v3", Label: "安欢", Description: "欢脱元气女", Age: "青年", Gender: "女", Language: "中英、广东话、东北话、河南话、湖南话、陕西话、山东话、四川话、安徽话", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "longhuhu_v3", Label: "呼呼", Description: "天真烂漫女童", Age: "儿童", Gender: "女", Language: "中英", Tags: []string{"故事"}},
								ParamOption{Value: "longjielidou_v3", Label: "杰力豆", Description: "阳光顽皮男", Age: "儿童", Gender: "男", Language: "中英", Tags: []string{"智能玩具", "儿童故事机"}},
								ParamOption{Value: "longsanshu_v3", Label: "三叔", Description: "沉稳质感男", Age: "中年", Gender: "男", Language: "中英", Tags: []string{"有声书"}},
								ParamOption{Value: "longyuan_v3", Label: "媛媛", Description: "温暖治愈女", Age: "中年", Gender: "女", Language: "中英", Tags: []string{"有声书"}},
								ParamOption{Value: "longlaobo_v3", Label: "老伯", Description: "沧桑岁月爷", Age: "老年", Gender: "男", Language: "中英", Tags: []string{"有声书"}},
								ParamOption{Value: "longlaoyi_v3", Label: "老姨", Description: "烟火从容阿姨", Age: "老年", Gender: "女", Language: "中英", Tags: []string{"有声书"}},
							},
						},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "千字符", CostPrice: 0.08, InboundPrice: 0.09, SuggestPrice: 0.2},
					},
				},
				{
					Key: "qwen-audio-4-tts", Name: "Qwen Audio 4 TTS 实时语音", Capability: CapTTS, Unit: "千字符", Spec: "WebSocket 双向流式，支持方言、情感、角色与语气控制", Badge: "New", Endpoint: "/api-ws/v1/inference", Weight: 95, InputTypes: []string{"text"}, OutputTypes: []string{"audio"},
					ParamDefs: []ModelParam{
						{
							Key: "voice", Name: "音色", Type: "select", Default: "longanhuan_v4", AutoSupported: true,
							Options: []string{"longanlingxin_v4", "longanlingxi_v4", "longanfengyue_v4", "tangxiaoning_v4", "longanhuan_v4", "xunanchuan_v4", "fangqingyue_v4", "hanjinzhou_v4", "heyaochen_v4", "zhouzhiheng_v4", "chenganhe_v4", "linyujia_v4", "qiaoqingyou_v4", "suyuan_v4", "fangtinglan_v4", "chenzhaoyang_v4", "liangmoheng_v4", "suhuaining_v4", "chengshuyan_v4", "Ethan_v4", "Claire_v4", "Beth_v4", "Cally_v4", "Abby_v4", "xuyanchu_v4", "wenhuaizhi_v4", "huozhuoshi_v4", "longxiaoxia_v4", "yuxiaoyun_v4", "anmingyuan_v4", "longling_v4", "longniuniu_v4", "longxiu_v4"},
							Items: []ParamOption{
								ParamOption{Value: "longanlingxin_v4", Label: "龙安灵心", Description: "社交陪伴（旗舰音色）", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "longanlingxi_v4", Label: "龙安灵犀", Description: "社交陪伴（精品中文）", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "longanfengyue_v4", Label: "龙安风月", Description: "社交陪伴（精品中文）", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "tangxiaoning_v4", Label: "糖小宁", Description: "小女孩", Age: "儿童", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"故事", "童声"}},
								ParamOption{Value: "longanhuan_v4", Label: "龙安欢", Description: "社交陪伴", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "xunanchuan_v4", Label: "徐安川", Description: "社交陪伴", Age: "青年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "fangqingyue_v4", Label: "方清悦", Description: "体育解说", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"体育解说"}},
								ParamOption{Value: "hanjinzhou_v4", Label: "韩锦州", Description: "体育解说", Age: "青年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"体育解说"}},
								ParamOption{Value: "heyaochen_v4", Label: "何耀辰", Description: "体育解说", Age: "青年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"体育解说"}},
								ParamOption{Value: "zhouzhiheng_v4", Label: "周志恒", Description: "体育解说", Age: "青年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"体育解说"}},
								ParamOption{Value: "chenganhe_v4", Label: "陈安禾", Description: "客服", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"客服"}},
								ParamOption{Value: "linyujia_v4", Label: "林语佳", Description: "客服", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"客服"}},
								ParamOption{Value: "qiaoqingyou_v4", Label: "乔清优", Description: "客服", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"客服"}},
								ParamOption{Value: "suyuan_v4", Label: "苏媛", Description: "客服", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"客服"}},
								ParamOption{Value: "fangtinglan_v4", Label: "方听澜", Description: "客服", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"客服"}},
								ParamOption{Value: "chenzhaoyang_v4", Label: "陈朝阳", Description: "客服", Age: "青年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"客服"}},
								ParamOption{Value: "liangmoheng_v4", Label: "梁墨衡", Description: "说书人", Age: "中年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"说书人"}},
								ParamOption{Value: "suhuaining_v4", Label: "苏怀宁", Description: "有声书", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"有声书"}},
								ParamOption{Value: "chengshuyan_v4", Label: "程书言", Description: "有声书", Age: "青年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"有声书"}},
								ParamOption{Value: "Ethan_v4", Label: "Ethan", Description: "英文男声", Age: "青年", Gender: "男", Language: "英语", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "Claire_v4", Label: "Claire", Description: "英文女声", Age: "青年", Gender: "女", Language: "英语", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "Beth_v4", Label: "Beth", Description: "美式女声", Age: "青年", Gender: "女", Language: "英语（美式）", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "Cally_v4", Label: "Cally", Description: "美式女声", Age: "青年", Gender: "女", Language: "英语（美式）", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "Abby_v4", Label: "Abby", Description: "美式女声", Age: "青年", Gender: "女", Language: "英语（美式）", Tags: []string{"社交陪伴"}},
								ParamOption{Value: "xuyanchu_v4", Label: "许言初", Description: "新闻播报、有声书", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"新闻播报", "有声书"}},
								ParamOption{Value: "wenhuaizhi_v4", Label: "温怀知", Description: "新闻播报、有声书、广告营销、客服助手、旁白", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"新闻播报", "有声书", "广告营销", "客服助手", "旁白"}},
								ParamOption{Value: "huozhuoshi_v4", Label: "霍灼石", Description: "有声书、广告营销、旁白", Age: "青年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"有声书", "广告营销", "旁白"}},
								ParamOption{Value: "longxiaoxia_v4", Label: "龙小夏", Description: "语音助手", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"语音助手"}},
								ParamOption{Value: "yuxiaoyun_v4", Label: "余晓云", Description: "广告营销、广播、客服助手、旁白", Age: "青年", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"广告营销", "广播", "客服助手", "旁白"}},
								ParamOption{Value: "anmingyuan_v4", Label: "安明远", Description: "广告营销、有声书、旁白", Age: "青年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"广告营销", "有声书", "旁白"}},
								ParamOption{Value: "longling_v4", Label: "龙灵", Description: "童声", Age: "儿童", Gender: "女", Language: "多语言、方言与口音", Tags: []string{"童声"}},
								ParamOption{Value: "longniuniu_v4", Label: "龙牛牛", Description: "消费电子-儿童有声书", Age: "儿童", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"儿童有声书"}},
								ParamOption{Value: "longxiu_v4", Label: "龙秀", Description: "有声书", Age: "青年", Gender: "男", Language: "多语言、方言与口音", Tags: []string{"有声书"}},
							},
						},
						{
							Key: "dialect", Name: "方言/口音", Type: "select", AutoSupported: true,
							Options: []string{"zh", "zh-sh", "zh-yue", "zh-yue-hk", "zh-sc", "zh-cq", "zh-ha", "zh-ne", "zh-nj", "zh-nan", "zh-wz", "zh-jn", "zh-ah", "zh-hz", "zh-hb", "zh-sx", "zh-gs", "zh-qd", "zh-tj", "zh-hn", "zh-sz", "zh-shan", "zh-yn", "zh-jx", "zh-he", "zh-nx", "zh-cmn-tw", "zh-cmn-hk", "zh-cmn-abc", "zh-cmn-gx", "en", "en-us", "en-gb"},
							Items: []ParamOption{
								ParamOption{Value: "zh", Label: "普通话"},
								ParamOption{Value: "zh-sh", Label: "上海话"},
								ParamOption{Value: "zh-yue", Label: "广东话（粤语）"},
								ParamOption{Value: "zh-yue-hk", Label: "香港粤语"},
								ParamOption{Value: "zh-sc", Label: "四川话"},
								ParamOption{Value: "zh-cq", Label: "重庆话"},
								ParamOption{Value: "zh-ha", Label: "河南话"},
								ParamOption{Value: "zh-ne", Label: "东北话"},
								ParamOption{Value: "zh-nj", Label: "南京话"},
								ParamOption{Value: "zh-nan", Label: "闽南语"},
								ParamOption{Value: "zh-wz", Label: "温州话"},
								ParamOption{Value: "zh-jn", Label: "济南话"},
								ParamOption{Value: "zh-ah", Label: "安徽话"},
								ParamOption{Value: "zh-hz", Label: "杭州话"},
								ParamOption{Value: "zh-hb", Label: "湖北话"},
								ParamOption{Value: "zh-sx", Label: "陕西话"},
								ParamOption{Value: "zh-gs", Label: "甘肃话"},
								ParamOption{Value: "zh-qd", Label: "青岛话"},
								ParamOption{Value: "zh-tj", Label: "天津话"},
								ParamOption{Value: "zh-hn", Label: "湖南话"},
								ParamOption{Value: "zh-sz", Label: "苏州话"},
								ParamOption{Value: "zh-shan", Label: "山西话"},
								ParamOption{Value: "zh-yn", Label: "云南话"},
								ParamOption{Value: "zh-jx", Label: "江西话"},
								ParamOption{Value: "zh-he", Label: "河北话"},
								ParamOption{Value: "zh-nx", Label: "宁夏话"},
								ParamOption{Value: "zh-cmn-tw", Label: "台湾口音"},
								ParamOption{Value: "zh-cmn-hk", Label: "香港普通话"},
								ParamOption{Value: "zh-cmn-abc", Label: "中英双语"},
								ParamOption{Value: "zh-cmn-gx", Label: "广西普通话"},
								ParamOption{Value: "en", Label: "英语"},
								ParamOption{Value: "en-us", Label: "美式英语"},
								ParamOption{Value: "en-gb", Label: "英式英语"},
							},
						},
						{
							Key: "emotion", Name: "情感", Type: "select", AutoSupported: true,
							Options: []string{"excited", "sad", "angry", "amazed", "curious", "bored", "tired", "scornful", "shouting", "asmr", "panicked", "mischievously", "empathetic", "whispers", "reluctantly", "crying", "serious", "sarcastic", "very slowly", "very fast"},
							Items: []ParamOption{
								ParamOption{Value: "excited", Label: "兴奋"},
								ParamOption{Value: "sad", Label: "悲伤"},
								ParamOption{Value: "angry", Label: "愤怒"},
								ParamOption{Value: "amazed", Label: "惊叹"},
								ParamOption{Value: "curious", Label: "好奇"},
								ParamOption{Value: "bored", Label: "无聊"},
								ParamOption{Value: "tired", Label: "疲倦"},
								ParamOption{Value: "scornful", Label: "轻蔑"},
								ParamOption{Value: "shouting", Label: "大喊"},
								ParamOption{Value: "asmr", Label: "轻声/ASMR"},
								ParamOption{Value: "panicked", Label: "惊慌"},
								ParamOption{Value: "mischievously", Label: "调皮"},
								ParamOption{Value: "empathetic", Label: "共情"},
								ParamOption{Value: "whispers", Label: "耳语"},
								ParamOption{Value: "reluctantly", Label: "不情愿"},
								ParamOption{Value: "crying", Label: "哭泣"},
								ParamOption{Value: "serious", Label: "严肃"},
								ParamOption{Value: "sarcastic", Label: "讽刺"},
								ParamOption{Value: "very slowly", Label: "非常缓慢"},
								ParamOption{Value: "very fast", Label: "非常快速"},
							},
						},
						{
							Key: "role", Name: "角色", Type: "select", AutoSupported: true,
							Options: []string{"社交陪伴助手", "新闻主播", "体育解说员", "说书人", "有声书旁白", "客服助手", "广告营销主播", "带货主播", "专业主持人", "故事姐姐", "知心朋友", "温柔老师"},
							Items: []ParamOption{
								ParamOption{Value: "社交陪伴助手", Label: "社交陪伴助手"},
								ParamOption{Value: "新闻主播", Label: "新闻主播"},
								ParamOption{Value: "体育解说员", Label: "体育解说员"},
								ParamOption{Value: "说书人", Label: "说书人"},
								ParamOption{Value: "有声书旁白", Label: "有声书旁白"},
								ParamOption{Value: "客服助手", Label: "客服助手"},
								ParamOption{Value: "广告营销主播", Label: "广告营销主播"},
								ParamOption{Value: "带货主播", Label: "带货主播"},
								ParamOption{Value: "专业主持人", Label: "专业主持人"},
								ParamOption{Value: "故事姐姐", Label: "故事姐姐"},
								ParamOption{Value: "知心朋友", Label: "知心朋友"},
								ParamOption{Value: "温柔老师", Label: "温柔老师"},
							},
						},
						{
							Key: "tone", Name: "语气", Type: "select", AutoSupported: true,
							Options: []string{"自然亲切", "温柔治愈", "热情活力", "沉稳专业", "严肃正式", "轻松幽默", "兴奋激动", "低声细语", "慵懒松弛", "真诚共情"},
							Items: []ParamOption{
								ParamOption{Value: "自然亲切", Label: "自然亲切"},
								ParamOption{Value: "温柔治愈", Label: "温柔治愈"},
								ParamOption{Value: "热情活力", Label: "热情活力"},
								ParamOption{Value: "沉稳专业", Label: "沉稳专业"},
								ParamOption{Value: "严肃正式", Label: "严肃正式"},
								ParamOption{Value: "轻松幽默", Label: "轻松幽默"},
								ParamOption{Value: "兴奋激动", Label: "兴奋激动"},
								ParamOption{Value: "低声细语", Label: "低声细语"},
								ParamOption{Value: "慵懒松弛", Label: "慵懒松弛"},
								ParamOption{Value: "真诚共情", Label: "真诚共情"},
							},
						},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "千字符", CostPrice: 0.14, InboundPrice: 0.18, SuggestPrice: 0.3},
					},
				},
				{
					Key: "qwen-audio-3.1-tts-next", Name: "Qwen Audio 3.1 TTS Next", Capability: CapAudio, Unit: "秒", Spec: "音频生成", Default: true, Badge: "New", Weight: 100, InputTypes: []string{"text", "audio"}, OutputTypes: []string{"audio"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.0004, InboundPrice: 0.0005, SuggestPrice: 0.0008},
					},
				},
				{
					Key: "qwen-audio-3.1-asr-flash-filetrans", Name: "Qwen Audio ASR Filetrans", Capability: CapASR, Unit: "分钟", Spec: "中文语音转写（含分句时间戳）", Default: true, Weight: 100, InputTypes: []string{"audio"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "分钟", CostPrice: 0.0003, InboundPrice: 0.0004, SuggestPrice: 0.0006},
					},
				},
				{
					Key: "qwen-audio-4-asr", Name: "Qwen Audio 4 ASR", Capability: CapASR, Unit: "秒", Spec: "同步语音识别，5 分钟内音频，支持句级/词级时间戳", Default: false, Badge: "New", Weight: 100, InputTypes: []string{"audio"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.0002, InboundPrice: 0.0003, SuggestPrice: 0.0005},
					},
				},
				{
					Key: "qwen-audio-3.1-asr-flash", Name: "Qwen Audio 3.1 ASR Flash", Capability: CapASR, Unit: "1K tokens", Spec: "同步语音识别，支持上下文与热词", Default: false, Weight: 100, InputTypes: []string{"audio"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", CostPrice: 0.0027, InboundPrice: 0.0037, SuggestPrice: 0.005, InputText: &PriceTier{CostPrice: 0.0008, InboundPrice: 0.0009, SuggestPrice: 0.001}},
					},
				},
				{
					Key: "tongyi-embedding-vision-flash", Name: "Embedding Flash", Capability: CapEmbedding, Unit: "1K tokens", Default: true, Weight: 100, InputTypes: []string{"text", "image", "video"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", InputText: &PriceTier{CostPrice: 0.0002, InboundPrice: 0.0003, SuggestPrice: 0.0005}},
					},
				},
				{
					Key: "qwen3.7-text-embedding-flash", Name: "Qwen 3.7 Embedding Flash", Capability: CapEmbedding, Unit: "1K tokens", Badge: "New", Weight: 100, InputTypes: []string{"text"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", InputText: &PriceTier{CostPrice: 0.000125, InboundPrice: 0.00016, SuggestPrice: 0.00025}},
					},
				},
				{
					Key: "qwen3.7-text-embedding", Name: "Qwen 3.7 Embedding", Capability: CapEmbedding, Unit: "1K tokens", Weight: 100, InputTypes: []string{"text"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "1K tokens", InputText: &PriceTier{CostPrice: 0.0005, InboundPrice: 0.0006, SuggestPrice: 0.0008}},
					},
				},
				{
					Key: "qwen3.7-text-rerank", Name: "千问3.7 Rerank", Capability: CapRerank, Unit: "次", Default: true, Weight: 100, InputTypes: []string{"text"}, OutputTypes: []string{"text"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "次", InputText: &PriceTier{CostPrice: 0.0005, InboundPrice: 0.0006, SuggestPrice: 0.0008}},
					},
				},
				{
					Key: "wan2.7-image-pro", Name: "万相2.7 Pro", Capability: CapImage, Unit: "张", Weight: 100, InputTypes: []string{"text", "image"}, OutputTypes: []string{"image"},
					ParamDefs: []ModelParam{
						{Key: "size", Name: "清晰度", Type: "select", Options: []string{"1K", "2K", "4K"}, AutoSupported: true},
						{Key: "ratio", Name: "比例", Type: "select", Options: []string{"1:1", "3:4", "4:3", "16:9", "9:16"}, AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "张", CostPrice: 0.5, InboundPrice: 0.6, SuggestPrice: 0.8},
					},
				},
				{
					Key: "qwen-voice-enrollment", Name: "千问 Enrollment", Capability: CapVoiceClone, Unit: "次", Default: true, Weight: 100, InputTypes: []string{"audio"}, OutputTypes: []string{"audio"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "次", CostPrice: 0.01, InboundPrice: 0.02, SuggestPrice: 0.05},
					},
				},
				{
					Key: "liveportrait", Name: "灵动人像 LivePortrait", Capability: CapDigitalHuman, Unit: "秒", Spec: "单图 + 音频驱动口播视频，单次 1~180 秒", Default: false, Badge: "阿里",
					Endpoint: "/api/v1/services/aigc/image2video/video-synthesis", Weight: 100, InputTypes: []string{"image", "audio", "text"}, OutputTypes: []string{"video"},
					Params: map[string]any{"model": "liveportrait", "template_id": "normal"},
					ParamDefs: []ModelParam{
						{Key: "template_id", Name: "动作模板", Type: "select", Options: []string{"normal", "calm", "active"}, Default: "normal", AutoSupported: false},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.02, InboundPrice: 0.03, SuggestPrice: 0.06},
					},
				},
				{
					Key: "liveportrait-realtime", Name: "LivePortrait 实时", Capability: CapRealtimeDigitalHuman, Unit: "秒", Spec: "实时数字人分段口播，复用灵动人像 LivePortrait，单图 + 音频驱动，单次 1~180 秒", Default: false, Badge: "实时",
					Endpoint: "/api/v1/services/aigc/image2video/video-synthesis", Weight: 100, InputTypes: []string{"image", "audio", "text"}, OutputTypes: []string{"video"},
					Params: map[string]any{"model": "liveportrait", "template_id": "calm"},
					ParamDefs: []ModelParam{
						{Key: "template_id", Name: "动作模板", Type: "select", Options: []string{"normal", "calm", "active"}, Default: "calm", AutoSupported: false},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.02, InboundPrice: 0.03, SuggestPrice: 0.06},
					},
				},
				{
					Key: "happyshrimp-2.0", Name: "快乐虾米 2.0 (HappyShrimp)", Capability: CapMusic, Unit: "首", Spec: "文生音乐，支持自定义歌词与纯音乐，10 秒~10 分钟，输出 MP3", Default: false, Badge: "阿里",
					Endpoint: "/api/v1/services/aigc/music-generation/music-synthesis", Weight: 100, InputTypes: []string{"text"}, OutputTypes: []string{"audio"},
					ParamDefs: []ModelParam{
						{Key: "style", Name: "风格", Type: "select", Options: []string{"流行", "轻音乐", "摇滚", "电子", "民谣", "古风", "说唱", "爵士"}, AutoSupported: true},
						{Key: "duration", Name: "时长", Type: "select", Options: []string{"10", "30", "60", "120", "180", "300", "600"}, Unit: "秒", AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "首", CostPrice: 0.2, InboundPrice: 0.3, SuggestPrice: 0.6},
					},
				},
			},
		},
		{
			Key: "volcengine", Name: "字节火山方舟", Adapter: "openai-compat", BaseURL: "https://ark.cn-beijing.volces.com/api/v3",
			Capabilities: []string{CapChat, CapImage, CapVideo, CapTTS, CapASR, CapAudio, CapEmbedding},
			BYOK:         true,
			Notes:        "豆包、Seedream、Seedance 与 Seed-Audio 统一经方舟接入；音频生成可输出歌曲与 BGM。",
			Models: []ModelSpec{
				{
					Key: "doubao-seed-2-1-pro-260915", Name: "豆包 2.1 Pro", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "doubao-seedream-5-5-261028", Name: "Seedream 5.5", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "doubao-seedance-2-5-flash-261115", Name: "Seedance 2.5 Flash", Capability: CapVideo, Unit: "秒", Default: true,
				},
				{
					Key: "doubao-embedding-vision-251215", Name: "豆包向量", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
				{
					Key: "doubao-seed-tts", Name: "豆包语音合成", Capability: CapTTS, Unit: "千字符", Default: true,
				},
				{
					Key: "doubao-seed-asr", Name: "豆包语音识别", Capability: CapASR, Unit: "分钟", Default: true,
				},
				{
					Key: "doubao-seed-audio-1-5-261128", Name: "豆包音频生成", Capability: CapAudio, Unit: "秒", Default: true,
					Spec: "提示词生成歌曲 / BGM / 配音",
				},
			},
		},
		{
			Key: "jimeng", Name: "字节火山即梦", Adapter: "volc-visual", BaseURL: volcVisualHost,
			Capabilities: []string{CapDigitalHuman, CapRealtimeDigitalHuman, CapVideo},
			BYOK:         true,
			Notes:        "即梦视觉：OmniHuman 2.0 数字人与动作模仿 2.0，使用即梦 API 访问密钥（Authorization: Bearer），与方舟密钥相互独立。",
			Models: []ModelSpec{
				{
					Key: volcOmniHumanReqKey, Name: "OmniHuman 2.0", Capability: CapDigitalHuman, Unit: "秒", Spec: "音频驱动数字人，720P，单次最长 300 秒", Default: true, Badge: "即梦",
					Endpoint: volcVisualHost, Weight: 100, InputTypes: []string{"image", "audio", "text"}, OutputTypes: []string{"video"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.06, InboundPrice: 0.08, SuggestPrice: 0.15},
					},
				},
				{
					Key: "omnihuman-2.0-realtime", Name: "OmniHuman 2.0 实时", Capability: CapRealtimeDigitalHuman, Unit: "秒", Spec: "实时数字人分段口播，复用 OmniHuman 2.0，音频驱动，720P", Default: true, Badge: "实时",
					Endpoint: volcVisualHost, Weight: 100, InputTypes: []string{"image", "audio", "text"}, OutputTypes: []string{"video"},
					Params: map[string]any{"req_key": volcOmniHumanReqKey},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.06, InboundPrice: 0.08, SuggestPrice: 0.15},
					},
				},
				{
					Key: volcActionImitateReqKey, Name: "动作模仿 2.0", Capability: CapVideo, Unit: "秒", Spec: "图片 + 模版视频驱动，支持真人/动漫/宠物，720P", Default: false, Badge: "即梦",
					Endpoint: volcVisualHost, Weight: 90, InputTypes: []string{"image", "video"}, OutputTypes: []string{"video"},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.05, InboundPrice: 0.07, SuggestPrice: 0.12},
					},
				},
			},
		},
		{
			Key: "kling", Name: "可灵 Kling", Adapter: "kling", BaseURL: "https://api-beijing.klingai.com",
			Capabilities: []string{CapImage, CapVideo},
			BYOK:         true,
			Notes:        "AK/SK 鉴权，可图图像与可灵视频（首尾帧、运镜）。",
			Models: []ModelSpec{
				{
					Key: "kling-v2-1", Name: "可灵 V2.1", Capability: CapVideo, Unit: "秒", Default: true,
				},
				{
					Key: "kling-v2-master", Name: "可灵 V2 Master", Capability: CapVideo, Unit: "秒",
				},
				{
					Key: "kling-v3", Name: "可图 V3", Capability: CapImage, Unit: "张", Default: true,
				},
			},
		},
		{
			Key: "zhipu", Name: "智谱 GLM", Adapter: "openai-compat", BaseURL: "https://open.bigmodel.cn/api/paas/v4",
			Capabilities: []string{CapChat, CapImage, CapVideo, CapEmbedding, CapRerank, CapModerate},
			BYOK:         true,
			Models: []ModelSpec{
				{
					Key: "glm-4-plus", Name: "GLM-4 Plus", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "glm-4v-plus", Name: "GLM-4V Plus", Capability: CapChat, Unit: "1K tokens", Spec: "视觉理解",
				},
				{
					Key: "cogview-3-flash", Name: "CogView 3 Flash", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "cogvideox-2", Name: "CogVideoX 2", Capability: CapVideo, Unit: "秒", Default: true,
				},
				{
					Key: "embedding-3", Name: "Embedding 3", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
				{
					Key: "rerank", Name: "GLM Rerank", Capability: CapRerank, Unit: "次", Default: true,
				},
				{
					Key: "moderation", Name: "GLM 内容审核", Capability: CapModerate, Unit: "次", Default: true,
				},
			},
		},
		{
			Key: "moonshot", Name: "月之暗面 Kimi", Adapter: "openai-compat", BaseURL: "https://api.moonshot.cn/v1",
			Capabilities: []string{CapChat},
			BYOK:         true,
			Notes:        "长上下文与视觉理解，不含生成类能力。",
			Models: []ModelSpec{
				{
					Key: "moonshot-v1-8k", Name: "Moonshot v1 8K", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "moonshot-v1-32k", Name: "Moonshot v1 32K", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "moonshot-v1-128k", Name: "Moonshot v1 128K", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "moonshot-v1-8k-vision-preview", Name: "Moonshot Vision", Capability: CapChat, Unit: "1K tokens", Spec: "图像理解",
				},
			},
		},
		{
			Key: "deepseek", Name: "DeepSeek", Adapter: "openai-compat", BaseURL: "https://api.deepseek.com/v1",
			Capabilities: []string{CapChat},
			BYOK:         true,
			Models: []ModelSpec{
				{
					Key: "deepseek-flash", Name: "DeepSeek Flash", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "deepseek-v4-pro", Name: "DeepSeek V4 Pro", Capability: CapChat, Unit: "1K tokens", Spec: "推理模型",
				},
			},
		},
		{
			Key: "minimax", Name: "MiniMax", Adapter: "openai-compat", BaseURL: "https://api.minimax.cn/v1",
			Capabilities: []string{CapChat, CapImage, CapVideo, CapTTS, CapASR, CapVoiceClone},
			BYOK:         true,
			Notes:        "文本、海螺视频、图像、语音合成、语音识别与音色复刻。",
			Models: []ModelSpec{
				{
					Key: "MiniMax-M3.1-Flash", Name: "MiniMax Flash Pro", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "MiniMax-H3-Image", Name: "MiniMax Image H3", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "MiniMax-H3", Name: "海螺 H3", Capability: CapVideo, Unit: "秒", Default: true,
				},
				{
					Key: "MiniMax-H3-Max", Name: "海螺 H3 Max", Capability: CapVideo, Unit: "秒",
				},
				{
					Key: "MiniMax-H3-Highspeed", Name: "海螺 H3 高速版", Capability: CapVideo, Unit: "秒",
				},
				{
					Key: "MiniMax-H3-Lite", Name: "海螺 H3 Lite", Capability: CapVideo, Unit: "秒",
				},
				{
					Key: "speech-2.8-turbo", Name: "Speech 2.8 Turbo", Capability: CapTTS, Unit: "千字符", Default: true,
				},
				{
					Key: "asr-1.0", Name: "Speech to Text", Capability: CapASR, Unit: "分钟", Default: true,
				},
				{
					Key: "voice-clone", Name: "音色复刻", Capability: CapVoiceClone, Unit: "次", Default: true,
				},
			},
		},
		{
			Key: "siliconflow", Name: "硅基流动", Adapter: "openai-compat", BaseURL: "https://api.siliconflow.cn/v1",
			Capabilities: []string{CapChat, CapImage, CapVideo, CapTTS, CapASR, CapEmbedding, CapRerank},
			BYOK:         true,
			Notes:        "聚合开源模型，覆盖对话、生图、视频、语音与向量。",
			Models: []ModelSpec{
				{
					Key: "Qwen/Qwen2.5-7B-Instruct", Name: "Qwen2.5 7B", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "Kwai-Kolors/Kolors", Name: "Kolors 文生图", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "Wan-AI/Wan2.1-T2V-14B", Name: "Wan2.1 文生视频", Capability: CapVideo, Unit: "秒", Default: true,
				},
				{
					Key: "FunAudioLLM/CosyVoice2-0.5B", Name: "CosyVoice2", Capability: CapTTS, Unit: "千字符", Default: true,
				},
				{
					Key: "FunAudioLLM/SenseVoiceSmall", Name: "SenseVoice", Capability: CapASR, Unit: "分钟", Default: true,
				},
				{
					Key: "BAAI/bge-m3", Name: "BGE M3", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
				{
					Key: "BAAI/bge-reranker-v2-m3", Name: "BGE Reranker", Capability: CapRerank, Unit: "次", Default: true,
				},
			},
		},
		{
			Key: "custom", Name: "自建 / 本地模型", Adapter: "openai-compat", BaseURL: "http://127.0.0.1:11434/v1",
			Capabilities: []string{CapChat, CapImage, CapTTS, CapASR, CapEmbedding, CapRerank},
			BYOK:         true,
			Notes:        "vLLM / Ollama / OneAPI 等自建 OpenAI 兼容端点。",
			Models: []ModelSpec{
				{
					Key: "local-model", Name: "本地模型", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "local-image", Name: "本地生图模型", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "local-tts", Name: "本地语音合成", Capability: CapTTS, Unit: "千字符", Default: true,
				},
				{
					Key: "local-asr", Name: "本地语音识别", Capability: CapASR, Unit: "分钟", Default: true,
				},
				{
					Key: "local-embedding", Name: "本地向量模型", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
				{
					Key: "local-rerank", Name: "本地重排模型", Capability: CapRerank, Unit: "次", Default: true,
				},
			},
		},
		{
			Key: "hunyuan", Name: "腾讯混元", Adapter: "openai-compat", BaseURL: "https://api.hunyuan.cloud.tencent.com/v1",
			Capabilities: []string{CapChat, CapImage, CapVideo, CapEmbedding},
			BYOK:         true,
			Notes:        "混元对话、生图、生视频与向量，提供 OpenAI 兼容端点。",
			Models: []ModelSpec{
				{
					Key: "hunyuan-turbos-latest", Name: "混元 TurboS", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "hunyuan-t1-latest", Name: "混元 T1", Capability: CapChat, Unit: "1K tokens", Spec: "推理模型",
				},
				{
					Key: "hunyuan-image", Name: "混元生图", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "hunyuan-video", Name: "混元生视频", Capability: CapVideo, Unit: "秒", Default: true,
				},
				{
					Key: "hunyuan-embedding", Name: "混元向量", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
			},
		},
		{
			Key: "qianfan", Name: "百度文心（千帆）", Adapter: "openai-compat", BaseURL: "https://qianfan.baidubce.com/v2",
			Capabilities: []string{CapChat, CapImage, CapEmbedding, CapRerank},
			BYOK:         true,
			Notes:        "千帆 v2 OpenAI 兼容端点，文心系列模型。",
			Models: []ModelSpec{
				{
					Key: "ernie-4.5-turbo-128k", Name: "文心 4.5 Turbo", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "ernie-x1-turbo-32k", Name: "文心 X1 Turbo", Capability: CapChat, Unit: "1K tokens", Spec: "深度思考",
				},
				{
					Key: "flux.1-schnell", Name: "FLUX.1 Schnell", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "bge-large-zh", Name: "BGE Large ZH", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
				{
					Key: "bce-reranker-base_v1", Name: "BCE Reranker", Capability: CapRerank, Unit: "次", Default: true,
				},
			},
		},
		{
			Key: "spark", Name: "讯飞星火", Adapter: "openai-compat", BaseURL: "https://spark-api-open.xf-yun.com/v1",
			Capabilities: []string{CapChat},
			BYOK:         true,
			Notes:        "星火大模型 OpenAI 兼容端点。",
			Models: []ModelSpec{
				{
					Key: "4.0Ultra", Name: "星火 4.0 Ultra", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "generalv3.5", Name: "星火 3.5", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "lite", Name: "星火 Lite", Capability: CapChat, Unit: "1K tokens",
				},
			},
		},
		{
			Key: "stepfun", Name: "阶跃星辰", Adapter: "openai-compat", BaseURL: "https://api.stepfun.com/v1",
			Capabilities: []string{CapChat, CapImage, CapVideo, CapTTS, CapASR, CapAudio},
			BYOK:         true,
			Notes:        "Step 系列覆盖对话、图像、视频与音频。",
			Models: []ModelSpec{
				{
					Key: "step-2-16k", Name: "Step-2", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "step-1x-medium", Name: "Step-1X", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "step-video-t2v", Name: "Step-Video", Capability: CapVideo, Unit: "秒", Default: true,
				},
				{
					Key: "step-tts-mini", Name: "Step-TTS", Capability: CapTTS, Unit: "千字符", Default: true,
				},
				{
					Key: "step-asr", Name: "Step-ASR", Capability: CapASR, Unit: "分钟", Default: true,
				},
				{
					Key: "step-audio-2-mini", Name: "Step-Audio", Capability: CapAudio, Unit: "秒", Default: true,
				},
			},
		},
		{
			Key: "yi", Name: "零一万物", Adapter: "openai-compat", BaseURL: "https://api.lingyiwanwu.com/v1",
			Capabilities: []string{CapChat},
			BYOK:         true,
			Models: []ModelSpec{
				{
					Key: "yi-lightning", Name: "Yi Lightning", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "yi-large", Name: "Yi Large", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "yi-vision-v2", Name: "Yi Vision v2", Capability: CapChat, Unit: "1K tokens", Spec: "图像理解",
				},
			},
		},
		{
			Key: "baichuan", Name: "百川智能", Adapter: "openai-compat", BaseURL: "https://api.baichuan-ai.com/v1",
			Capabilities: []string{CapChat, CapEmbedding},
			BYOK:         true,
			Models: []ModelSpec{
				{
					Key: "Baichuan4-Air", Name: "Baichuan4 Air", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "Baichuan4", Name: "Baichuan4", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "Baichuan-Text-Embedding", Name: "Baichuan Embedding", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
			},
		},
		{
			Key: "sensenova", Name: "商汤日日新", Adapter: "openai-compat", BaseURL: "https://api.sensenova.cn/compatible-mode/v1",
			Capabilities: []string{CapChat, CapImage},
			BYOK:         true,
			Notes:        "日日新兼容端点，对话与秒画生图。",
			Models: []ModelSpec{
				{
					Key: "SenseChat-5", Name: "SenseChat 5", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "SenseMirage-3.5", Name: "秒画 3.5", Capability: CapImage, Unit: "张", Default: true,
				},
			},
		},
		{
			Key: "azure", Name: "Azure OpenAI", Adapter: "openai-compat", BaseURL: "https://YOUR_RESOURCE.openai.azure.com/openai/v1",
			Capabilities: []string{CapChat, CapImage, CapTTS, CapASR, CapEmbedding, CapModerate},
			BYOK:         true,
			Notes:        "Base URL 中的 YOUR_RESOURCE 需替换为实际资源名，模型填部署名。",
			Models: []ModelSpec{
				{
					Key: "gpt-4o-mini", Name: "GPT-4o mini", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "gpt-4o", Name: "GPT-4o", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "gpt-image-1", Name: "GPT Image 1", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "tts-1", Name: "TTS 1", Capability: CapTTS, Unit: "千字符", Default: true,
				},
				{
					Key: "whisper-1", Name: "Whisper 1", Capability: CapASR, Unit: "分钟", Default: true,
				},
				{
					Key: "text-embedding-3-large", Name: "Embedding 3 Large", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
			},
		},
		{
			Key: "anthropic", Name: "Anthropic Claude", Adapter: "openai-compat", BaseURL: "https://api.anthropic.com/v1",
			Capabilities: []string{CapChat},
			BYOK:         true,
			Notes:        "官方 OpenAI SDK 兼容层，仅对话能力。",
			Models: []ModelSpec{
				{
					Key: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "claude-opus-4-1", Name: "Claude Opus 4.1", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "claude-haiku-4-5", Name: "Claude Haiku 4.5", Capability: CapChat, Unit: "1K tokens",
				},
			},
		},
		{
			Key: "google", Name: "Google Gemini", Adapter: "openai-compat", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai/",
			Capabilities: []string{CapChat, CapEmbedding},
			BYOK:         true,
			Notes:        "Gemini 的 OpenAI 兼容端点。",
			Models: []ModelSpec{
				{
					Key: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "gemini-2.5-flash", Name: "Gemini 2.5 Flash", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "gemini-2.5-flash-lite", Name: "Gemini 2.5 Flash Lite", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "text-embedding-004", Name: "Gemini Embedding", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
			},
		},
		{
			Key: "xai", Name: "xAI Grok", Adapter: "openai-compat", BaseURL: "https://api.x.ai/v1",
			Capabilities: []string{CapChat, CapImage},
			BYOK:         true,
			Models: []ModelSpec{
				{
					Key: "grok-4", Name: "Grok 4", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "grok-3-mini", Name: "Grok 3 mini", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "grok-2-image-1212", Name: "Grok Image", Capability: CapImage, Unit: "张", Default: true,
				},
			},
		},
		{
			Key: "mistral", Name: "Mistral AI", Adapter: "openai-compat", BaseURL: "https://api.mistral.ai/v1",
			Capabilities: []string{CapChat, CapEmbedding},
			BYOK:         true,
			Models: []ModelSpec{
				{
					Key: "mistral-large-latest", Name: "Mistral Large", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "mistral-small-latest", Name: "Mistral Small", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "pixtral-large-latest", Name: "Pixtral Large", Capability: CapChat, Unit: "1K tokens", Spec: "视觉理解",
				},
				{
					Key: "mistral-embed", Name: "Mistral Embed", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
			},
		},
		{
			Key: "cohere", Name: "Cohere", Adapter: "openai-compat", BaseURL: "https://api.cohere.ai/compatibility/v1",
			Capabilities: []string{CapChat, CapEmbedding, CapRerank},
			BYOK:         true,
			Notes:        "兼容层提供对话，向量与重排按厂商模型标识调用。",
			Models: []ModelSpec{
				{
					Key: "command-r-plus-08-2024", Name: "Command R+", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "command-r-08-2024", Name: "Command R", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "embed-multilingual-v3.0", Name: "Embed Multilingual v3", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
				{
					Key: "rerank-v3.5", Name: "Rerank v3.5", Capability: CapRerank, Unit: "次", Default: true,
				},
			},
		},
		{
			Key: "groq", Name: "Groq", Adapter: "openai-compat", BaseURL: "https://api.groq.com/openai/v1",
			Capabilities: []string{CapChat, CapASR, CapTTS},
			BYOK:         true,
			Notes:        "超低延迟推理，含 Whisper 转写与 PlayAI 语音。",
			Models: []ModelSpec{
				{
					Key: "llama-3.3-70b-versatile", Name: "Llama 3.3 70B", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "llama-3.1-8b-instant", Name: "Llama 3.1 8B", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "whisper-large-v3-turbo", Name: "Whisper Large v3 Turbo", Capability: CapASR, Unit: "分钟", Default: true,
				},
				{
					Key: "playai-tts", Name: "PlayAI TTS", Capability: CapTTS, Unit: "千字符", Default: true,
				},
			},
		},
		{
			Key: "together", Name: "Together AI", Adapter: "openai-compat", BaseURL: "https://api.together.xyz/v1",
			Capabilities: []string{CapChat, CapImage, CapEmbedding, CapRerank},
			BYOK:         true,
			Models: []ModelSpec{
				{
					Key: "meta-llama/Llama-3.3-70B-Instruct-Turbo", Name: "Llama 3.3 70B Turbo", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "black-forest-labs/FLUX.1-schnell", Name: "FLUX.1 Schnell", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "BAAI/bge-large-en-v1.5", Name: "BGE Large EN", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
				{
					Key: "BAAI/bge-reranker-v2-m3", Name: "BGE Reranker", Capability: CapRerank, Unit: "次", Default: true,
				},
			},
		},
		{
			Key: "fireworks", Name: "Fireworks AI", Adapter: "openai-compat", BaseURL: "https://api.fireworks.ai/inference/v1",
			Capabilities: []string{CapChat, CapImage, CapEmbedding},
			BYOK:         true,
			Models: []ModelSpec{
				{
					Key: "accounts/fireworks/models/llama-v3p3-70b-instruct", Name: "Llama 3.3 70B", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "accounts/fireworks/models/flux-1-schnell", Name: "FLUX.1 Schnell", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "accounts/fireworks/models/bge-base-en-v1-5", Name: "BGE Base EN", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
			},
		},
		{
			Key: "openrouter", Name: "OpenRouter", Adapter: "openai-compat", BaseURL: "https://openrouter.ai/api/v1",
			Capabilities: []string{CapChat, CapImage},
			BYOK:         true,
			Notes:        "聚合网关，模型标识形如 vendor/model，可按需自行补充。",
			Models: []ModelSpec{
				{
					Key: "openai/gpt-4o-mini", Name: "GPT-4o mini", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "anthropic/claude-sonnet-4.5", Name: "Claude Sonnet 4.5", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "google/gemini-2.5-pro", Name: "Gemini 2.5 Pro", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "black-forest-labs/flux-1-schnell", Name: "FLUX.1 Schnell", Capability: CapImage, Unit: "张", Default: true,
				},
			},
		},
		{
			Key: "deepinfra", Name: "DeepInfra", Adapter: "openai-compat", BaseURL: "https://api.deepinfra.com/v1/openai",
			Capabilities: []string{CapChat, CapImage, CapASR, CapEmbedding},
			BYOK:         true,
			Models: []ModelSpec{
				{
					Key: "meta-llama/Llama-3.3-70B-Instruct", Name: "Llama 3.3 70B", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "black-forest-labs/FLUX-1-schnell", Name: "FLUX.1 Schnell", Capability: CapImage, Unit: "张", Default: true,
				},
				{
					Key: "openai/whisper-large-v3", Name: "Whisper Large v3", Capability: CapASR, Unit: "分钟", Default: true,
				},
				{
					Key: "BAAI/bge-m3", Name: "BGE M3", Capability: CapEmbedding, Unit: "1K tokens", Default: true,
				},
			},
		},
		{
			Key: "perplexity", Name: "Perplexity", Adapter: "openai-compat", BaseURL: "https://api.perplexity.ai",
			Capabilities: []string{CapChat},
			BYOK:         true,
			Notes:        "带联网检索的对话模型。",
			Models: []ModelSpec{
				{
					Key: "sonar-pro", Name: "Sonar Pro", Capability: CapChat, Unit: "1K tokens", Default: true,
				},
				{
					Key: "sonar", Name: "Sonar", Capability: CapChat, Unit: "1K tokens",
				},
				{
					Key: "sonar-reasoning-pro", Name: "Sonar Reasoning Pro", Capability: CapChat, Unit: "1K tokens",
				},
			},
		},
		{
			Key: "yinchao", Name: "音潮", Adapter: "yinchao", BaseURL: "https://open.yinchaoyongxian.com",
			Capabilities: []string{CapMusic},
			BYOK:         true,
			Notes:        "AI 音乐生成：提示词生歌、纯音乐与仿写，异步任务轮询取回 mp3。",
			Models: []ModelSpec{
				{
					Key: "v4.5", Name: "音潮 v4.5", Capability: CapMusic, Unit: "首", Spec: "提示词最长 3000 字，支持纯音乐", Default: true, Weight: 100, InputTypes: []string{"text"}, OutputTypes: []string{"audio"},
					ParamDefs: []ModelParam{
						{Key: "style", Name: "风格", Type: "select", Options: []string{"流行", "轻音乐", "摇滚", "电子", "民谣", "古风"}, AutoSupported: true},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "首", CostPrice: 0.22, InboundPrice: 0.4, SuggestPrice: 0.8},
					},
				},
			},
		},
		{
			Key: "likeadmin", Name: "算力超市 / likeadmin", Adapter: "image-human", BaseURL: "https://api.likeadmin.cn",
			Capabilities: []string{CapDigitalHuman, CapRealtimeDigitalHuman},
			BYOK:         true,
			Notes:        "数字人：上传一张形象图片，文本或音频驱动口型，按音频/视频时长（秒）计费。",
			Models: []ModelSpec{
				{
					Key: "image_human", Name: "数字人", Capability: CapDigitalHuman, Unit: "秒", Spec: "文本/音频驱动，输出 fast/standard/2K/4K", Default: true, Endpoint: "/api/v1/apps/image_human/submit", Weight: 100, InputTypes: []string{"text", "audio", "image"}, OutputTypes: []string{"video"},
					ParamDefs: []ModelParam{
						{Key: "mode", Name: "清晰度", Type: "select", Options: []string{"fast", "standard", "2k", "4k"}, Default: "standard", AutoSupported: false},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.02, InboundPrice: 0.03, SuggestPrice: 0.04},
						ModelPrice{Match: map[string]string{"mode": "standard"}, Unit: "秒", CostPrice: 0.03, InboundPrice: 0.04, SuggestPrice: 0.05},
						ModelPrice{Match: map[string]string{"mode": "2k"}, Unit: "秒", CostPrice: 0.06, InboundPrice: 0.07, SuggestPrice: 0.08},
						ModelPrice{Match: map[string]string{"mode": "4k"}, Unit: "秒", CostPrice: 0.12, InboundPrice: 0.2, SuggestPrice: 0.3},
					},
				},
				{
					Key: "image_human_realtime", Name: "数字人（实时）", Capability: CapRealtimeDigitalHuman, Unit: "秒", Spec: "实时数字人分段口播，复用数字人模型，文本/音频驱动，输出 fast/standard/2K/4K", Default: true, Badge: "实时", Endpoint: "/api/v1/apps/image_human/submit", Weight: 100, InputTypes: []string{"text", "audio", "image"}, OutputTypes: []string{"video"},
					ParamDefs: []ModelParam{
						{Key: "mode", Name: "清晰度", Type: "select", Options: []string{"fast", "standard", "2k", "4k"}, Default: "standard", AutoSupported: false},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.02, InboundPrice: 0.03, SuggestPrice: 0.04},
						ModelPrice{Match: map[string]string{"mode": "standard"}, Unit: "秒", CostPrice: 0.03, InboundPrice: 0.04, SuggestPrice: 0.05},
						ModelPrice{Match: map[string]string{"mode": "2k"}, Unit: "秒", CostPrice: 0.06, InboundPrice: 0.07, SuggestPrice: 0.08},
						ModelPrice{Match: map[string]string{"mode": "4k"}, Unit: "秒", CostPrice: 0.12, InboundPrice: 0.2, SuggestPrice: 0.3},
					},
				},
			},
		},
		{
			Key: "vidu", Name: "生数 Vidu", Adapter: "vidu", BaseURL: viduDefaultBaseURL,
			Capabilities: []string{CapDigitalHuman, CapRealtimeDigitalHuman},
			BYOK:         true,
			Notes:        "Vidu S3 Avatar：数字人模型走异步生成；实时模型走组件版实时流（WS 推送文本与 24kHz PCM，阿里云 ARTC 播放实时数字人）。使用开放平台 API Key（Authorization: Token vda_xxx）。",
			Models: []ModelSpec{
				{
					Key: "vidu-s3", Name: "Vidu S3 数字人", Capability: CapDigitalHuman, Unit: "秒", Spec: "单图 + 音频/文本驱动，输出 720P/1080P/2K", Default: true, Badge: "Vidu S3",
					Weight: 100, InputTypes: []string{"image", "audio", "text"}, OutputTypes: []string{"video"},
					Params: map[string]any{"model": "vidu-s3"},
					ParamDefs: []ModelParam{
						{Key: "mode", Name: "清晰度", Type: "select", Options: []string{"fast", "standard", "2k", "4k"}, Default: "standard", AutoSupported: false},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.06, InboundPrice: 0.08, SuggestPrice: 0.15},
						ModelPrice{Match: map[string]string{"mode": "standard"}, Unit: "秒", CostPrice: 0.08, InboundPrice: 0.10, SuggestPrice: 0.20},
						ModelPrice{Match: map[string]string{"mode": "2k"}, Unit: "秒", CostPrice: 0.10, InboundPrice: 0.12, SuggestPrice: 0.25},
						ModelPrice{Match: map[string]string{"mode": "4k"}, Unit: "秒", CostPrice: 0.10, InboundPrice: 0.12, SuggestPrice: 0.25},
					},
				},
				{
					Key: "vidu-s3-realtime", Name: "Vidu S3 实时", Capability: CapRealtimeDigitalHuman, Unit: "秒", Spec: "Vidu S3-Avatar 组件版实时流：单图创建实时数字人，WS 推送文本与 24kHz PCM，阿里云 ARTC 实时音视频，720P/1080P/2K", Default: true, Badge: "实时",
					Weight: 100, InputTypes: []string{"image", "audio", "text"}, OutputTypes: []string{"video"},
					Params: map[string]any{"model": "vidu-s3"},
					ParamDefs: []ModelParam{
						{Key: "mode", Name: "清晰度", Type: "select", Options: []string{"fast", "standard", "2k", "4k"}, Default: "standard", AutoSupported: false},
					},
					Prices: []ModelPrice{
						ModelPrice{Unit: "秒", CostPrice: 0.06, InboundPrice: 0.08, SuggestPrice: 0.15},
						ModelPrice{Match: map[string]string{"mode": "standard"}, Unit: "秒", CostPrice: 0.08, InboundPrice: 0.10, SuggestPrice: 0.20},
						ModelPrice{Match: map[string]string{"mode": "2k"}, Unit: "秒", CostPrice: 0.10, InboundPrice: 0.12, SuggestPrice: 0.25},
						ModelPrice{Match: map[string]string{"mode": "4k"}, Unit: "秒", CostPrice: 0.10, InboundPrice: 0.12, SuggestPrice: 0.25},
					},
				},
			},
		},
	}
}

func encodeCatalog(seed catalogSeed) (capsJSON, specsJSON string) {
	raw, _ := json.Marshal(seed.Capabilities)
	specs, _ := json.Marshal(CatalogMeta{Notes: seed.Notes, Models: seed.Models})
	return string(raw), string(specs)
}

// decodeMeta 解析目录 specs_json，失败时返回空元数据。
func decodeMeta(raw string) CatalogMeta {
	var meta CatalogMeta
	if strings.TrimSpace(raw) == "" {
		return meta
	}
	_ = json.Unmarshal([]byte(raw), &meta)
	return meta
}

// decodeStrings 解析字符串数组 JSON。
func decodeStrings(raw string) []string {
	var out []string
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}
