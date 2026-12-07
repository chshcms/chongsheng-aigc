package bootstrap_test

import (
	"net/http"
	"testing"

	"github.com/chongsheng-aigc/server/internal/bootstrap"
	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

type fakeModule struct {
	core.BaseModule
	name   string
	perms  []core.Permission
	routes []fakeRoute
}

type fakeRoute struct {
	audience core.Audience
	method   string
	path     string
}

func (m *fakeModule) Name() string { return m.name }

func (m *fakeModule) Permissions() []core.Permission { return m.perms }

func (m *fakeModule) RegisterRoutes(r *core.RouteRegistrar) {
	for _, route := range m.routes {
		r.Add(route.audience, route.method, route.path, func(*gin.Context) {})
	}
}

func TestRegistryValidate(t *testing.T) {
	m1 := &fakeModule{
		name:   "a",
		perms:  []core.Permission{{Code: "a:read"}},
		routes: []fakeRoute{{core.AudienceAdmin, http.MethodGet, "/items"}},
	}
	m2 := &fakeModule{name: "b"}
	if err := bootstrap.NewRegistry(m1, m2).Validate(); err != nil {
		t.Fatalf("valid registry rejected: %v", err)
	}

	if err := bootstrap.NewRegistry(m1, &fakeModule{name: "a"}).Validate(); err == nil {
		t.Fatal("duplicate module name accepted")
	}

	dupPerm := &fakeModule{name: "c", perms: []core.Permission{{Code: "a:read"}}}
	if err := bootstrap.NewRegistry(m1, dupPerm).Validate(); err == nil {
		t.Fatal("duplicate permission accepted")
	}

	dupRoute := &fakeModule{name: "d", routes: []fakeRoute{{core.AudienceAdmin, http.MethodGet, "/items"}}}
	if err := bootstrap.NewRegistry(m1, dupRoute).Validate(); err == nil {
		t.Fatal("duplicate route accepted")
	}
}

func TestRegistryRejectsEmptyHandler(t *testing.T) {
	if err := bootstrap.NewRegistry(&emptyHandlerModule{}).Validate(); err == nil {
		t.Fatal("expected empty handler error")
	}
}

type emptyHandlerModule struct{ core.BaseModule }

func (emptyHandlerModule) Name() string { return "empty" }

func (emptyHandlerModule) RegisterRoutes(r *core.RouteRegistrar) {
	r.Add(core.AudienceAdmin, http.MethodGet, "/x", nil)
}
