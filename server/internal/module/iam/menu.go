package iam

import (
	"sort"
	"sync"

	"github.com/chongsheng-aigc/server/internal/core"
)

// MenuCatalog 聚合所有模块声明的菜单，按受众与权限过滤。
type MenuCatalog struct {
	mu      sync.RWMutex
	modules []core.Module
}

func NewMenuCatalog() *MenuCatalog { return &MenuCatalog{} }

func (c *MenuCatalog) Add(modules ...core.Module) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.modules = append(c.modules, modules...)
}

func (c *MenuCatalog) Menus(audience core.Audience, auth *core.AuthContext) []core.Menu {
	c.mu.RLock()
	modules := append([]core.Module(nil), c.modules...)
	c.mu.RUnlock()

	flat := make([]core.Menu, 0)
	for _, mod := range modules {
		for _, menu := range mod.Menus() {
			if menu.Audience != audience {
				continue
			}
			if filtered, ok := filterMenu(menu, auth); ok {
				flat = append(flat, filtered)
			}
		}
	}

	// 按 Parent 归组为二级导航：父级只作为分组容器，不绑定页面。
	roots := make([]core.Menu, 0, len(flat))
	groupIndex := make(map[string]int, len(flat))
	for _, menu := range flat {
		if menu.Parent != "" {
			continue
		}
		groupIndex[menu.Key] = len(roots)
		roots = append(roots, menu)
	}
	for _, menu := range flat {
		if menu.Parent == "" {
			continue
		}
		if idx, ok := groupIndex[menu.Parent]; ok {
			roots[idx].Children = append(roots[idx].Children, menu)
		}
	}

	out := make([]core.Menu, 0, len(roots))
	for _, menu := range roots {
		// 分组在没有可见子项时整体隐藏。
		if menu.Component == "" && menu.Permission == "" && len(menu.Children) == 0 {
			continue
		}
		sort.SliceStable(menu.Children, func(i, j int) bool { return menu.Children[i].Sort < menu.Children[j].Sort })
		out = append(out, menu)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Sort < out[j].Sort })
	return out
}

func filterMenu(menu core.Menu, auth *core.AuthContext) (core.Menu, bool) {
	if menu.Permission != "" && !auth.HasPermission(menu.Permission) {
		return core.Menu{}, false
	}
	children := make([]core.Menu, 0, len(menu.Children))
	for _, child := range menu.Children {
		if filtered, ok := filterMenu(child, auth); ok {
			children = append(children, filtered)
		}
	}
	menu.Children = children
	return menu, true
}
