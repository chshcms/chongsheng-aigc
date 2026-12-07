package iam

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

var roleCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// RoleBrief 角色简要信息。
type RoleBrief struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// MemberView 成员视图（关联账号、部门与角色）。
type MemberView struct {
	ID        string      `json:"id"`
	AccountID string      `json:"accountId"`
	Phone     string      `json:"phone"`
	Email     string      `json:"email"`
	Nickname  string      `json:"nickname"`
	Avatar    string      `json:"avatar"`
	DeptID    string      `json:"deptId"`
	DeptName  string      `json:"deptName"`
	Status    string      `json:"status"`
	Roles     []RoleBrief `json:"roles"`
	CreatedAt time.Time   `json:"createdAt"`
}

// MemberQuery 成员列表筛选。
type MemberQuery struct {
	core.PageQuery
	Keyword string
	DeptID  string
	Status  string
}

func (s *Service) tenantContext(ctx context.Context) (*core.TenantContext, error) {
	tc := core.TenantFrom(ctx)
	if tc == nil || tc.ID == "" {
		return nil, core.TenantRequired()
	}
	return tc, nil
}

func (s *Service) auditActor(ctx context.Context) (string, string) {
	auth := core.AuthFrom(ctx)
	if auth == nil {
		return "", ""
	}
	return string(auth.SubjectType), auth.SubjectID
}

// ListMembers 成员分页列表，按调用者数据权限过滤。
func (s *Service) ListMembers(ctx context.Context, q MemberQuery, auth *core.AuthContext) ([]MemberView, int64, error) {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	db := s.scoped(ctx).Model(&Member{})

	scope, deptID, err := s.callerScope(ctx, auth)
	if err != nil {
		return nil, 0, err
	}
	switch scope {
	case "SELF":
		db = db.Where("id = ?", auth.SubjectID)
	case "DEPT":
		if deptID == "" {
			db = db.Where("1 = 0")
		} else {
			db = db.Where("dept_id = ?", deptID)
		}
	case "DEPT_AND_CHILD":
		ids, err := s.deptSubtree(ctx, deptID)
		if err != nil {
			return nil, 0, err
		}
		if len(ids) == 0 {
			db = db.Where("1 = 0")
		} else {
			db = db.Where("dept_id IN ?", ids)
		}
	}
	if q.Status != "" {
		db = db.Where("status = ?", q.Status)
	}
	if q.DeptID != "" {
		db = db.Where("dept_id = ?", q.DeptID)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		var accountIDs []string
		_ = s.scoped(ctx).Model(&Account{}).Where("phone LIKE ? OR email LIKE ?", like, like).Pluck("id", &accountIDs).Error
		if len(accountIDs) > 0 {
			db = db.Where("nickname LIKE ? OR account_id IN ?", like, accountIDs)
		} else {
			db = db.Where("nickname LIKE ?", like)
		}
	}

	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var members []Member
	if err := db.Order("created_at DESC").Offset(q.Offset()).Limit(q.PageSize).Find(&members).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	views, err := s.attachMemberDetails(ctx, tc.ID, members)
	if err != nil {
		return nil, 0, err
	}
	return views, total, nil
}

