package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/chongsheng-aigc/server/internal/core"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
)

// watermarkSetting 站点水印配置，JSON 结构与 tenant.WatermarkConfig 保持一致。
// 布尔开关使用指针：未配置（nil）时按合规默认值开启。
type watermarkSetting struct {
	ExplicitEnabled *bool  `json:"explicitEnabled"`
	ExplicitText    string `json:"explicitText"`
	ImplicitEnabled *bool  `json:"implicitEnabled"`
	MemberShow      *bool  `json:"memberShow"`
	CloseScope      string `json:"closeScope"`
}

type siteWatermarkConfig struct {
	Watermark watermarkSetting `json:"watermark"`
}

// watermarkDecision 单次生成的用水印决策。
type watermarkDecision struct {
	showExplicit bool
	implicit     bool
	text         string
	siteName     string
}

// watermarkFor 读取租户水印配置，并结合可关闭范围与用户偏好决定是否打显式水印。
// 规则：closeScope=member 时非会员强制显示；closeScope=all 时所有用户可关闭。
func (s *Service) watermarkFor(ctx context.Context, task GenerationTask) watermarkDecision {
	tc := core.TenantFrom(ctx)
	if tc == nil {
		return watermarkDecision{}
	}
	var row struct {
		Name          string
		SiteConfigRaw string
	}
	if err := s.conn(core.WithPlatform(ctx)).Table("tenant").
		Select("name, COALESCE(site_config_json, '') AS site_config_raw").
		Where("id = ?", tc.ID).Scan(&row).Error; err != nil {
		return watermarkDecision{}
	}
	var cfg siteWatermarkConfig
	if row.SiteConfigRaw != "" {
		_ = json.Unmarshal([]byte(row.SiteConfigRaw), &cfg)
	}
	// 默认开启隐式标识与显示水印，只有站点显式关闭时才不添加（GB 45438-2025 合规要求）。
	implicit := true
	if cfg.Watermark.ImplicitEnabled != nil {
		implicit = *cfg.Watermark.ImplicitEnabled
	}
	decision := watermarkDecision{implicit: implicit, siteName: row.Name}
	explicit := true
	if cfg.Watermark.ExplicitEnabled != nil {
		explicit = *cfg.Watermark.ExplicitEnabled
	}
	if !explicit {
		return decision
	}
	text := strings.TrimSpace(cfg.Watermark.ExplicitText)
	if text == "" {
		text = "AI生成"
	}
	text = strings.ReplaceAll(text, "{site}", row.Name)
	text = strings.ReplaceAll(text, "{date}", nowUTC().Format("2006-01-02"))
	decision.text = text
	// 非 C 端用户（后台/管理员）生成的图片一律显示水印。
	if task.UserType != "end_user" || task.UserID == "" {
		decision.showExplicit = true
		return decision
	}
	member := s.isClientMember(ctx, tc.ID, task.UserID)
	// closeScope 决定哪些用户可关闭显示水印：all 所有用户，member 仅会员。
	if cfg.Watermark.CloseScope != "all" && !member {
		decision.showExplicit = true
		return decision
	}
	show := true
	if cfg.Watermark.MemberShow != nil {
		show = *cfg.Watermark.MemberShow
	}
	if member && !show {
		return decision
	}
	var pref struct {
		WatermarkDisabled bool
	}
	if err := s.conn(core.WithPlatform(ctx)).Table("end_user").
		Select("watermark_disabled").
		Where("tenant_id = ? AND id = ?", tc.ID, task.UserID).Scan(&pref).Error; err == nil && pref.WatermarkDisabled {
		return decision
	}
	decision.showExplicit = true
	return decision
}

// isClientMember 当前 C 端用户是否有生效中的会员订阅。
func (s *Service) isClientMember(ctx context.Context, tenantID, userID string) bool {
	var count int64
	err := s.conn(core.WithPlatform(ctx)).Table("billing_client_subscription").
		Where("tenant_id = ? AND user_type = ? AND user_id = ? AND status = ?", tenantID, "end_user", userID, "active").
		Where("expire_at IS NULL OR expire_at > ?", nowUTC()).
		Count(&count).Error
	return err == nil && count > 0
}

