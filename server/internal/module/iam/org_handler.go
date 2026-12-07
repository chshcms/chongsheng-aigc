package iam

import (
	"strings"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/gin-gonic/gin"
)

func (h *Handler) ListMembers(c *gin.Context) {
	var req struct {
		Page     int    `form:"page"`
		PageSize int    `form:"pageSize"`
		Keyword  string `form:"keyword"`
		DeptID   string `form:"deptId"`
		Status   string `form:"status"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := MemberQuery{
		PageQuery: core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		Keyword:   req.Keyword,
		DeptID:    req.DeptID,
		Status:    req.Status,
	}
	list, total, err := h.svc.ListMembers(c.Request.Context(), q, core.AuthFrom(c.Request.Context()))
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

func (h *Handler) CreateMember(c *gin.Context) {
	var req struct {
		Phone    string   `json:"phone"`
		Email    string   `json:"email"`
		Nickname string   `json:"nickname" binding:"required"`
		Password string   `json:"password" binding:"required,min=6,max=64"`
		DeptID   string   `json:"deptId"`
		RoleIDs  []string `json:"roleIds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误: "+err.Error()))
		return
	}
	member, err := h.svc.CreateMember(c.Request.Context(), CreateMemberInput{
		Phone: req.Phone, Email: req.Email, Nickname: req.Nickname,
		Password: req.Password, DeptID: req.DeptID, RoleIDs: req.RoleIDs,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, member)
}