func (s *Service) attachMemberDetails(ctx context.Context, tenantID string, members []Member) ([]MemberView, error) {
	if len(members) == 0 {
		return []MemberView{}, nil
	}
	db := s.scoped(ctx)
	accountIDs := make([]string, 0, len(members))
	memberIDs := make([]string, 0, len(members))
	deptIDs := make([]string, 0, len(members))
	for _, m := range members {
		accountIDs = append(accountIDs, m.AccountID)
		memberIDs = append(memberIDs, m.ID)
		if m.DeptID != "" {
			deptIDs = append(deptIDs, m.DeptID)
		}
	}

	accounts := make(map[string]Account)
	var accountRows []Account
	if err := db.Where("id IN ?", accountIDs).Find(&accountRows).Error; err != nil {
		return nil, core.Internal(err)
	}
	for _, a := range accountRows {
		accounts[a.ID] = a
	}

	depts := make(map[string]string)
	if len(deptIDs) > 0 {
		var deptRows []Dept
		if err := db.Where("id IN ?", deptIDs).Find(&deptRows).Error; err != nil {
			return nil, core.Internal(err)
		}
		for _, d := range deptRows {
			depts[d.ID] = d.Name
		}
	}

	roleMap := make(map[string][]RoleBrief)
	var rels []MemberRole
	if err := db.Where("member_id IN ?", memberIDs).Find(&rels).Error; err != nil {
		return nil, core.Internal(err)
	}
	if len(rels) > 0 {
		roleIDs := make([]string, 0, len(rels))
		for _, rel := range rels {
			roleIDs = append(roleIDs, rel.RoleID)
		}
		var roles []Role
		if err := db.Where("id IN ?", roleIDs).Find(&roles).Error; err != nil {
			return nil, core.Internal(err)
		}
		roleByID := make(map[string]Role, len(roles))
		for _, r := range roles {
			roleByID[r.ID] = r
		}
		for _, rel := range rels {
			if r, ok := roleByID[rel.RoleID]; ok {
				roleMap[rel.MemberID] = append(roleMap[rel.MemberID], RoleBrief{ID: r.ID, Code: r.Code, Name: r.Name})
			}
		}
	}

	out := make([]MemberView, 0, len(members))
	for _, m := range members {
		account := accounts[m.AccountID]
		view := MemberView{
			ID: m.ID, AccountID: m.AccountID, Nickname: m.Nickname, Avatar: m.Avatar,
			DeptID: m.DeptID, DeptName: depts[m.DeptID], Status: m.Status,
			Roles: roleMap[m.ID], CreatedAt: m.CreatedAt,
			Phone: account.Phone, Email: account.Email,
		}
		if view.Roles == nil {
			view.Roles = []RoleBrief{}
		}
		out = append(out, view)
	}
	return out, nil
}

// callerScope 计算调用者的数据权限范围（取最高优先级角色）。
func (s *Service) callerScope(ctx context.Context, auth *core.AuthContext) (string, string, error) {
	roles, _, _ := s.loadMemberRoles(ctx, auth.SubjectID)
	best := "SELF"
	rank := map[string]int{"SELF": 1, "DEPT": 2, "DEPT_AND_CHILD": 3, "ALL": 4}
	for _, r := range roles {
		if rank[r.DataScope] > rank[best] {
			best = r.DataScope
		}
	}
	var member Member
	deptID := ""
	if err := s.scoped(ctx).Where("id = ?", auth.SubjectID).First(&member).Error; err == nil {
		deptID = member.DeptID
	}
	return best, deptID, nil
}

func (s *Service) deptSubtree(ctx context.Context, deptID string) ([]string, error) {
	if deptID == "" {
		return nil, nil
	}
	var depts []Dept
	if err := s.scoped(ctx).Find(&depts).Error; err != nil {
		return nil, core.Internal(err)
	}
	ids := []string{deptID}
	for _, d := range depts {
		for _, id := range ids {
			if strings.Contains(d.Path, "/"+id+"/") {
				ids = append(ids, d.ID)
				break
			}
		}
	}
	return ids, nil
}

// CreateMemberInput 新增成员入参。
type CreateMemberInput struct {
	Phone    string
	Email    string
	Nickname string
	Password string
	DeptID   string
	RoleIDs  []string
}