var (
	watermarkFontOnce sync.Once
	watermarkFont     *opentype.Font
)

// watermarkFontConfigured 站点配置的水印字体路径，由 SetWatermarkFont 注入。
var watermarkFontConfigured string

// SetWatermarkFont 配置水印使用的中文字体文件路径；留空时使用内置字体或系统字体。
func (s *Service) SetWatermarkFont(path string) {
	watermarkFontConfigured = strings.TrimSpace(path)
}

// watermarkFontPaths 常见系统中文字体，缺失时回退基础 ASCII 字体。
var watermarkFontPaths = []string{
	`C:\Windows\Fonts\msyh.ttc`,
	`C:\Windows\Fonts\msyh.ttf`,
	`C:\Windows\Fonts\simhei.ttf`,
	"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
	"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
	"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
	"/System/Library/Fonts/PingFang.ttc",
}

// bundledWatermarkFont 仓库内置的默认中文字体（文泉驿微米黑，Apache 2.0）。
const bundledWatermarkFont = "watermark.ttf"

var (
	fontFileOnce      sync.Once
	watermarkFontFile string
)

// resolveWatermarkFontFile 按优先级解析字体文件：配置路径 → 内置字体 → 系统字体。
func resolveWatermarkFontFile() string {
	fontFileOnce.Do(func() {
		candidates := make([]string, 0, len(watermarkFontPaths)+6)
		if watermarkFontConfigured != "" {
			candidates = append(candidates, watermarkFontConfigured)
		}
		bundled := filepath.Join("assets", "fonts", bundledWatermarkFont)
		candidates = append(candidates, bundled, filepath.Join("..", "assets", "fonts", bundledWatermarkFont))
		if exe, err := os.Executable(); err == nil {
			candidates = append(candidates, filepath.Join(filepath.Dir(exe), "assets", "fonts", bundledWatermarkFont))
		}
		candidates = append(candidates, watermarkFontPaths...)
		for _, path := range candidates {
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				watermarkFontFile = path
				return
			}
		}
	})
	return watermarkFontFile
}

func loadWatermarkFont() *opentype.Font {
	watermarkFontOnce.Do(func() {
		path := resolveWatermarkFontFile()
		if path == "" {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		if strings.HasSuffix(strings.ToLower(path), ".ttc") {
			coll, err := opentype.ParseCollection(data)
			if err != nil || coll.NumFonts() == 0 {
				return
			}
			if f, err := coll.Font(0); err == nil {
				watermarkFont = f
			}
			return
		}
		if f, err := opentype.Parse(data); err == nil {
			watermarkFont = f
		}
	})
	return watermarkFont
}

// applyExplicitWatermark 在图片右下角绘制半透明文字水印，返回处理后的图片与 MIME。
func applyExplicitWatermark(data []byte, mime, text string) ([]byte, string, error) {
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, mime, err
	}
	bounds := img.Bounds()
	if bounds.Dx() < 120 || bounds.Dy() < 120 {
		return data, mime, nil
	}
	dst := image.NewRGBA(bounds)
	draw.Draw(dst, bounds, img, bounds.Min, draw.Src)

	// 字号按画面短边的 3% 计算并限制上下限：大图上不抢眼，小图上也不会糊成一块。
	short := float64(bounds.Dx())
	if float64(bounds.Dy()) < short {
		short = float64(bounds.Dy())
	}
	size := short * 0.03
	if size < 10 {
		size = 10
	}
	if size > 26 {
		size = 26
	}
	face, label := watermarkFace(text, size)
	boxW, boxH, _, _, _ := watermarkLabelMetrics(face, label, size)
	// 右下角留白按字号等比缩放，避免贴着画面边缘。
	margin := int(short * 0.02)
	if margin < 8 {
		margin = 8
	}
	x := bounds.Max.X - boxW - margin
	if x < margin {
		x = margin
	}
	y := bounds.Max.Y - boxH - margin
	if y < margin {
		y = margin
	}
	drawWatermarkLabel(dst, x, y, face, label, size)

	var buf bytes.Buffer
	switch format {
	case "jpeg":
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 90}); err != nil {
			return data, mime, err
		}
		return buf.Bytes(), "image/jpeg", nil
	default:
		if err := png.Encode(&buf, dst); err != nil {
			return data, mime, err
		}
		return buf.Bytes(), "image/png", nil
	}
}

