package bootstrap

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	stddraw "image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	thumbDefaultWidth = 480
	thumbMinWidth     = 64
	thumbMaxWidth     = 1280
	// 超过 6400 万像素的原图直接回退原图，避免解码瞬间占用过多内存。
	thumbMaxPixels = 64_000_000
	thumbMaxImage  = 64 << 20
	thumbMaxVideo  = 512 << 20
	// 同时处理的缩略图数量上限，避免多页列表同时请求时把 CPU 与内存打满。
	thumbConcurrency = 3
)

// thumbSlots 限制图片缩放与视频抽帧的并发数。
var thumbSlots = make(chan struct{}, thumbConcurrency)

// thumbCall 记录同一个缩略图键的进行中请求，避免重复生成。
type thumbCall struct {
	done chan struct{}
	data []byte
	err  error
}

var thumbFlight sync.Map

// serveMediaThumb 媒体缩略图：列表卡片按显示宽度加载小图，避免直接解码原图导致页面卡顿。
// 支持图片缩放与视频抽帧（首帧/指定秒），结果缓存到本地磁盘；生成失败时回退到原媒体地址。
func (c *Container) serveMediaThumb(ctx *gin.Context) {
	raw, uerr := url.PathUnescape(ctx.Param("path"))
	if uerr != nil {
		ctx.Status(http.StatusNotFound)
		return
	}
	path := strings.Trim(strings.TrimSpace(raw), "/")
	if path == "" || hasDotSegment(path) {
		ctx.Status(http.StatusNotFound)
		return
	}
	width := thumbWidth(ctx.Query("w"))
	ext := strings.ToLower(filepath.Ext(path))
	kind := thumbMediaKind(ext)
	if kind == "" {
		redirectMediaOriginal(ctx, path)
		return
	}
	at := 0.0
	if kind == "video" {
		at = thumbSeconds(ctx.Query("t"))
	}
	// 对象路径按 fileId 生成后不再变化，直接用路径 + 尺寸做缓存键即可。
	sum := sha1.Sum([]byte(fmt.Sprintf("%s|%s|%d|%.2f", path, kind, width, at)))
	key := hex.EncodeToString(sum[:])
	cachePath := filepath.Join(c.mediaThumbCacheRoot(), key[:2], key+".jpg")
	if data, err := os.ReadFile(cachePath); err == nil && len(data) > 0 {
		writeMediaThumb(ctx, data)
		return
	}

	call, loaded := thumbFlight.LoadOrStore(key, &thumbCall{done: make(chan struct{})})
	flight := call.(*thumbCall)
	if !loaded {
		data, err := c.generateMediaThumb(ctx.Request.Context(), path, kind, ext, width, at)
		if err == nil && len(data) > 0 {
			c.saveMediaThumb(cachePath, data)
		}
		flight.data, flight.err = data, err
		close(flight.done)
		thumbFlight.Delete(key)
	} else {
		select {
		case <-flight.done:
		case <-ctx.Request.Context().Done():
			return
		}
	}
	if flight.err != nil || len(flight.data) == 0 {
		redirectMediaOriginal(ctx, path)
		return
	}
	writeMediaThumb(ctx, flight.data)
}

func thumbWidth(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n <= 0 {
		return thumbDefaultWidth
	}
	if n < thumbMinWidth {
		return thumbMinWidth
	}
	if n > thumbMaxWidth {
		return thumbMaxWidth
	}
	return n
}

func thumbSeconds(value string) float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return 2
	}
	if n > 60 {
		return 60
	}
	return n
}

func thumbMediaKind(ext string) string {
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif":
		return "image"
	case ".mp4", ".webm", ".mov", ".m4v":
		return "video"
	}
	return ""
}

func (c *Container) mediaThumbCacheRoot() string {
	root := strings.TrimSpace(c.Config.Storage.LocalRoot)
	if root == "" {
		root = "data/storage"
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	// 缩略图缓存放在存储根目录同级，避免混入可匿名访问的 /storage 静态目录。
	return filepath.Join(filepath.Dir(root), "cache", "media-thumbs")
}

func (c *Container) saveMediaThumb(cachePath string, data []byte) {
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		return
	}
	tmp := cachePath + "." + strconv.FormatInt(time.Now().UnixNano(), 36) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, cachePath); err != nil {
		_ = os.Remove(tmp)
	}
}