// CreateMember 创建/复用全局账号并加入当前租户。
func (s *Service) CreateMember(ctx context.Context, in CreateMemberInput) (*MemberView, error) {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return nil, err
	}
	phone := strings.TrimSpace(in.Phone)
	email := strings.TrimSpace(in.Email)
	nickname := strings.TrimSpace(in.Nickname)
	if phone == "" && email == "" {
		return nil, core.BadRequest("手机号与邮箱至少填写一项")
	}
	if nickname == "" {
		return nil, core.BadRequest("成员名称不能为空")
	}
	if len(in.Password) < 6 {
		return nil, core.BadRequest("初始密码至少 6 位")
	}
	if err := s.validateDept(ctx, in.DeptID); err != nil {
		return nil, err
	}
	for _, roleID := range in.RoleIDs {
		if err := s.validateRole(ctx, roleID); err != nil {
			return nil, err
		}
	}

	db := s.scoped(ctx)
	var account Account
	accountQuery := db.Model(&Account{})
	switch {
	case phone != "" && email != "":
		accountQuery = accountQuery.Where("phone = ? OR email = ?", phone, email)
	case phone != "":
		accountQuery = accountQuery.Where("phone = ?", phone)
	default:
		accountQuery = accountQuery.Where("email = ?", email)
	}
	err = accountQuery.First(&account).Error
	now := time.Now().UTC()
	if err == gorm.ErrRecordNotFound {
		hash, err := HashPassword(in.Password)
		if err != nil {
			return nil, core.Internal(err)
		}
		account = Account{
			ID: core.NewID(), Phone: phone, Email: email, PasswordHash: hash,
			Nickname: nickname, Status: "active", CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(&account).Error; err != nil {
			return nil, core.Internal(err)
		}
	} else if err != nil {
		return nil, core.Internal(err)
	}

	var exists int64
	if err := db.Model(&Member{}).Where("account_id = ?", account.ID).Count(&exists).Error; err != nil {
		return nil, core.Internal(err)
	}
	if exists > 0 {
		return nil, core.Conflict("该账号已是当前租户成员")
	}

	member := Member{
		ID: core.NewID(), AccountID: account.ID, Nickname: nickname,
		DeptID: in.DeptID, Status: "active", CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&member).Error; err != nil {
		return nil, core.Internal(err)
	}
	if err := s.replaceMemberRoles(ctx, member.ID, in.RoleIDs); err != nil {
		return nil, err
	}
	s.BumpPermissions(ctx, tc.ID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "member.create", "member:"+member.ID)

	views, err := s.attachMemberDetails(ctx, tc.ID, []Member{member})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// UpdateMemberInput 更新成员入参。
type UpdateMemberInput struct {
	Nickname string
	Avatar   string
	DeptID   string
	Status   string
}

// UpdateMember 更新成员资料/状态。
func (s *Service) UpdateMember(ctx context.Context, memberID string, in UpdateMemberInput) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	if err := s.validateDept(ctx, in.DeptID); err != nil {
		return err
	}
	if in.Status != "" && in.Status != "active" && in.Status != "disabled" {
		return core.BadRequest("状态非法")
	}
	updates := map[string]any{"updated_at": time.Now().UTC()}
	if in.Nickname != "" {
		updates["nickname"] = in.Nickname
	}
	if in.Avatar != "" {
		updates["avatar"] = in.Avatar
	}
	if in.DeptID != "" {
		updates["dept_id"] = in.DeptID
	}
	if in.Status != "" {
		updates["status"] = in.Status
	}
	res := s.scoped(ctx).Model(&Member{}).Where("id = ?", memberID).Updates(updates)
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("成员不存在")
	}
	if in.Status == "disabled" {
		s.sessions.RevokeSubject(ctx, core.SubjectMember, memberID)
	}
	s.BumpPermissions(ctx, tc.ID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "member.update", "member:"+memberID)
	return nil
}

// SetMemberRoles 覆盖成员角色。
func (s *Service) SetMemberRoles(ctx context.Context, memberID string, roleIDs []string) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	if err := s.ensureMember(ctx, memberID); err != nil {
		return err
	}
	for _, roleID := range roleIDs {
		if err := s.validateRole(ctx, roleID); err != nil {
			return err
		}
	}
	if err := s.replaceMemberRoles(ctx, memberID, roleIDs); err != nil {
		return err
	}
	s.BumpPermissions(ctx, tc.ID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "member.set_roles", "member:"+memberID)
	return nil
}

func (s *Service) replaceMemberRoles(ctx context.Context, memberID string, roleIDs []string) error {
	db := s.scoped(ctx)
	if err := db.Where("member_id = ?", memberID).Delete(&MemberRole{}).Error; err != nil {
		return core.Internal(err)
	}
	for _, roleID := range roleIDs {
		if roleID == "" {
			continue
		}
		if err := db.Create(&MemberRole{MemberID: memberID, RoleID: roleID}).Error; err != nil {
			return core.Internal(err)
		}
	}
	return nil
}