// watermarkLabelMetrics 计算水印标签的底衬尺寸与内边距。
func watermarkLabelMetrics(face font.Face, label string, size float64) (boxW, boxH, padX, padY, ascent int) {
	measure := &font.Drawer{Face: face}
	width := measure.MeasureString(label).Ceil()
	metrics := face.Metrics()
	ascent, descent := metrics.Ascent.Ceil(), metrics.Descent.Ceil()
	padX = int(size * 0.5)
	if padX < 6 {
		padX = 6
	}
	padY = int(size * 0.25)
	if padY < 3 {
		padY = 3
	}
	return width + padX*2, ascent + descent + padY*2, padX, padY, ascent
}

// drawWatermarkLabel 在 (x, y) 处绘制圆角半透明底衬与纯白文字。
func drawWatermarkLabel(dst *image.RGBA, x, y int, face font.Face, label string, size float64) {
	boxW, boxH, padX, padY, ascent := watermarkLabelMetrics(face, label, size)
	radius := int(size * 0.5)
	if radius < 4 {
		radius = 4
	}
	mask := roundedRectMask(boxW, boxH, radius)
	draw.DrawMask(dst, image.Rect(x, y, x+boxW, y+boxH),
		image.NewUniform(color.RGBA{A: 100}), image.Point{}, mask, image.Point{}, draw.Over)
	drawer := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255}),
		Face: face,
		Dot:  fixed.P(x+padX, y+padY+ascent),
	}
	drawer.DrawString(label)
}

// roundedRectMask 生成圆角矩形蒙版，用于给水印底衬切圆角。
func roundedRectMask(w, h, radius int) *image.Alpha {
	if radius > w/2 {
		radius = w / 2
	}
	if radius > h/2 {
		radius = h / 2
	}
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	if radius <= 0 {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				mask.SetAlpha(x, y, color.Alpha{A: 255})
			}
		}
		return mask
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if insideRoundedRect(x, y, w, h, radius) {
				mask.SetAlpha(x, y, color.Alpha{A: 255})
			}
		}
	}
	return mask
}

// insideRoundedRect 判断像素是否落在圆角矩形内：四角按圆心距离裁剪，中间区域直接命中。
func insideRoundedRect(x, y, w, h, radius int) bool {
	if x >= radius && x < w-radius {
		return true
	}
	if y >= radius && y < h-radius {
		return true
	}
	cx, cy := radius, radius
	if x >= w-radius {
		cx = w - radius
	}
	if y >= h-radius {
		cy = h - radius
	}
	dx, dy := float64(x-cx)+0.5, float64(y-cy)+0.5
	return dx*dx+dy*dy <= float64(radius*radius)
}

// watermarkLabelPNG 生成视频叠加用的水印图片（圆角底衬 + 纯白文字）。
func watermarkLabelPNG(text string, size float64) ([]byte, error) {
	face, label := watermarkFace(text, size)
	boxW, boxH, _, _, _ := watermarkLabelMetrics(face, label, size)
	img := image.NewRGBA(image.Rect(0, 0, boxW, boxH))
	drawWatermarkLabel(img, 0, 0, face, label, size)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// watermarkFace 优先使用系统中文字体，缺失时回退基础 ASCII 字体（中文水印改用英文标识）。
func watermarkFace(text string, size float64) (font.Face, string) {
	if f := loadWatermarkFont(); f != nil {
		if face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull}); err == nil {
			return face, text
		}
	}
	label := text
	if !isASCII(label) {
		label = "AI GENERATED"
	}
	return basicfont.Face7x13, label
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}
