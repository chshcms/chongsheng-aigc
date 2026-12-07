package bootstrap

import (
	"fmt"
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
)

// Registry 模块注册表，负责启动期强校验与路由汇总。
type Registry struct {
	modules []core.Module
}

func NewRegistry(modules ...core.Module) *Registry {
	return &Registry{modules: modules}
}

func (r *Registry) Modules() []core.Module { return r.modules }

// Permissions 汇总所有模块声明的权限码。
func (r *Registry) Permissions() []core.Permission {
	var out []core.Permission
	for _, mod := range r.modules {
		out = append(out, mod.Permissions()...)
	}
	return out
}

// Menus 汇总所有模块声明的菜单。
func (r *Registry) Menus() []core.Menu {
	var out []core.Menu
	for _, mod := range r.modules {
		out = append(out, mod.Menus()...)
	}
	return out
}

// Validate 校验模块名、路由、权限码、菜单的唯一性。
func (r *Registry) Validate() error {
	nameSet := make(map[string]struct{}, len(r.modules))
	permSet := make(map[string]string)
	menuSet := make(map[string]string)
	routeSet := make(map[string]string)

	for _, mod := range r.modules {
		name := mod.Name()
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("module name is empty")
		}
		if _, ok := nameSet[name]; ok {
			return fmt.Errorf("duplicate module %q", name)
		}
		nameSet[name] = struct{}{}

		for _, p := range mod.Permissions() {
			if p.Code == "" {
				return fmt.Errorf("module %q declares empty permission code", name)
			}
			if owner, ok := permSet[p.Code]; ok {
				return fmt.Errorf("duplicate permission code %q declared by %q and %q", p.Code, owner, name)
			}
			permSet[p.Code] = name
		}

		for _, m := range mod.Menus() {
			key := string(m.Audience) + ":" + m.Key
			if m.Key == "" {
				return fmt.Errorf("module %q declares empty menu key", name)
			}
			if owner, ok := menuSet[key]; ok {
				return fmt.Errorf("duplicate menu %q declared by %q and %q", key, owner, name)
			}
			menuSet[key] = name
		}
	}

	registrar := core.NewRouteRegistrar()
	for _, mod := range r.modules {
		mod.RegisterRoutes(registrar)
	}
	for _, item := range registrar.All() {
		route := item.Route
		if route.Handler == nil {
			return fmt.Errorf("route %s %s registered without handler", route.Method, route.Path)
		}
		if !strings.HasPrefix(route.Path, "/") {
			return fmt.Errorf("route path %q must start with /", route.Path)
		}
		key := string(item.Audience) + " " + route.MethodPath()
		if owner, ok := routeSet[key]; ok {
			return fmt.Errorf("duplicate route %s declared by multiple modules (%s)", key, owner)
		}
		routeSet[key] = route.MethodPath()
	}
	return nil
}

// Registrar 汇总所有模块路由。
func (r *Registry) Registrar() *core.RouteRegistrar {
	registrar := core.NewRouteRegistrar()
	for _, mod := range r.modules {
		mod.RegisterRoutes(registrar)
	}
	return registrar
}