// ResetMemberPassword 重置成员密码并踢下线。
func (s *Service) ResetMemberPassword(ctx context.Context, memberID, password string) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	if len(password) < 6 {
		return core.BadRequest("密码至少 6 位")
	}
	var member Member
	if err := s.scoped(ctx).Where("id = ?", memberID).First(&member).Error; err != nil {
		return core.NotFound("成员不存在")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return core.Internal(err)
	}
	if err := s.scoped(ctx).Model(&Account{}).Where("id = ?", member.AccountID).Update("password_hash", hash).Error; err != nil {
		return core.Internal(err)
	}
	s.sessions.RevokeSubject(ctx, core.SubjectMember, memberID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "member.reset_password", "member:"+memberID)
	return nil
}

// ChangeOwnPassword 管理员修改自己的登录密码，成功后吊销现有会话。
func (s *Service) ChangeOwnPassword(ctx context.Context, memberID, oldPassword, newPassword string) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	if len(newPassword) < 6 || len(newPassword) > 64 {
		return core.BadRequest("新密码长度需为 6-64 位")
	}
	var member Member
	if err := s.scoped(ctx).Where("id = ?", memberID).First(&member).Error; err != nil {
		return core.NotFound("成员不存在")
	}
	var account Account
	if err := s.scoped(ctx).Where("id = ?", member.AccountID).First(&account).Error; err != nil {
		return core.NotFound("账号不存在")
	}
	if !VerifyPassword(account.PasswordHash, oldPassword) {
		return core.BadRequest("原密码不正确")
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return core.Internal(err)
	}
	if err := s.scoped(ctx).Model(&Account{}).Where("id = ?", account.ID).Update("password_hash", hash).Error; err != nil {
		return core.Internal(err)
	}
	s.sessions.RevokeSubject(ctx, core.SubjectMember, member.ID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "auth.change_password", "member:"+member.ID)
	return nil
}

// ChangePlatformPassword 平台管理员修改自己的登录密码，成功后吊销现有会话。
func (s *Service) ChangePlatformPassword(ctx context.Context, userID, oldPassword, newPassword string) error {
	if len(newPassword) < 6 || len(newPassword) > 64 {
		return core.BadRequest("新密码长度需为 6-64 位")
	}
	ctx = core.WithPlatform(ctx)
	var user PlatformUser
	if err := s.db.WithContext(ctx).Where("id = ?", userID).First(&user).Error; err != nil {
		return core.NotFound("账号不存在")
	}
	if !VerifyPassword(user.PasswordHash, oldPassword) {
		return core.BadRequest("原密码不正确")
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return core.Internal(err)
	}
	if err := s.db.WithContext(ctx).Model(&PlatformUser{}).Where("id = ?", user.ID).
		Update("password_hash", hash).Error; err != nil {
		return core.Internal(err)
	}
	s.sessions.RevokeSubject(ctx, core.SubjectPlatform, user.ID)
	s.writeAudit(ctx, "", string(core.SubjectPlatform), user.ID, "iam", "auth.change_password", "platform_user:"+user.ID)
	return nil
}

// KickMember 踢下线。
func (s *Service) KickMember(ctx context.Context, memberID string) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	if auth := core.AuthFrom(ctx); auth != nil && auth.SubjectID == memberID {
		return core.BadRequest("不能踢下线自己")
	}
	if err := s.ensureMember(ctx, memberID); err != nil {
		return err
	}
	s.sessions.RevokeSubject(ctx, core.SubjectMember, memberID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "member.kick", "member:"+memberID)
	return nil
}

// DeleteMember 移除成员。
func (s *Service) DeleteMember(ctx context.Context, memberID string) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	if auth := core.AuthFrom(ctx); auth != nil && auth.SubjectID == memberID {
		return core.BadRequest("不能移除自己")
	}
	if err := s.ensureMember(ctx, memberID); err != nil {
		return err
	}
	db := s.scoped(ctx)
	if err := db.Where("member_id = ?", memberID).Delete(&MemberRole{}).Error; err != nil {
		return core.Internal(err)
	}
	if err := db.Delete(&Member{}, "id = ?", memberID).Error; err != nil {
		return core.Internal(err)
	}
	s.sessions.RevokeSubject(ctx, core.SubjectMember, memberID)
	s.BumpPermissions(ctx, tc.ID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "member.delete", "member:"+memberID)
	return nil
}

