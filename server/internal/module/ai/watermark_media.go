package ai

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// aigcMetadata 隐式标识元数据，字段依据 GB 45438-2025
// 《网络安全技术 人工智能生成合成内容标识方法》：
// Label（标识）、ContentProducer（制作方）、ProduceID（制作编号）、
// ContentPropagator（传播方）、PropagateID（传播编号）以及两个预留字段。
type aigcMetadata struct {
	Label             string `json:"Label"`
	ContentProducer   string `json:"ContentProducer"`
	ProduceID         string `json:"ProduceID"`
	ReservedCode1     string `json:"ReservedCode1"`
	ContentPropagator string `json:"ContentPropagator"`
	PropagateID       string `json:"PropagateID"`
	ReservedCode2     string `json:"ReservedCode2"`
}

// buildAIGCPayload 构造国标隐式标识 JSON，assetID 为内容唯一编号。
func buildAIGCPayload(decision watermarkDecision, assetID string) string {
	producer := strings.TrimSpace(decision.siteName)
	if producer == "" {
		producer = "ChongshengAIGC"
	}
	meta := aigcMetadata{
		Label:             "AIGC",
		ContentProducer:   producer,
		ProduceID:         assetID,
		ContentPropagator: producer,
		PropagateID:       assetID,
	}
	raw, _ := json.Marshal(meta)
	return string(raw)
}

var mediaSetup struct {
	ffmpeg  string
	ffprobe string
}

// SetMediaTools 注入配置中的 ffmpeg / ffprobe 路径（留空表示从系统 PATH 查找）。
func (s *Service) SetMediaTools(ffmpegPath, ffprobePath string) {
	mediaSetup.ffmpeg = strings.TrimSpace(ffmpegPath)
	mediaSetup.ffprobe = strings.TrimSpace(ffprobePath)
}

// resolveTool 优先使用配置路径，其次从 PATH 查找同名命令。
func resolveTool(configured, name string) string {
	if configured != "" {
		if _, err := os.Stat(configured); err == nil {
			return configured
		}
		if path, err := exec.LookPath(configured); err == nil {
			return path
		}
		return ""
	}
	path, _ := exec.LookPath(name)
	return path
}

func resolveFFmpeg() string {
	return resolveTool(mediaSetup.ffmpeg, "ffmpeg")
}

func resolveFFprobe() string {
	return resolveTool(mediaSetup.ffprobe, "ffprobe")
}

// probeDuration 用 ffprobe 读取媒体时长（秒），用于音频尾部提示音定位。
func probeDuration(ffprobe, path string) (float64, error) {
	out, err := exec.Command(ffprobe, "-v", "error", "-show_entries", "format=duration",
		"-of", "default=nw=1:nk=1", path).Output()
	if err != nil {
		return 0, err
	}
	var seconds float64
	if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%f", &seconds); err != nil {
		return 0, err
	}
	return seconds, nil
}

// existingFontPath 返回水印字体文件，供 ffmpeg drawtext 使用。
func existingFontPath() string {
	return resolveWatermarkFontFile()
}

// applyComplianceWatermark 按媒体类型写入显式水印与国标隐式标识。
// image 使用纯 Go 处理；video/audio 依赖系统 ffmpeg（缺失时保留原文件）。
func (s *Service) applyComplianceWatermark(ctx context.Context, decision watermarkDecision, assetID, mediaKind string, data []byte, mime, ext string) ([]byte, string, string) {
	if len(data) == 0 || (!decision.showExplicit && !decision.implicit) {
		return data, mime, ext
	}
	payload := buildAIGCPayload(decision, assetID)
	switch mediaKind {
	case "image":
		if decision.showExplicit {
			if marked, markedMime, err := applyExplicitWatermark(data, mime, decision.text); err == nil {
				data, mime = marked, markedMime
				ext = imageExt(mime)
			}
		}
		if decision.implicit {
			data, mime = embedImageMetadata(data, mime, payload)
		}
		return data, mime, ext
	case "video":
		return s.transcodeVideo(ctx, decision, payload, data, mime, ext)
	case "audio":
		return s.transcodeAudio(ctx, decision, payload, data, mime, ext)
	}
	return data, mime, ext
}

