package decoration

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed seed_assets
var seedAssets embed.FS

// SeedTemplateAssets 将内置模板引用的图片补齐到本地存储目录，已存在则跳过。
// 默认模板以 /storage/ 路径引用资源，而运行时 data 目录不随仓库分发，
// 启动时复制一份，保证新环境部署后模板封面与内嵌图片不缺失。
func SeedTemplateAssets(root string) error {
	if strings.TrimSpace(root) == "" {
		root = "data/storage"
	}
	return fs.WalkDir(seedAssets, "seed_assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, "seed_assets/")
		target := filepath.Join(root, filepath.FromSlash(rel))
		if _, statErr := os.Stat(target); statErr == nil {
			return nil
		}
		data, readErr := seedAssets.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		if mkErr := os.MkdirAll(filepath.Dir(target), 0o755); mkErr != nil {
			return mkErr
		}
		return os.WriteFile(target, data, 0o644)
	})
}