func (s *Service) ensureMember(ctx context.Context, memberID string) error {
	var count int64
	if err := s.scoped(ctx).Model(&Member{}).Where("id = ?", memberID).Count(&count).Error; err != nil {
		return core.Internal(err)
	}
	if count == 0 {
		return core.NotFound("成员不存在")
	}
	return nil
}

func (s *Service) validateDept(ctx context.Context, deptID string) error {
	if deptID == "" {
		return nil
	}
	var count int64
	if err := s.scoped(ctx).Model(&Dept{}).Where("id = ?", deptID).Count(&count).Error; err != nil {
		return core.Internal(err)
	}
	if count == 0 {
		return core.BadRequest("部门不存在")
	}
	return nil
}

func (s *Service) validateRole(ctx context.Context, roleID string) error {
	if roleID == "" {
		return core.BadRequest("角色不能为空")
	}
	var count int64
	if err := s.scoped(ctx).Model(&Role{}).Where("id = ?", roleID).Count(&count).Error; err != nil {
		return core.Internal(err)
	}
	if count == 0 {
		return core.BadRequest("角色不存在")
	}
	return nil
}

// RoleView 角色视图。
type RoleView struct {
	Role
	MemberCount int64    `json:"memberCount"`
	Permissions []string `json:"permissions"`
}

// ListRoles 角色列表（含成员数与权限码）。
func (s *Service) ListRoles(ctx context.Context) ([]RoleView, error) {
	if _, err := s.tenantContext(ctx); err != nil {
		return nil, err
	}
	db := s.scoped(ctx)
	var roles []Role
	if err := db.Order("builtin DESC, created_at ASC").Find(&roles).Error; err != nil {
		return nil, core.Internal(err)
	}
	roleIDs := make([]string, 0, len(roles))
	for _, r := range roles {
		roleIDs = append(roleIDs, r.ID)
	}
	permMap := make(map[string][]string)
	countMap := make(map[string]int64)
	if len(roleIDs) > 0 {
		var rows []RolePermission
		if err := db.Where("role_id IN ?", roleIDs).Find(&rows).Error; err != nil {
			return nil, core.Internal(err)
		}
		for _, row := range rows {
			permMap[row.RoleID] = append(permMap[row.RoleID], row.PermissionCode)
		}
		var rels []MemberRole
		if err := db.Where("role_id IN ?", roleIDs).Find(&rels).Error; err != nil {
			return nil, core.Internal(err)
		}
		for _, rel := range rels {
			countMap[rel.RoleID]++
		}
	}
	out := make([]RoleView, 0, len(roles))
	for _, r := range roles {
		perms := permMap[r.ID]
		if perms == nil {
			perms = []string{}
		}
		sort.Strings(perms)
		out = append(out, RoleView{Role: r, MemberCount: countMap[r.ID], Permissions: perms})
	}
	return out, nil
}

// CreateRoleInput 创建角色入参。
type CreateRoleInput struct {
	Code        string
	Name        string
	DataScope   string
	Permissions []string
}

// CreateRole 创建自定义角色。
func (s *Service) CreateRole(ctx context.Context, in CreateRoleInput) (*Role, error) {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	if !roleCodePattern.MatchString(code) {
		return nil, core.BadRequest("角色编码需以小写字母开头，仅含小写字母、数字、下划线或中划线")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, core.BadRequest("角色名称不能为空")
	}
	scope, err := normalizeScope(in.DataScope)
	if err != nil {
		return nil, err
	}
	var count int64
	if err := s.scoped(ctx).Model(&Role{}).Where("code = ?", code).Count(&count).Error; err != nil {
		return nil, core.Internal(err)
	}
	if count > 0 {
		return nil, core.Conflict("角色编码已存在")
	}
	now := time.Now().UTC()
	role := &Role{ID: core.NewID(), Code: code, Name: name, DataScope: scope, CreatedAt: now, UpdatedAt: now}
	if err := s.scoped(ctx).Create(role).Error; err != nil {
		return nil, core.Internal(err)
	}
	if err := s.SetRolePermissions(ctx, role.ID, in.Permissions); err != nil {
		return nil, err
	}
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "role.create", "role:"+role.ID)
	return role, nil
}

