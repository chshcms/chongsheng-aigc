package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/cache"
	"github.com/chongsheng-aigc/server/internal/infra/database"
	"github.com/chongsheng-aigc/server/internal/infra/queue"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"gorm.io/gorm"
)

// Module AI 模块：全模态网关、会话、生成任务、媒体资产与用量。
type Module struct {
	core.BaseModule
	svc     *Service
	handler *Handler
	queue   *queue.Manager
}

func NewModule(db *gorm.DB, cipher *core.Cipher, q *queue.Manager, st storage.Storage, c cache.Cache) *Module {
	svc := NewService(db, cipher, q, st, c)
	return &Module{svc: svc, handler: NewHandler(svc), queue: q}
}

func (m *Module) Name() string { return "ai" }

// Service 返回 AI 领域服务，供装配期注入计费实现。
func (m *Module) Service() *Service { return m.svc }

// SetTenantLoader 注入平台侧站点上下文加载器。
func (m *Module) SetTenantLoader(l TenantLoader) { m.svc.SetTenantLoader(l) }

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{
			Module:  "ai",
			Version: 1,
			Name:    "init_ai_gateway",
			Up: func(ctx context.Context, db *gorm.DB) error {
				if err := db.AutoMigrate(
					&ProviderCatalog{},
					&ProviderInstance{},
					&Conversation{},
					&Message{},
					&UsageLog{},
					&GenerationTask{},
					&Asset{},
				); err != nil {
					return err
				}
				return seedCatalog(db.WithContext(ctx))
			},
		},
		{
			Module:  "ai",
			Version: 2,
			Name:    "generation_ownership",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&GenerationTask{}, &Asset{})
			},
		},
		{
			Module:  "ai",
			Version: 3,
			Name:    "prompt_and_moderation",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&GenerationTask{}, &PromptTemplate{}, &ModerationRule{})
			},
		},
		{
			Module:  "ai",
			Version: 4,
			Name:    "expand_provider_catalog",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return seedCatalog(db.WithContext(ctx))
			},
		},
		{
			Module:  "ai",
			Version: 5,
			Name:    "catalog_override",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&ProviderCatalog{})
			},
		},
		{
			Module:  "ai",
			Version: 6,
			Name:    "sync_provider_catalog",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return seedCatalog(db.WithContext(ctx))
			},
		},
		{
			Module:  "ai",
			Version: 7,
			Name:    "asset_soft_delete",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&Asset{})
			},
		},
		{
			Module:  "ai",
			Version: 8,
			Name:    "add_yinchao_catalog",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return seedCatalog(db.WithContext(ctx))
			},
		},
		{
			Module:  "ai",
			Version: 9,
			Name:    "sync_platform_provider_models",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 平台实例的能力/模型以厂商目录为准，修复历史遗留的旧模型副本。
				pdb := db.WithContext(core.WithPlatform(ctx))
				var catalogs []ProviderCatalog
				if err := pdb.Find(&catalogs).Error; err != nil {
					return err
				}
				for _, cat := range catalogs {
					raw, err := json.Marshal(decodeMeta(cat.SpecsJSON).Models)
					if err != nil {
						return err
					}
					if err := pdb.Model(&ProviderInstance{}).
						Where("tenant_id = ? AND provider_key = ?", PlatformTenantID, cat.ProviderKey).
						Updates(map[string]any{
							"capabilities_json": cat.CapabilitiesJSON,
							"models_json":       string(raw),
							"updated_at":        nowUTC(),
						}).Error; err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			Module:  "ai",
			Version: 10,
			Name:    "usage_log_payload",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&UsageLog{})
			},
		},
		{
			Module:  "ai",
			Version: 11,
			Name:    "resync_platform_provider_models",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 平台实例模型以厂商目录为准，修复目录更新后实例仍保留旧模型副本的问题。
				pdb := db.WithContext(core.WithPlatform(ctx))
				var catalogs []ProviderCatalog
				if err := pdb.Find(&catalogs).Error; err != nil {
					return err
				}
				for _, cat := range catalogs {
					raw, err := json.Marshal(decodeMeta(cat.SpecsJSON).Models)
					if err != nil {
						return err
					}
					if err := pdb.Model(&ProviderInstance{}).
						Where("tenant_id = ? AND provider_key = ?", PlatformTenantID, cat.ProviderKey).
						Updates(map[string]any{
							"capabilities_json": cat.CapabilitiesJSON,
							"models_json":       string(raw),
							"updated_at":        nowUTC(),
						}).Error; err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			Module:  "ai",
			Version: 12,
			Name:    "resync_builtin_catalog",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 按代码内置目录强制覆盖存量厂商目录与实例的模型、能力。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 13,
			Name:    "fix_dashscope_chat_default",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 修正阿里百炼默认对话模型：qwen3.8-flash 在上游不存在，改用已验证可用的 qwen3.5-plus。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 14,
			Name:    "fix_dashscope_media_models",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 修正阿里百炼图片/视频模型：qwen-image-3.0、qwen-video-3.0 上游不存在，改用已验证的万相系列。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 15,
			Name:    "fix_dashscope_tts_model",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 修正阿里百炼语音合成模型：cosyvoice-v1 在多模态接口不存在，改用 qwen3-tts-flash。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 16,
			Name:    "fix_dashscope_image_edit_model",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 旧 qwen-image-edit 系列已下线（上游 Model not exist），
				// 参考图编辑改用 qwen-image-2.0-pro 并补充到图片模型目录。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 17,
			Name:    "add_dashscope_reference_video",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 补充万相 3.0 全能视频模型，支持图片/视频/音频参考生视频。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 18,
			Name:    "provider_logo_and_api_keys",
			Up: func(ctx context.Context, db *gorm.DB) error {
				if err := db.AutoMigrate(&ProviderCatalog{}, &ProviderInstance{}); err != nil {
					return err
				}
				// 历史单密钥实例回填为密钥条目，后台可按条目维护能力、权重与启停。
				pdb := db.WithContext(core.WithPlatform(ctx))
				var rows []ProviderInstance
				if err := pdb.Where("(api_keys_json IS NULL OR api_keys_json = '' OR api_keys_json = '[]') AND api_key_enc <> ''").
					Find(&rows).Error; err != nil {
					return err
				}
				for _, row := range rows {
					entries := []ProviderKeyEntry{{
						ID: core.NewID(), Name: "默认密钥", KeyEnc: row.APIKeyEnc,
						Capabilities: decodeStrings(row.CapabilitiesJSON), Weight: 100, Enabled: true,
					}}
					if err := pdb.Model(&ProviderInstance{}).Where("id = ?", row.ID).
						Update("api_keys_json", encodeKeyEntries(entries)).Error; err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			Module:  "ai",
			Version: 19,
			Name:    "add_digital_human_catalog",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 新增算力超市（数字人）内置厂商目录。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 20,
			Name:    "fix_cosyvoice_tts_endpoint",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// CosyVoice 不支持多模态生成接口，改用语音合成接口；
				// 配置的是系统音色时，v3.5 无法合成，回退到支持系统音色的 v3-flash。
				const ttsPath = "/api/v1/services/audio/tts/SpeechSynthesizer"
				pdb := db.WithContext(core.WithPlatform(ctx))
				var cats []ProviderCatalog
				if err := pdb.Find(&cats).Error; err != nil {
					return err
				}
				for _, row := range cats {
					meta := decodeMeta(row.SpecsJSON)
					if !fixCosyVoiceModels(meta.Models, ttsPath) {
						continue
					}
					raw, err := json.Marshal(meta)
					if err != nil {
						return err
					}
					if err := pdb.Model(&ProviderCatalog{}).Where("id = ?", row.ID).Update("specs_json", string(raw)).Error; err != nil {
						return err
					}
				}
				var instances []ProviderInstance
				if err := pdb.Find(&instances).Error; err != nil {
					return err
				}
				for _, row := range instances {
					models := decodeModels(row.ModelsJSON)
					if !fixCosyVoiceModels(models, ttsPath) {
						continue
					}
					raw, err := json.Marshal(models)
					if err != nil {
						return err
					}
					if err := pdb.Model(&ProviderInstance{}).Where("id = ?", row.ID).Update("models_json", string(raw)).Error; err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			Module:  "ai",
			Version: 21,
			Name:    "asset_public",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 资产增加公开开关：站点作品列表仅展示公开资产，存量默认公开。
				return db.AutoMigrate(&Asset{})
			},
		},
		{
			Module:  "ai",
			Version: 22,
			Name:    "site_translation_cache",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 装修文案译文服务端缓存，避免每个访客都调用模型翻译一次。
				return db.AutoMigrate(&SiteTranslation{})
			},
		},
		{
			Module:  "ai",
			Version: 23,
			Name:    "site_translation_tenant_key",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 唯一索引补上租户维度，避免不同站点共用同一原文时互相覆盖。
				if db.Migrator().HasTable(&SiteTranslation{}) {
					if err := db.Migrator().DropIndex(&SiteTranslation{}, "uk_site_translation"); err != nil {
						return err
					}
				}
				return db.AutoMigrate(&SiteTranslation{})
			},
		},
		{
			Module:  "ai",
			Version: 24,
			Name:    "usage_log_status",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&UsageLog{})
			},
		},
		{
			Module:  "ai",
			Version: 25,
			Name:    "platform_ai_log",
			Up: func(ctx context.Context, db *gorm.DB) error {
				return db.AutoMigrate(&PlatformAILog{})
			},
		},
		{
			Module:  "ai",
			Version: 26,
			Name:    "upstream_job_id",
			Up: func(ctx context.Context, db *gorm.DB) error {
				if err := db.AutoMigrate(&UsageLog{}); err != nil {
					return err
				}
				return db.AutoMigrate(&PlatformAILog{})
			},
		},
		{
			Module:  "ai",
			Version: 27,
			Name:    "digital_human_asset_kind",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 存量数字人作品从 video 修正为独立的 digital 类型，避免出现在普通视频作品里。
				return db.WithContext(ctx).Exec(
					"UPDATE ai_asset SET kind = ? WHERE kind = ? AND task_id IN (SELECT id FROM ai_generation_task WHERE capability = ?)",
					"digital", CapVideo, CapDigitalHuman,
				).Error
			},
		},
		{
			Module:  "ai",
			Version: 28,
			Name:    "volc_visual_models",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 火山引擎新增 OmniHuman 2.0 数字人与动作模仿 2.0，刷新目录与厂商实例模型。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 29,
			Name:    "volc_visual_api_key_endpoint",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 即梦 API Key 模式改走 openapi.cv.volces.com，刷新模型默认地址。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 30,
			Name:    "jimeng_provider",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 即梦视觉拆分为独立厂商，使用独立的 API 访问密钥。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 31,
			Name:    "provider_logo_text",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// LOGO 可能是带签名参数的长地址，放宽字段长度。
				if db.Dialector.Name() == "sqlite" {
					return nil
				}
				return db.Migrator().AlterColumn(&ProviderCatalog{}, "Logo")
			},
		},
		{
			Module:  "ai",
			Version: 32,
			Name:    "provider_capability_adapters",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 补齐各家原生能力后，清理目录中无法接入的上游能力，避免目录宣告与适配器不一致。
				if err := forceSeedCatalog(ctx, db); err != nil {
					return err
				}
				return pruneProviderCapabilities(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 33,
			Name:    "prune_unbacked_capabilities",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 百炼未接入数字人、likeadmin 仅接数字人，清理其余无法调用的能力宣告。
				return pruneProviderCapabilities(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 34,
			Name:    "reseed_capability_models",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 音频与音色复刻使用独立模型 key，先清理重复宣告再按内置目录补齐。
				if err := pruneProviderCapabilities(ctx, db); err != nil {
					return err
				}
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 35,
			Name:    "prune_unbacked_capabilities_v2",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 目录补齐会合并能力，最后再按适配器实际支持范围收敛一次。
				return pruneProviderCapabilities(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 36,
			Name:    "reseed_audio_endpoint",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 方舟音频模型此前被误清理，按内置目录重新补齐目录与实例模型。
				if err := pruneProviderCapabilities(ctx, db); err != nil {
					return err
				}
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 37,
			Name:    "kling_model_names",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 可灵旧版接口只接受旧枚举模型名，清理占位模型后按内置目录补齐。
				if err := pruneProviderCapabilities(ctx, db); err != nil {
					return err
				}
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 38,
			Name:    "realtime_digital_human_capability",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 实时数字人拆为独立能力：补充厂商能力与实时模型（复用既有厂商模型，价目单独维护）。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 39,
			Name:    "generation_task_billing_and_request_unique",
			Up: func(ctx context.Context, db *gorm.DB) error {
				if err := db.AutoMigrate(&GenerationTask{}); err != nil {
					return err
				}
				// 历史并发提交可能遗留同租户同能力同请求号的重复任务：保留最早一条，其余取消并改写请求号，
				// 保证唯一索引可以建立且重复任务不再继续执行。
				type dupGroup struct {
					TenantID   string
					Capability string
					RequestID  string
				}
				var groups []dupGroup
				if err := db.Model(&GenerationTask{}).
					Select("tenant_id, capability, request_id").
					Group("tenant_id, capability, request_id").
					Having("COUNT(*) > 1").Scan(&groups).Error; err != nil {
					return err
				}
				for _, g := range groups {
					var rows []GenerationTask
					if err := db.Where("tenant_id = ? AND capability = ? AND request_id = ?", g.TenantID, g.Capability, g.RequestID).
						Order("created_at asc, id asc").Find(&rows).Error; err != nil {
						return err
					}
					for _, row := range rows[1:] {
						if err := db.Model(&GenerationTask{}).Where("id = ?", row.ID).Updates(map[string]any{
							"status":     TaskCanceled,
							"request_id": "dup-" + row.ID,
							"updated_at": nowUTC(),
						}).Error; err != nil {
							return err
						}
					}
				}
				return database.CreateIndexIfNotExists(db, "ai_generation_task", "uk_ai_task_tenant_cap_req", "tenant_id, capability, request_id", true)
			},
		},
		{
			Module:  "ai",
			Version: 40,
			Name:    "vidu_s3_digital_human",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 新增 Vidu S3 数字人厂商（离线版单图 + 音频/文本驱动），补充目录与已有实例模型。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 41,
			Name:    "dashscope_liveportrait_digital_human",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 阿里云百炼接入灵动人像 LivePortrait：数字人与实时数字人分段口播模型。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 42,
			Name:    "dashscope_liveportrait_key_capabilities",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 既有百炼密钥若已包含媒体生成类能力，自动补齐数字人与实时数字人能力，免去手工重勾。
				return enableDashscopeDigitalHumanKeys(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 43,
			Name:    "dashscope_liveportrait_not_default",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// LivePortrait 作为新增可选项，不改变各站点原有默认数字人模型。
				return clearLivePortraitDefault(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 44,
			Name:    "dashscope_happyshrimp_music",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 阿里云百炼接入 HappyShrimp 2.0 音乐生成模型。
				return forceSeedCatalog(ctx, db)
			},
		},
		{
			Module:  "ai",
			Version: 45,
			Name:    "dashscope_latest_models",
			Up: func(ctx context.Context, db *gorm.DB) error {
				// 阿里云百炼 2026 年末最新模型目录：Qwen 文本/图像/视频/语音识别/向量等。
				return forceSeedCatalog(ctx, db)
			},
		},
	}
}

// pruneCapabilities 目录中宣告但上游没有可用接口的能力，按厂商清理。
var pruneCapabilities = map[string][]string{
	"volcengine": {CapRerank, CapModerate, CapMusic},
	"dashscope":  {CapModerate},
	"likeadmin":  {CapASR, CapTTS, CapImage, CapVideo, CapMusic},
}

// pruneModels 上游已下线或未公开的模型，按厂商清理。
var pruneModels = map[string][]string{
	"volcengine": {"doubao-seed-music", "seed-audio-1.0"},
	"minimax":    {"Speech-to-Text"},
	"kling":      {"kling-4.0"},
}

// pruneProviderCapabilities 移除目录与实例中无法接入的能力与模型。
func pruneProviderCapabilities(ctx context.Context, db *gorm.DB) error {
	now := nowUTC()
	pdb := db.WithContext(core.WithPlatform(ctx))
	var cats []ProviderCatalog
	if err := pdb.Find(&cats).Error; err != nil {
		return err
	}
	for _, row := range cats {
		updates := map[string]any{}
		caps := decodeStrings(row.CapabilitiesJSON)
		if pruned := dropStrings(caps, pruneCapabilities[row.ProviderKey]); len(pruned) != len(caps) {
			raw, _ := json.Marshal(pruned)
			updates["capabilities_json"] = string(raw)
		}
		meta := decodeMeta(row.SpecsJSON)
		if models := dropModels(meta.Models, pruneModels[row.ProviderKey]); len(models) != len(meta.Models) {
			meta.Models = models
			raw, _ := json.Marshal(meta)
			updates["specs_json"] = string(raw)
		}
		if len(updates) == 0 {
			continue
		}
		updates["updated_at"] = now
		if err := pdb.Model(&ProviderCatalog{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
			return err
		}
	}
	var instances []ProviderInstance
	if err := pdb.Find(&instances).Error; err != nil {
		return err
	}
	for _, row := range instances {
		updates := map[string]any{}
		caps := decodeStrings(row.CapabilitiesJSON)
		if pruned := dropStrings(caps, pruneCapabilities[row.ProviderKey]); len(pruned) != len(caps) {
			raw, _ := json.Marshal(pruned)
			updates["capabilities_json"] = string(raw)
		}
		models := decodeModels(row.ModelsJSON)
		if pruned := dropModels(models, pruneModels[row.ProviderKey]); len(pruned) != len(models) {
			raw, _ := json.Marshal(pruned)
			updates["models_json"] = string(raw)
		}
		// MiniMax 旧域名已停止维护，历史实例统一迁移到国内新域名。
		if row.ProviderKey == "minimax" && strings.TrimSpace(row.BaseURL) == "https://api.minimax.chat/v1" {
			updates["base_url"] = "https://api.minimax.cn/v1"
		}
		if len(updates) == 0 {
			continue
		}
		updates["updated_at"] = now
		if err := pdb.Model(&ProviderInstance{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}

// dropStrings 从列表中移除指定值。
func dropStrings(list []string, remove []string) []string {
	if len(remove) == 0 {
		return list
	}
	drop := make(map[string]bool, len(remove))
	for _, item := range remove {
		drop[item] = true
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if !drop[item] {
			out = append(out, item)
		}
	}
	return out
}

// dropModels 按模型 key 移除指定模型。
func dropModels(models []ModelSpec, remove []string) []ModelSpec {
	if len(remove) == 0 {
		return models
	}
	drop := make(map[string]bool, len(remove))
	for _, item := range remove {
		drop[item] = true
	}
	out := make([]ModelSpec, 0, len(models))
	for _, m := range models {
		if !drop[m.Key] {
			out = append(out, m)
		}
	}
	return out
}

// fixCosyVoiceModels 修正存量 CosyVoice 模型的请求地址与不兼容的系统音色配置。
func fixCosyVoiceModels(models []ModelSpec, ttsPath string) bool {
	changed := false
	for i := range models {
		m := &models[i]
		if m.Capability != CapTTS || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(m.Key)), "cosyvoice") {
			continue
		}
		if ep := strings.TrimSpace(m.Endpoint); ep != "" && !strings.Contains(ep, "/audio/tts") {
			m.Endpoint = ttsPath
			changed = true
		}
		// v3.5 不支持系统音色，使用系统音色的配置改为 v3-flash。
		if strings.HasPrefix(strings.ToLower(m.Key), "cosyvoice-v3.5") && hasSystemVoice(m.ParamDefs) {
			m.Key = "cosyvoice-v3-flash"
			if strings.TrimSpace(m.Name) == "" || strings.Contains(m.Name, "3.5") {
				m.Name = "CosyVoice V3 Flash"
			}
			changed = true
		}
	}
	return changed
}

// hasSystemVoice 判断音色参数中是否配置了 CosyVoice 系统音色（音色 ID 以 long 开头）。
func hasSystemVoice(defs []ModelParam) bool {
	for _, def := range defs {
		if def.Key != "voice" {
			continue
		}
		for _, item := range def.Items {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(item.Value)), "long") {
				return true
			}
		}
	}
	return false
}

// seedCatalog 幂等写入内置厂商目录；仅更新元数据，不覆盖启停状态。
func seedCatalog(db *gorm.DB) error {
	now := nowUTC()
	for _, seed := range builtinCatalog() {
		capsJSON, specsJSON := encodeCatalog(seed)
		var row ProviderCatalog
		err := db.Where("provider_key = ?", seed.Key).First(&row).Error
		if err == gorm.ErrRecordNotFound {
			row = ProviderCatalog{
				ID:               core.NewID(),
				ProviderKey:      seed.Key,
				Name:             seed.Name,
				Adapter:          seed.Adapter,
				DefaultBaseURL:   seed.BaseURL,
				CapabilitiesJSON: capsJSON,
				SpecsJSON:        specsJSON,
				BYOKSupported:    seed.BYOK,
				CatalogVersion:   catalogVersion,
				Enabled:          true,
				CreatedAt:        now,
				UpdatedAt:        now,
			}
			if err := db.Create(&row).Error; err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		// 平台改过能力/模型的厂商不再随版本覆盖。
		if row.Overridden {
			continue
		}
		if err := db.Model(&ProviderCatalog{}).Where("id = ?", row.ID).Updates(map[string]any{
			"name":              seed.Name,
			"adapter":           seed.Adapter,
			"default_base_url":  seed.BaseURL,
			"capabilities_json": capsJSON,
			"specs_json":        specsJSON,
			"byok_supported":    seed.BYOK,
			"catalog_version":   catalogVersion,
			"updated_at":        now,
		}).Error; err != nil {
			return err
		}
	}
	return nil
}

// clearLivePortraitDefault 将百炼 LivePortrait 模型的默认标记移除，保持存量站点原有默认数字人模型不变。
func clearLivePortraitDefault(ctx context.Context, db *gorm.DB) error {
	pdb := db.WithContext(core.WithPlatform(ctx))
	targets := map[string]bool{"liveportrait": true, "liveportrait-realtime": true}
	var cats []ProviderCatalog
	if err := pdb.Where("provider_key = ?", "dashscope").Find(&cats).Error; err != nil {
		return err
	}
	for _, cat := range cats {
		spec := map[string]any{}
		if strings.TrimSpace(cat.SpecsJSON) != "" {
			_ = json.Unmarshal([]byte(cat.SpecsJSON), &spec)
		}
		models, _ := spec["models"].([]any)
		changed := false
		for _, raw := range models {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			key, _ := m["key"].(string)
			if targets[key] {
				if def, _ := m["default"].(bool); def {
					m["default"] = false
					changed = true
				}
			}
		}
		if !changed {
			continue
		}
		raw, err := json.Marshal(spec)
		if err != nil {
			return err
		}
		if err := pdb.Model(&ProviderCatalog{}).Where("id = ?", cat.ID).UpdateColumn("specs_json", string(raw)).Error; err != nil {
			return err
		}
	}
	var insts []ProviderInstance
	if err := pdb.Where("provider_key = ?", "dashscope").Find(&insts).Error; err != nil {
		return err
	}
	for _, inst := range insts {
		var models []map[string]any
		if strings.TrimSpace(inst.ModelsJSON) != "" {
			_ = json.Unmarshal([]byte(inst.ModelsJSON), &models)
		}
		changed := false
		for _, m := range models {
			key, _ := m["key"].(string)
			if targets[key] {
				if def, _ := m["default"].(bool); def {
					m["default"] = false
					changed = true
				}
			}
		}
		if !changed {
			continue
		}
		raw, err := json.Marshal(models)
		if err != nil {
			return err
		}
		if err := pdb.Model(&ProviderInstance{}).Where("id = ?", inst.ID).UpdateColumn("models_json", string(raw)).Error; err != nil {
			return err
		}
	}
	return nil
}

// enableDashscopeDigitalHumanKeys 为既有百炼密钥条目补齐数字人能力：仅处理已启用且已授权媒体生成类能力、但能力列表非空的密钥。
func enableDashscopeDigitalHumanKeys(ctx context.Context, db *gorm.DB) error {
	pdb := db.WithContext(core.WithPlatform(ctx))
	var rows []ProviderInstance
	if err := pdb.Where("provider_key = ?", "dashscope").Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		entries := decodeKeyEntries(row.APIKeysJSON)
		if len(entries) == 0 {
			continue
		}
		changed := false
		for i := range entries {
			entry := &entries[i]
			if !entry.Enabled || len(entry.Capabilities) == 0 {
				continue
			}
			hasMedia := contains(entry.Capabilities, CapVideo) || contains(entry.Capabilities, CapImage) || contains(entry.Capabilities, CapTTS) || contains(entry.Capabilities, CapAudio)
			if !hasMedia {
				continue
			}
			if !contains(entry.Capabilities, CapDigitalHuman) {
				entry.Capabilities = append(entry.Capabilities, CapDigitalHuman)
				changed = true
			}
			if !contains(entry.Capabilities, CapRealtimeDigitalHuman) {
				entry.Capabilities = append(entry.Capabilities, CapRealtimeDigitalHuman)
				changed = true
			}
		}
		if !changed {
			continue
		}
		raw, err := json.Marshal(entries)
		if err != nil {
			return err
		}
		if err := pdb.Model(&ProviderInstance{}).Where("id = ?", row.ID).UpdateColumn("api_keys_json", string(raw)).Error; err != nil {
			return err
		}
	}
	return nil
}

// forceSeedCatalog 按内置目录同步厂商目录与实例：只补充缺失的能力与模型，
// 保留平台/租户已配置的模型参数、价格、密钥与定制标记，绝不覆盖已有配置。
func forceSeedCatalog(ctx context.Context, db *gorm.DB) error {
	now := nowUTC()
	pdb := db.WithContext(core.WithPlatform(ctx))
	for _, seed := range builtinCatalog() {
		capsJSON, specsJSON := encodeCatalog(seed)
		seedModels, err := seedModelMaps(seed.Models)
		if err != nil {
			return err
		}
		var row ProviderCatalog
		err = pdb.Where("provider_key = ?", seed.Key).First(&row).Error
		if err == gorm.ErrRecordNotFound {
			row = ProviderCatalog{
				ID:               core.NewID(),
				ProviderKey:      seed.Key,
				Name:             seed.Name,
				Adapter:          seed.Adapter,
				DefaultBaseURL:   seed.BaseURL,
				CapabilitiesJSON: capsJSON,
				SpecsJSON:        specsJSON,
				BYOKSupported:    seed.BYOK,
				CatalogVersion:   catalogVersion,
				Enabled:          true,
				CreatedAt:        now,
				UpdatedAt:        now,
			}
			if err := pdb.Create(&row).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			updates := map[string]any{
				"capabilities_json": mergeCapsJSON(row.CapabilitiesJSON, seed.Capabilities),
				"specs_json":        mergeSpecsJSON(row.SpecsJSON, seedModels),
				"byok_supported":    seed.BYOK,
				"catalog_version":   catalogVersion,
				"updated_at":        now,
			}
			// 平台改过的厂商只补模型，不改名称、适配器与默认地址。
			if !row.Overridden {
				updates["name"] = seed.Name
				updates["adapter"] = seed.Adapter
				updates["default_base_url"] = seed.BaseURL
			}
			if err := pdb.Model(&ProviderCatalog{}).Where("id = ?", row.ID).Updates(updates).Error; err != nil {
				return err
			}
		}
		// 已保存的厂商实例是能力/模型的副本（平台与租户实例都可能存在），仅补充缺失部分。
		var insts []ProviderInstance
		if ierr := pdb.Where("provider_key = ?", seed.Key).Find(&insts).Error; ierr != nil {
			return ierr
		}
		for _, inst := range insts {
			if err := pdb.Model(&ProviderInstance{}).Where("id = ?", inst.ID).Updates(map[string]any{
				"capabilities_json": mergeCapsJSON(inst.CapabilitiesJSON, seed.Capabilities),
				"models_json":       mergeModelsJSON(inst.ModelsJSON, seedModels),
				"updated_at":        now,
			}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// seedModelMaps 将内置模型转换为通用 map，便于与存量 JSON 合并。
func seedModelMaps(models []ModelSpec) ([]map[string]any, error) {
	raw, err := json.Marshal(models)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// mergeModelsJSON 按模型 key 合并：保留存量配置，追加缺失的内置模型。
func mergeModelsJSON(existing string, seed []map[string]any) string {
	var cur []map[string]any
	if strings.TrimSpace(existing) != "" {
		_ = json.Unmarshal([]byte(existing), &cur)
	}
	seen := make(map[string]bool, len(cur))
	for _, m := range cur {
		if k, ok := m["key"].(string); ok {
			seen[k] = true
		}
	}
	for _, m := range seed {
		k, _ := m["key"].(string)
		if k == "" || seen[k] {
			continue
		}
		cur = append(cur, m)
		seen[k] = true
	}
	raw, err := json.Marshal(cur)
	if err != nil {
		return existing
	}
	return string(raw)
}

// mergeSpecsJSON 合并目录规格中的模型列表，保留其余字段与已改配置。
func mergeSpecsJSON(existing string, seed []map[string]any) string {
	spec := map[string]any{}
	if strings.TrimSpace(existing) != "" {
		_ = json.Unmarshal([]byte(existing), &spec)
	}
	var cur []map[string]any
	if list, ok := spec["models"].([]any); ok {
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				cur = append(cur, m)
			}
		}
	}
	merged := mergeModelsJSON(mustJSON(cur), seed)
	var out []any
	_ = json.Unmarshal([]byte(merged), &out)
	spec["models"] = out
	raw, err := json.Marshal(spec)
	if err != nil {
		return existing
	}
	return string(raw)
}

// mergeCapsJSON 合并能力列表，保持存量顺序并追加新能力。
func mergeCapsJSON(existing string, seed []string) string {
	var cur []string
	if strings.TrimSpace(existing) != "" {
		_ = json.Unmarshal([]byte(existing), &cur)
	}
	seen := make(map[string]bool, len(cur))
	for _, c := range cur {
		seen[c] = true
	}
	for _, c := range seed {
		if !seen[c] {
			cur = append(cur, c)
			seen[c] = true
		}
	}
	raw, err := json.Marshal(cur)
	if err != nil {
		return existing
	}
	return string(raw)
}

func mustJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func (m *Module) Permissions() []core.Permission {
	return []core.Permission{
		{Code: "platform:ai:catalog:view", Name: "AI 厂商目录", Module: "ai", Type: "menu"},
		{Code: "platform:ai:catalog:save", Name: "维护 AI 厂商目录", Module: "ai", Type: "button"},
		{Code: "platform:ai:provider:list", Name: "平台厂商实例", Module: "ai", Type: "menu"},
		{Code: "platform:ai:provider:save", Name: "保存平台厂商", Module: "ai", Type: "button"},
		{Code: "platform:ai:logs:view", Name: "站点 AI 请求日志", Module: "ai", Type: "menu"},

		{Code: "admin:ai:access:view", Name: "AI 接入配置", Module: "ai", Type: "menu"},
		{Code: "admin:ai:provider:list", Name: "租户厂商列表", Module: "ai", Type: "menu"},
		{Code: "admin:ai:provider:save", Name: "保存租户厂商密钥", Module: "ai", Type: "button"},
		{Code: "admin:ai:prompt:view", Name: "提示词与审核", Module: "ai", Type: "menu"},
		{Code: "admin:ai:prompt:manage", Name: "维护提示词与审核", Module: "ai", Type: "button"},
		{Code: "admin:ai:assets:view", Name: "AI 资产列表", Module: "ai", Type: "menu"},
		{Code: "admin:ai:assets:manage", Name: "删除 AI 资产", Module: "ai", Type: "button"},
		{Code: "admin:ai:logs:view", Name: "AI 日志记录", Module: "ai", Type: "menu"},
	}
}

func (m *Module) Menus() []core.Menu {
	return []core.Menu{
		{
			Key:        "platform-ai-providers",
			Parent:     "platform-group-settings",
			Title:      "AI厂商配置",
			Path:       "/ai/providers",
			Component:  "platform/ai/provider/index",
			Permission: "platform:ai:provider:list",
			Audience:   core.AudiencePlatform,
			Sort:       2,
		},
		{
			Key:        "platform-ai-logs",
			Parent:     "platform-tenant",
			Title:      "AI日志",
			Path:       "/ai/logs",
			Component:  "platform/ai/log/index",
			Permission: "platform:ai:logs:view",
			Audience:   core.AudiencePlatform,
			Sort:       2,
		},
		{
			Key:        "platform-ai-tasks",
			Parent:     "platform-tenant",
			Title:      "任务记录",
			Path:       "/ai/tasks",
			Component:  "platform/ai/task/index",
			Permission: "platform:ai:logs:view",
			Audience:   core.AudiencePlatform,
			Sort:       3,
		},
		{
			Key:        "admin-ai-access",
			Parent:     "admin-group-site",
			Title:      "模型配置",
			Icon:       "Connection",
			Path:       "/ai/access",
			Component:  "tenant/ai/access/index",
			Permission: "admin:ai:access:view",
			Audience:   core.AudienceAdmin,
			Sort:       40,
		},
		{
			Key:        "admin-ai-prompt",
			Parent:     "admin-group-site",
			Title:      "提示词与审核",
			Icon:       "EditPen",
			Path:       "/ai/prompt",
			Component:  "tenant/ai/prompt/index",
			Permission: "admin:ai:prompt:view",
			Audience:   core.AudienceAdmin,
			Sort:       50,
		},
		{
			Key:        "admin-ai-assets",
			Parent:     "admin-group-users",
			Title:      "资产列表",
			Icon:       "PictureFilled",
			Path:       "/assets",
			Component:  "tenant/asset/index",
			Permission: "admin:ai:assets:view",
			Audience:   core.AudienceAdmin,
			Sort:       20,
		},
		{
			Key:        "admin-ai-logs",
			Parent:     "admin-group-users",
			Title:      "AI日志",
			Icon:       "Tickets",
			Path:       "/ai/logs",
			Component:  "tenant/ai/log/index",
			Permission: "admin:ai:logs:view",
			Audience:   core.AudienceAdmin,
			Sort:       30,
		},
		{
			Key:        "admin-ai-tasks",
			Parent:     "admin-group-users",
			Title:      "任务记录",
			Icon:       "List",
			Path:       "/ai/tasks",
			Component:  "tenant/ai/task/index",
			Permission: "admin:ai:logs:view",
			Audience:   core.AudienceAdmin,
			Sort:       31,
		},
	}
}

func (m *Module) RegisterRoutes(r *core.RouteRegistrar) {
	h := m.handler

	r.Add(core.AudiencePlatform, http.MethodGet, "/ai/catalog", h.PlatformCatalog, core.Perm("platform:ai:catalog:view"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/ai/catalog", h.CreatePlatformCatalog, core.Perm("platform:ai:catalog:save"))
	r.Add(core.AudiencePlatform, http.MethodPut, "/ai/catalog/:providerKey", h.UpdatePlatformCatalog, core.Perm("platform:ai:catalog:save"))
	r.Add(core.AudiencePlatform, http.MethodDelete, "/ai/catalog/:providerKey", h.DeletePlatformCatalog, core.Perm("platform:ai:catalog:save"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/ai/providers", h.PlatformProviders, core.Perm("platform:ai:provider:list"))
	r.Add(core.AudiencePlatform, http.MethodPost, "/ai/providers", h.SavePlatformProvider, core.Perm("platform:ai:provider:save"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/ai/usage-logs", h.PlatformUsageLogs, core.Perm("platform:ai:logs:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/ai/logs", h.PlatformLogs, core.Perm("platform:ai:logs:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/ai/tasks", h.PlatformTasks, core.Perm("platform:ai:logs:view"))
	r.Add(core.AudiencePlatform, http.MethodGet, "/ai/tasks/:id", h.PlatformTaskDetail, core.Perm("platform:ai:logs:view"))

	r.Add(core.AudienceAdmin, http.MethodGet, "/ai/access", h.TenantAccess, core.Perm("admin:ai:access:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/ai/providers", h.TenantProviders, core.Perm("admin:ai:provider:list"))
	r.Add(core.AudienceAdmin, http.MethodPut, "/ai/providers", h.SaveTenantProvider, core.Perm("admin:ai:provider:save"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/ai/prompts", h.ListPrompts, core.Perm("admin:ai:prompt:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/ai/prompts", h.SavePrompt, core.Perm("admin:ai:prompt:manage"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/ai/prompts/:id", h.DeletePrompt, core.Perm("admin:ai:prompt:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/ai/moderation-rules", h.ListModerationRules, core.Perm("admin:ai:prompt:view"))
	r.Add(core.AudienceAdmin, http.MethodPost, "/ai/moderation-rules", h.SaveModerationRule, core.Perm("admin:ai:prompt:manage"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/ai/moderation-rules/:id", h.DeleteModerationRule, core.Perm("admin:ai:prompt:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/ai/assets", h.ListAssets, core.Perm("admin:ai:assets:view"))
	r.Add(core.AudienceAdmin, http.MethodDelete, "/ai/assets/:id", h.DeleteAsset, core.Perm("admin:ai:assets:manage"))
	r.Add(core.AudienceAdmin, http.MethodPatch, "/ai/assets/:id/public", h.SetAssetPublic, core.Perm("admin:ai:assets:manage"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/ai/usage-logs", h.ListUsageLogs, core.Perm("admin:ai:logs:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/ai/tasks", h.ListTasks, core.Perm("admin:ai:logs:view"))
	r.Add(core.AudienceAdmin, http.MethodGet, "/ai/usage-logs/stats", h.UsageLogStats, core.Perm("admin:ai:logs:view"))

	// 通用 AI 网关：任意已登录主体（站点成员 / C 端用户），租户上下文由中间件解析。
	r.Add(core.AudienceAny, http.MethodGet, "/ai/catalog", h.Catalog)
	r.Add(core.AudienceAny, http.MethodPost, "/ai/chat/completions", h.ChatCompletions)
	r.Add(core.AudienceAny, http.MethodPost, "/ai/images/generations", h.GenerateImage)
	r.Add(core.AudienceAny, http.MethodPost, "/ai/audio/generations", h.GenerateAudio)
	r.Add(core.AudienceAny, http.MethodPost, "/ai/audio/speech/stream", h.StreamSpeech)
	r.Add(core.AudienceAny, http.MethodPost, "/ai/digital-human/realtime/sessions", h.CreateRealtimeAvatarSession)
	r.Add(core.AudienceAny, http.MethodGet, "/ai/digital-human/realtime/sessions/:id/events", h.StreamRealtimeAvatarEvents)
	r.Add(core.AudienceAny, http.MethodPost, "/ai/digital-human/realtime/sessions/:id/utterances", h.SubmitRealtimeAvatarUtterance)
	r.Add(core.AudienceAny, http.MethodPost, "/ai/digital-human/realtime/sessions/:id/interrupt", h.InterruptRealtimeAvatarSession)
	r.Add(core.AudienceAny, http.MethodDelete, "/ai/digital-human/realtime/sessions/:id", h.CloseRealtimeAvatarSession)
	r.Add(core.AudienceAny, http.MethodGet, "/ai/tasks/:id", h.GetTask)
	r.Add(core.AudienceAny, http.MethodPost, "/ai/tasks/:id/cancel", h.CancelTask)

	// 站点前台：C 端创作接口，数据按 C 端用户隔离。
	r.Add(core.AudienceClient, http.MethodGet, "/ai/catalog", h.ClientCatalog)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/chat/completions", h.ChatCompletions)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/images/generations", h.GenerateImage)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/videos/generations", h.CreateVideoTask)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/digital-human/generations", h.CreateDigitalHumanTask)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/audio/speech/stream", h.StreamSpeech)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/digital-human/realtime/sessions", h.CreateRealtimeAvatarSession)
	r.Add(core.AudienceClient, http.MethodGet, "/ai/digital-human/realtime/sessions/:id/events", h.StreamRealtimeAvatarEvents)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/digital-human/realtime/sessions/:id/utterances", h.SubmitRealtimeAvatarUtterance)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/digital-human/realtime/sessions/:id/interrupt", h.InterruptRealtimeAvatarSession)
	r.Add(core.AudienceClient, http.MethodDelete, "/ai/digital-human/realtime/sessions/:id", h.CloseRealtimeAvatarSession)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/audio/speech", h.GenerateSpeech)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/audio/speech/preview", h.PreviewSpeech)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/audio/transcriptions", h.Transcribe)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/music/generations", h.GenerateMusic)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/embeddings", h.Embeddings)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/rerank", h.Rerank)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/moderations", h.Moderations)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/audio/generations", h.GenerateAudio)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/voices/clone", h.CloneVoice)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/voices/design", h.DesignVoice)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/auto", h.AutoCreate)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/auto/stream", h.AutoStream)
	r.Add(core.AudienceClient, http.MethodGet, "/ai/tasks", h.ListTasks)
	r.Add(core.AudienceClient, http.MethodGet, "/ai/tasks/:id", h.GetTask)
	r.Add(core.AudienceClient, http.MethodPost, "/ai/tasks/:id/cancel", h.CancelTask)
	r.Add(core.AudienceClient, http.MethodGet, "/site/works", h.PublicWorks, core.Public())
	r.Add(core.AudienceClient, http.MethodPost, "/site/translate", h.TranslateSiteTexts, core.Public())
	r.Add(core.AudienceClient, http.MethodGet, "/ai/assets", h.ListAssets)
	// 资产详情：详情页只带 id 跳转，本人资产或公开作品都能查看，未登录只看公开作品。
	r.Add(core.AudienceClient, http.MethodGet, "/ai/assets/:id", h.ClientAsset, core.Public(), core.Optional())
	r.Add(core.AudienceClient, http.MethodDelete, "/ai/assets/:id", h.DeleteClientAsset)
	r.Add(core.AudienceClient, http.MethodGet, "/ai/conversations", h.ListConversations)
	r.Add(core.AudienceClient, http.MethodGet, "/ai/conversations/:id/messages", h.ListMessages)
	r.Add(core.AudienceClient, http.MethodDelete, "/ai/conversations/:id", h.DeleteConversation)
}

func (m *Module) Start(ctx context.Context) error {
	if m.queue != nil {
		m.queue.Handle(TaskTypeImage, func(ctx context.Context, payload json.RawMessage) error {
			var p struct {
				TaskID string `json:"taskId"`
			}
			if err := json.Unmarshal(payload, &p); err != nil {
				return err
			}
			m.svc.executeImage(ctx, p.TaskID)
			return nil
		})
		m.queue.Handle(TaskTypeVideo, func(ctx context.Context, payload json.RawMessage) error {
			var p struct {
				TaskID string `json:"taskId"`
			}
			if err := json.Unmarshal(payload, &p); err != nil {
				return err
			}
			m.svc.executeVideo(ctx, p.TaskID)
			return nil
		})
		m.queue.Handle(TaskTypeDigitalHuman, func(ctx context.Context, payload json.RawMessage) error {
			var p struct {
				TaskID string `json:"taskId"`
			}
			if err := json.Unmarshal(payload, &p); err != nil {
				return err
			}
			m.svc.executeDigitalHuman(ctx, p.TaskID)
			return nil
		})
	}
	// 周期巡检：进程重启/异常导致中断的任务自动收敛，避免一直停留在排队或执行中。
	go m.svc.runTaskJanitor(ctx)
	return nil
}