func writeMediaThumb(ctx *gin.Context, data []byte) {
	ctx.Header("Cache-Control", "public, max-age=604800")
	ctx.Header("X-Content-Type-Options", "nosniff")
	ctx.Data(http.StatusOK, "image/jpeg", data)
}

// redirectMediaOriginal 缩略图生成失败时回退原媒体中转地址，不中断页面展示。
func redirectMediaOriginal(ctx *gin.Context, path string) {
	ctx.Header("Cache-Control", "no-store")
	target := (&url.URL{Path: "/api/media/" + path}).String()
	ctx.Redirect(http.StatusFound, target)
}

func (c *Container) generateMediaThumb(ctx context.Context, path, kind, ext string, width int, at float64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, err := c.Tenant.Service().ResolveStorageForObject(ctx, path)
	if err != nil {
		return nil, err
	}
	st, err := c.StorageManager.ForConfig(cfg)
	if err != nil {
		return nil, err
	}
	select {
	case thumbSlots <- struct{}{}:
		defer func() { <-thumbSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	rc, err := st.Get(ctx, path)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	if kind == "image" {
		return resizeImageThumb(rc, width)
	}
	return c.videoPosterThumb(ctx, rc, ext, width, at)
}

// resizeImageThumb 把图片等比缩放到指定宽度并转成 JPEG，透明区域铺白底。
func resizeImageThumb(r io.Reader, width int) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, thumbMaxImage+1))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw) > thumbMaxImage {
		return nil, errors.New("image too large")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > thumbMaxPixels {
		return nil, errors.New("invalid image size")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, errors.New("empty image")
	}
	tw := width
	if tw > sw {
		tw = sw
	}
	th := int(math.Round(float64(sh) * float64(tw) / float64(sw)))
	if th < 1 {
		th = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	stddraw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, stddraw.Src)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)
	var buf bytes.Buffer
	buf.Grow(tw * th / 4)
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// videoPosterThumb 用 ffmpeg 抽取指定秒的画面作为视频封面；指定秒无画面时回退首帧。
func (c *Container) videoPosterThumb(ctx context.Context, r io.Reader, ext string, width int, at float64) ([]byte, error) {
	ff := c.resolveThumbFFmpeg()
	if ff == "" {
		return nil, errors.New("ffmpeg unavailable")
	}
	dir, err := os.MkdirTemp("", "cs-thumb-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if ext == "" {
		ext = ".mp4"
	}
	in := filepath.Join(dir, "in"+ext)
	out := filepath.Join(dir, "poster.jpg")
	f, err := os.Create(in)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(f, io.LimitReader(r, thumbMaxVideo)); err != nil {
		_ = f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	attempts := []float64{at}
	if at > 0 {
		attempts = append(attempts, 0)
	}
	for _, seek := range attempts {
		_ = os.Remove(out)
		runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		args := []string{"-hide_banner", "-loglevel", "error", "-y"}
		if seek > 0 {
			args = append(args, "-ss", strconv.FormatFloat(seek, 'f', 2, 64))
		}
		args = append(args,
			"-i", in,
			"-frames:v", "1",
			"-vf", fmt.Sprintf("scale=%d:-2", width),
			"-q:v", "5",
			out,
		)
		runErr := exec.CommandContext(runCtx, ff, args...).Run()
		cancel()
		if runErr != nil {
			continue
		}
		if data, rerr := os.ReadFile(out); rerr == nil && len(data) > 0 {
			return data, nil
		}
	}
	return nil, errors.New("video poster failed")
}

func (c *Container) resolveThumbFFmpeg() string {
	configured := strings.TrimSpace(c.Config.Media.FFmpegPath)
	if configured != "" {
		if _, err := os.Stat(configured); err == nil {
			return configured
		}
		if path, err := exec.LookPath(configured); err == nil {
			return path
		}
		return ""
	}
	path, _ := exec.LookPath("ffmpeg")
	return path
}