// UpdateRoleInput 更新角色入参。
type UpdateRoleInput struct {
	Name      string
	DataScope string
}

// UpdateRole 更新角色名称与数据权限范围。
func (s *Service) UpdateRole(ctx context.Context, roleID string, in UpdateRoleInput) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	updates := map[string]any{"updated_at": time.Now().UTC()}
	if in.Name != "" {
		updates["name"] = in.Name
	}
	if in.DataScope != "" {
		scope, err := normalizeScope(in.DataScope)
		if err != nil {
			return err
		}
		updates["data_scope"] = scope
	}
	res := s.scoped(ctx).Model(&Role{}).Where("id = ?", roleID).Updates(updates)
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("角色不存在")
	}
	s.BumpPermissions(ctx, tc.ID)
	return nil
}

// DeleteRole 删除自定义角色。
func (s *Service) DeleteRole(ctx context.Context, roleID string) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	var role Role
	if err := s.scoped(ctx).Where("id = ?", roleID).First(&role).Error; err != nil {
		return core.NotFound("角色不存在")
	}
	if role.Builtin {
		return core.Forbidden("内置角色不可删除")
	}
	var used int64
	if err := s.scoped(ctx).Model(&MemberRole{}).Where("role_id = ?", roleID).Count(&used).Error; err != nil {
		return core.Internal(err)
	}
	if used > 0 {
		return core.Conflict("角色仍被成员使用，请先解除绑定")
	}
	db := s.scoped(ctx)
	if err := db.Where("role_id = ?", roleID).Delete(&RolePermission{}).Error; err != nil {
		return core.Internal(err)
	}
	if err := db.Delete(&Role{}, "id = ?", roleID).Error; err != nil {
		return core.Internal(err)
	}
	s.BumpPermissions(ctx, tc.ID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "role.delete", "role:"+roleID)
	return nil
}

// SetRolePermissions 覆盖角色权限码。
func (s *Service) SetRolePermissions(ctx context.Context, roleID string, codes []string) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	if err := s.validateRole(ctx, roleID); err != nil {
		return err
	}
	unique := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		if code != "" {
			unique[code] = struct{}{}
		}
	}
	db := s.scoped(ctx)
	if err := db.Where("role_id = ?", roleID).Delete(&RolePermission{}).Error; err != nil {
		return core.Internal(err)
	}
	for code := range unique {
		if err := db.Create(&RolePermission{RoleID: roleID, PermissionCode: code}).Error; err != nil {
			return core.Internal(err)
		}
	}
	s.BumpPermissions(ctx, tc.ID)
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "role.set_permissions", "role:"+roleID)
	return nil
}

// ListPermissions 权限目录。
func (s *Service) ListPermissions(ctx context.Context) ([]Permission, error) {
	if _, err := s.tenantContext(ctx); err != nil {
		return nil, err
	}
	var rows []Permission
	if err := s.scoped(ctx).Order("module ASC, code ASC").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return rows, nil
}

func normalizeScope(scope string) (string, error) {
	switch scope {
	case "":
		return "SELF", nil
	case "ALL", "DEPT", "DEPT_AND_CHILD", "SELF":
		return scope, nil
	default:
		return "", core.BadRequest("dataScope 非法")
	}
}

// CreateDeptInput 创建部门入参。
type CreateDeptInput struct {
	ParentID string
	Name     string
	Sort     int
}

// ListDepts 部门列表（扁平，前端可组树）。
func (s *Service) ListDepts(ctx context.Context) ([]Dept, error) {
	if _, err := s.tenantContext(ctx); err != nil {
		return nil, err
	}
	var rows []Dept
	if err := s.scoped(ctx).Order("sort ASC, created_at ASC").Find(&rows).Error; err != nil {
		return nil, core.Internal(err)
	}
	return rows, nil
}