// transcodeVideo 为视频叠加显式文字水印（全程右下角）并写入隐式标识元数据。
func (s *Service) transcodeVideo(ctx context.Context, decision watermarkDecision, payload string, data []byte, mime, ext string) ([]byte, string, string) {
	ff := resolveFFmpeg()
	if ff == "" {
		return data, mime, ext
	}
	if ext == "" {
		ext = "mp4"
	}
	dir, err := os.MkdirTemp("", "cs-wm-*")
	if err != nil {
		return data, mime, ext
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in."+ext)
	out := filepath.Join(dir, "out."+ext)
	if err := os.WriteFile(in, data, 0o644); err != nil {
		return data, mime, ext
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", in}
	if decision.showExplicit {
		// 圆角底衬无法用 drawtext 的 box 画出，先生成水印 PNG 再叠加；
		// 缺少 ffprobe 或读取不到宽高时退回 drawtext（直角底衬）。
		if labelPath, ok := writeVideoWatermarkLabel(dir, in, decision.text); ok {
			args = append(args, "-i", labelPath,
				"-filter_complex", "[0:v][1:v]overlay=W-w-28:H-h-28[v]", "-map", "[v]", "-map", "0:a?")
		} else {
			args = append(args, "-vf", drawTextFilter(decision.text))
		}
	}
	if ext == "webm" {
		args = append(args, "-c:v", "libvpx-vp9", "-b:v", "0", "-crf", "32", "-c:a", "libopus")
	} else {
		// MP4 默认丢弃自定义元数据键，需 use_metadata_tags 才能保留 AIGC 标识。
		args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart+use_metadata_tags")
	}
	if decision.implicit {
		args = append(args, "-metadata", "AIGC="+payload)
	}
	args = append(args, out)
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := exec.CommandContext(runCtx, ff, args...).Run(); err != nil {
		return data, mime, ext
	}
	marked, err := os.ReadFile(out)
	if err != nil {
		return data, mime, ext
	}
	// 有 ffprobe 时校验转码结果可解析，避免把损坏文件返回给用户。
	if probe := resolveFFprobe(); probe != "" {
		if _, err := probeDuration(probe, out); err != nil {
			return data, mime, ext
		}
	}
	return marked, mime, ext
}

// transcodeAudio 为音频尾部叠加提示音（音频节奏标识）并写入隐式标识元数据。
func (s *Service) transcodeAudio(ctx context.Context, decision watermarkDecision, payload string, data []byte, mime, ext string) ([]byte, string, string) {
	ff := resolveFFmpeg()
	if ff == "" {
		return data, mime, ext
	}
	if ext == "" {
		ext = "mp3"
	}
	dir, err := os.MkdirTemp("", "cs-wm-*")
	if err != nil {
		return data, mime, ext
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "in."+ext)
	if err := os.WriteFile(in, data, 0o644); err != nil {
		return data, mime, ext
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-i", in}
	if decision.showExplicit {
		// 880Hz 提示音（音频节奏标识）叠加在音频尾部，保持原始时长。
		const beepSeconds = 0.4
		delayMs := -1
		if probe := resolveFFprobe(); probe != "" {
			if dur, err := probeDuration(probe, in); err == nil && dur > 0 {
				delay := (dur - beepSeconds) * 1000
				if delay < 0 {
					delay = 0
				}
				delayMs = int(delay)
			}
		}
		if delayMs >= 0 {
			args = append(args, "-f", "lavfi", "-i", "sine=frequency=880:duration=0.4")
			filter := fmt.Sprintf("[1:a]volume=0.3,adelay=%d:all=1[beep];[0:a][beep]amix=inputs=2:duration=first:dropout_transition=0:normalize=0[a]", delayMs)
			args = append(args, "-filter_complex", filter, "-map", "[a]")
		} else {
			// 无法读取原音频时长时，退化为在结尾拼接提示音（时长增加 0.4 秒）。
			args = append(args, "-f", "lavfi", "-i", "sine=frequency=880:duration=0.4")
			args = append(args, "-filter_complex", "[1:a]volume=0.3[beep];[0:a][beep]concat=n=2:v=0:a=1[a]", "-map", "[a]")
		}
	} else {
		args = append(args, "-map", "0:a")
	}
	// wav 的 RIFF INFO 仅支持固定字段，自定义 AIGC 键会被丢弃，
	// 因此把标识写入 comment 字段；aac 无元数据能力，改用 m4a 容器承载。
	switch ext {
	case "wav":
		args = append(args, "-c:a", "pcm_s16le")
	case "ogg":
		args = append(args, "-c:a", "libvorbis")
	case "aac":
		ext = "m4a"
		mime = "audio/mp4"
		args = append(args, "-c:a", "aac", "-b:a", "128k", "-movflags", "+use_metadata_tags")
	case "flac":
		args = append(args, "-c:a", "flac")
	default:
		args = append(args, "-c:a", "libmp3lame", "-b:a", "128k")
	}
	if decision.implicit {
		key := "AIGC="
		if ext == "wav" {
			key = "comment=AIGC="
		}
		args = append(args, "-metadata", key+payload)
	}
	out := filepath.Join(dir, "out."+ext)
	args = append(args, out)
	runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := exec.CommandContext(runCtx, ff, args...).Run(); err != nil {
		return data, mime, ext
	}
	marked, err := os.ReadFile(out)
	if err != nil {
		return data, mime, ext
	}
	return marked, mime, ext
}

// drawTextFilter 构造 ffmpeg drawtext：右下角、字号不小于画面短边 5%、全程显示。
// 仅在无法生成圆角水印图时兜底，底衬为直角。
func drawTextFilter(text string) string {
	escaped := strings.ReplaceAll(text, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `'`, `\'`)
	escaped = strings.ReplaceAll(escaped, `:`, `\:`)
	escaped = strings.ReplaceAll(escaped, `%`, `\%`)
	parts := []string{
		"text='" + escaped + "'",
		"x=w-tw-28",
		"y=h-th-28",
		"fontsize=min(w\\,h)*0.05",
		"fontcolor=white",
		"box=1",
		"boxcolor=black@0.35",
		"boxborderw=10",
	}
	if font := existingFontPath(); font != "" {
		parts = append(parts, "fontfile='"+strings.ReplaceAll(filepath.ToSlash(font), ":", `\:`)+"'")
	}
	return "drawtext=" + strings.Join(parts, ":")
}

// writeVideoWatermarkLabel 生成与视频画面尺寸匹配的圆角水印 PNG，供 ffmpeg 叠加。
func writeVideoWatermarkLabel(dir, videoPath, text string) (string, bool) {
	probe := resolveFFprobe()
	if probe == "" {
		return "", false
	}
	width, height, err := probeVideoSize(probe, videoPath)
	if err != nil {
		return "", false
	}
	// 与 drawtext 兜底保持一致：字号取画面短边 5%，并限制上下限。
	short := float64(width)
	if float64(height) < short {
		short = float64(height)
	}
	size := short * 0.05
	if size < 13 {
		size = 13
	}
	if size > 48 {
		size = 48
	}
	data, err := watermarkLabelPNG(text, size)
	if err != nil {
		return "", false
	}
	path := filepath.Join(dir, "label.png")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", false
	}
	return path, true
}

// probeVideoSize 读取视频首路视频流的宽高。
func probeVideoSize(ffprobe, path string) (int, int, error) {
	runCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(runCtx, ffprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height", "-of", "csv=p=0", path).Output()
	if err != nil {
		return 0, 0, err
	}
	parts := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(parts) < 2 {
		return 0, 0, fmt.Errorf("invalid video size")
	}
	width, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || width <= 0 || height <= 0 {
		return 0, 0, fmt.Errorf("invalid video size")
	}
	return width, height, nil
}

// embedImageMetadata 把隐式标识写入图片文件元数据（JPEG XMP / PNG iTXt）。
func embedImageMetadata(data []byte, mime, payload string) ([]byte, string) {
	switch {
	case strings.Contains(mime, "jpeg"), strings.Contains(mime, "jpg"):
		return embedJPEGXMP(data, payload), mime
	case strings.Contains(mime, "png"):
		return embedPNGiTXt(data, payload), mime
	}
	return data, mime
}

// embedJPEGXMP 在 SOI 后插入 XMP APP1 段，写入 dc:description 与 Label。
func embedJPEGXMP(data []byte, payload string) []byte {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return data
	}
	header := []byte("http://ns.adobe.com/xap/1.0/\x00")
	xmp := buildXMPPacket(payload)
	size := len(header) + len(xmp) + 2
	if size > 0xFFFF {
		return data
	}
	segment := make([]byte, 0, size+2)
	segment = append(segment, 0xFF, 0xE1, byte(size>>8), byte(size))
	segment = append(segment, header...)
	segment = append(segment, xmp...)
	out := make([]byte, 0, len(data)+len(segment))
	out = append(out, data[:2]...)
	out = append(out, segment...)
	out = append(out, data[2:]...)
	return out
}

func buildXMPPacket(payload string) []byte {
	escaped := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(payload)
	xmp := `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>` +
		`<x:xmpmeta xmlns:x="adobe:ns:meta/">` +
		`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		`<rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:xmp="http://ns.adobe.com/xap/1.0/">` +
		`<dc:description><rdf:Alt><rdf:li xml:lang="x-default">` + escaped + `</rdf:li></rdf:Alt></dc:description>` +
		`<xmp:Label>AIGC</xmp:Label>` +
		`</rdf:Description></rdf:RDF></x:xmpmeta>` +
		`<?xpacket end="w"?>`
	return []byte(xmp)
}

// embedPNGiTXt 在 IHDR 后插入 iTXt 块，关键字固定为 AIGC。
func embedPNGiTXt(data []byte, payload string) []byte {
	signature := []byte("\x89PNG\r\n\x1a\n")
	if len(data) < 33 || !bytes.HasPrefix(data, signature) {
		return data
	}
	// 跳过签名(8) + IHDR 长度(4) + 类型(4) + 数据(13) + CRC(4)。
	insertAt := 8 + 4 + 4 + 13 + 4
	if insertAt > len(data) {
		return data
	}
	chunk := pngITXtChunk("AIGC", payload)
	out := make([]byte, 0, len(data)+len(chunk))
	out = append(out, data[:insertAt]...)
	out = append(out, chunk...)
	out = append(out, data[insertAt:]...)
	return out
}

func pngITXtChunk(keyword, text string) []byte {
	var body bytes.Buffer
	body.WriteString(keyword)
	body.WriteByte(0)
	body.Write([]byte{0, 0}) // 压缩标志、压缩方法
	body.WriteByte(0)        // 语言标签结束
	body.WriteByte(0)        // 翻译关键字结束
	body.WriteString(text)

	chunkType := []byte("iTXt")
	var chunk bytes.Buffer
	length := make([]byte, 4)
	binary.BigEndian.PutUint32(length, uint32(body.Len()))
	chunk.Write(length)
	chunk.Write(chunkType)
	chunk.Write(body.Bytes())
	crc := crc32.NewIEEE()
	crc.Write(chunkType)
	crc.Write(body.Bytes())
	sum := make([]byte, 4)
	binary.BigEndian.PutUint32(sum, crc.Sum32())
	chunk.Write(sum)
	return chunk.Bytes()
}

// complianceMeta 数据库资产元数据：隐式水印开启时附带国标 AIGC 字段。
func complianceMeta(base map[string]any, decision watermarkDecision, assetID string) string {
	if decision.implicit {
		base["aigc"] = json.RawMessage(buildAIGCPayload(decision, assetID))
	}
	raw, err := json.Marshal(base)
	if err != nil {
		return ""
	}
	return string(raw)
}