func (h *Handler) UpdateMember(c *gin.Context) {
	var req struct {
		Nickname string `json:"nickname"`
		Avatar   string `json:"avatar"`
		DeptID   string `json:"deptId"`
		Status   string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	err := h.svc.UpdateMember(c.Request.Context(), c.Param("id"), UpdateMemberInput{
		Nickname: req.Nickname, Avatar: req.Avatar, DeptID: req.DeptID, Status: req.Status,
	})
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) SetMemberRoles(c *gin.Context) {
	var req struct {
		RoleIDs []string `json:"roleIds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	if err := h.svc.SetMemberRoles(c.Request.Context(), c.Param("id"), req.RoleIDs); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) ResetMemberPassword(c *gin.Context) {
	var req struct {
		Password string `json:"password" binding:"required,min=6,max=64"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("密码至少 6 位"))
		return
	}
	if err := h.svc.ResetMemberPassword(c.Request.Context(), c.Param("id"), req.Password); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) KickMember(c *gin.Context) {
	if err := h.svc.KickMember(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) DeleteMember(c *gin.Context) {
	if err := h.svc.DeleteMember(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) ListRoles(c *gin.Context) {
	list, err := h.svc.ListRoles(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) CreateRole(c *gin.Context) {
	var req CreateRoleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	role, err := h.svc.CreateRole(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, role)
}

func (h *Handler) UpdateRole(c *gin.Context) {
	var req UpdateRoleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	if err := h.svc.UpdateRole(c.Request.Context(), c.Param("id"), req); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) DeleteRole(c *gin.Context) {
	if err := h.svc.DeleteRole(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) SetRolePermissions(c *gin.Context) {
	var req struct {
		Permissions []string `json:"permissions"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	if err := h.svc.SetRolePermissions(c.Request.Context(), c.Param("id"), req.Permissions); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) ListPermissions(c *gin.Context) {
	list, err := h.svc.ListPermissions(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

// permissionMenuNode 按后台导航分组后的权限节点，供角色配置页展示。
type permissionMenuNode struct {
	Key     string       `json:"key"`
	Group   string       `json:"group"`
	Title   string       `json:"title"`
	Path    string       `json:"path"`
	Code    string       `json:"code"`
	Buttons []Permission `json:"buttons"`
}

type permissionTreeView struct {
	Menus  []permissionMenuNode `json:"menus"`
	Others []Permission         `json:"others"`
}

// PermissionTree 按后台实际导航菜单组织角色可配置的权限。
func (h *Handler) PermissionTree(c *gin.Context) {
	rows, err := h.svc.ListPermissions(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	byCode := make(map[string]Permission, len(rows))
	for _, row := range rows {
		byCode[row.Code] = row
	}
	menus := h.menus.Menus(core.AudienceAdmin, &core.AuthContext{Permissions: map[string]struct{}{"*": {}}})
	used := make(map[string]bool, len(rows))
	indexByCode := make(map[string]int, len(menus))
	nodes := make([]permissionMenuNode, 0, len(menus))
	var walk func(group string, list []core.Menu)
	walk = func(group string, list []core.Menu) {
		for _, menu := range list {
			if menu.Parent == "" && len(menu.Children) > 0 {
				walk(menu.Title, menu.Children)
				continue
			}
			if menu.Permission == "" {
				continue
			}
			if _, ok := byCode[menu.Permission]; !ok {
				continue
			}
			// 多个导航菜单可能共用同一权限码，合并为一项展示。
			if idx, ok := indexByCode[menu.Permission]; ok {
				nodes[idx].Title += " / " + menu.Title
				continue
			}
			used[menu.Permission] = true
			node := permissionMenuNode{
				Key: menu.Key, Group: group, Title: menu.Title, Path: menu.Path, Code: menu.Permission,
				Buttons: make([]Permission, 0),
			}
			prefix := menu.Permission
			if idx := strings.LastIndex(prefix, ":"); idx > 0 {
				prefix = prefix[:idx]
			}
			for _, row := range rows {
				if used[row.Code] || row.Type != "button" {
					continue
				}
				if strings.HasPrefix(row.Code, prefix+":") {
					used[row.Code] = true
					node.Buttons = append(node.Buttons, row)
				}
			}
			nodes = append(nodes, node)
			indexByCode[menu.Permission] = len(nodes) - 1
		}
	}
	walk("", menus)

	others := make([]Permission, 0)
	for _, row := range rows {
		// 平台端权限不属于租户后台角色可配置范围。
		if !strings.HasPrefix(row.Code, "admin:") || used[row.Code] {
			continue
		}
		others = append(others, row)
	}
	core.OK(c, permissionTreeView{Menus: nodes, Others: others})
}

func (h *Handler) ListDepts(c *gin.Context) {
	list, err := h.svc.ListDepts(c.Request.Context())
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, list)
}

func (h *Handler) CreateDept(c *gin.Context) {
	var req CreateDeptInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	dept, err := h.svc.CreateDept(c.Request.Context(), req)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, dept)
}

func (h *Handler) UpdateDept(c *gin.Context) {
	var req UpdateDeptInput
	if err := c.ShouldBindJSON(&req); err != nil {
		core.Fail(c, core.BadRequest("参数错误"))
		return
	}
	if err := h.svc.UpdateDept(c.Request.Context(), c.Param("id"), req); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) DeleteDept(c *gin.Context) {
	if err := h.svc.DeleteDept(c.Request.Context(), c.Param("id")); err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, nil)
}

func (h *Handler) ListAuditLogs(c *gin.Context) {
	var req struct {
		Page     int    `form:"page"`
		PageSize int    `form:"pageSize"`
		Module   string `form:"module"`
		Action   string `form:"action"`
		Result   string `form:"result"`
		Keyword  string `form:"keyword"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := AuditQuery{
		PageQuery: core.PageQuery{Page: req.Page, PageSize: req.PageSize},
		Module:    req.Module, Action: req.Action, Result: req.Result, Keyword: req.Keyword,
	}
	list, total, err := h.svc.ListAuditLogs(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q.PageQuery))
}

func (h *Handler) ListLoginLogs(c *gin.Context) {
	var req struct {
		Page     int `form:"page"`
		PageSize int `form:"pageSize"`
	}
	if err := c.ShouldBindQuery(&req); err != nil {
		core.Fail(c, core.BadRequest("查询参数错误"))
		return
	}
	q := core.PageQuery{Page: req.Page, PageSize: req.PageSize}
	list, total, err := h.svc.ListLoginLogs(c.Request.Context(), q)
	if err != nil {
		core.Fail(c, err)
		return
	}
	core.OK(c, core.NewPageResult(list, total, q))
}