// CreateDept 创建部门。
func (s *Service) CreateDept(ctx context.Context, in CreateDeptInput) (*Dept, error) {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, core.BadRequest("部门名称不能为空")
	}
	path := "/"
	if in.ParentID != "" {
		var parent Dept
		if err := s.scoped(ctx).Where("id = ?", in.ParentID).First(&parent).Error; err != nil {
			return nil, core.BadRequest("上级部门不存在")
		}
		path = parent.Path
	}
	id := core.NewID()
	dept := &Dept{ID: id, ParentID: in.ParentID, Name: name, Path: path + id + "/", Sort: in.Sort, CreatedAt: time.Now().UTC()}
	if err := s.scoped(ctx).Create(dept).Error; err != nil {
		return nil, core.Internal(err)
	}
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "dept.create", "dept:"+dept.ID)
	return dept, nil
}

// UpdateDeptInput 更新部门入参。
type UpdateDeptInput struct {
	Name string
	Sort *int
}

// UpdateDept 更新部门名称/排序。
func (s *Service) UpdateDept(ctx context.Context, deptID string, in UpdateDeptInput) error {
	if _, err := s.tenantContext(ctx); err != nil {
		return err
	}
	updates := map[string]any{}
	if in.Name != "" {
		updates["name"] = in.Name
	}
	if in.Sort != nil {
		updates["sort"] = *in.Sort
	}
	if len(updates) == 0 {
		return nil
	}
	res := s.scoped(ctx).Model(&Dept{}).Where("id = ?", deptID).Updates(updates)
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("部门不存在")
	}
	return nil
}

// DeleteDept 删除部门（存在子部门或成员时拒绝）。
func (s *Service) DeleteDept(ctx context.Context, deptID string) error {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return err
	}
	var children int64
	if err := s.scoped(ctx).Model(&Dept{}).Where("parent_id = ?", deptID).Count(&children).Error; err != nil {
		return core.Internal(err)
	}
	if children > 0 {
		return core.Conflict("存在子部门，无法删除")
	}
	var members int64
	if err := s.scoped(ctx).Model(&Member{}).Where("dept_id = ?", deptID).Count(&members).Error; err != nil {
		return core.Internal(err)
	}
	if members > 0 {
		return core.Conflict("部门下仍有成员，无法删除")
	}
	res := s.scoped(ctx).Delete(&Dept{}, "id = ?", deptID)
	if res.Error != nil {
		return core.Internal(res.Error)
	}
	if res.RowsAffected == 0 {
		return core.NotFound("部门不存在")
	}
	actorType, actorID := s.auditActor(ctx)
	s.writeAudit(ctx, tc.ID, actorType, actorID, "iam", "dept.delete", "dept:"+deptID)
	return nil
}

// AuditQuery 审计日志筛选。
type AuditQuery struct {
	core.PageQuery
	Module  string
	Action  string
	Result  string
	Keyword string
}

// ListAuditLogs 租户审计日志。
func (s *Service) ListAuditLogs(ctx context.Context, q AuditQuery) ([]AuditLog, int64, error) {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	db := s.scoped(ctx).Model(&AuditLog{}).Where("tenant_id = ?", tc.ID)
	if q.Module != "" {
		db = db.Where("module = ?", q.Module)
	}
	if q.Action != "" {
		db = db.Where("action = ?", q.Action)
	}
	if q.Result != "" {
		db = db.Where("result = ?", q.Result)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		db = db.Where("object LIKE ? OR actor_id LIKE ?", like, like)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []AuditLog
	if err := db.Order("created_at DESC").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}

// ListLoginLogs 租户登录日志。
func (s *Service) ListLoginLogs(ctx context.Context, q core.PageQuery) ([]LoginLog, int64, error) {
	tc, err := s.tenantContext(ctx)
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	db := s.scoped(ctx).Model(&LoginLog{}).Where("tenant_id = ?", tc.ID)
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	var rows []LoginLog
	if err := db.Order("created_at DESC").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error; err != nil {
		return nil, 0, core.Internal(err)
	}
	return rows, total, nil
}
