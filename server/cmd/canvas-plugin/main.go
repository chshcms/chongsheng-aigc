// canvas-plugin: AI 画布独立子进程后端。
// 由主框架 plugin.Host 以 RuntimeProcess 拉起，自动分配端口，
// 前端请求经主框架 /plugins/ai-canvas/proxy/* 反代到这里。
//
// 业务逻辑 handler + sdk 样板启动，总代码量 ~350 行（之前 639 行）。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/chongsheng-aigc/server/internal/plugin/sdk"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ---------- 模型（ext_ 表前缀） ----------

type Canvas struct {
	ID          string `gorm:"primaryKey;size:26"`
	TenantID    string `gorm:"size:26;index"`
	OwnerID     string `gorm:"size:26;index"`
	Title       string `gorm:"size:255"`
	Description string `gorm:"size:500"`
	NodesJSON   string `gorm:"column:nodes_json;type:text"`
	EdgesJSON   string `gorm:"column:edges_json;type:text"`
	Viewport    string `gorm:"type:text"`
	Thumbnail   string `gorm:"size:500"`
	Status      string `gorm:"size:32"`
	Version     int    `gorm:"default:1"`
	AutoSaveAt  time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Canvas) TableName() string { return "ext_ai_canvas" }

type CanvasSnapshot struct {
	ID        string `gorm:"primaryKey;size:26"`
	CanvasID  string `gorm:"size:26;index"`
	Label     string `gorm:"size:255"`
	NodesJSON string `gorm:"column:nodes_json;type:text"`
	EdgesJSON string `gorm:"column:edges_json;type:text"`
	Viewport  string `gorm:"type:text"`
	CreatedBy string `gorm:"size:26"`
	CreatedAt time.Time
}

func (CanvasSnapshot) TableName() string { return "ext_ai_canvas_snapshot" }

type CanvasRun struct {
	ID         string `gorm:"primaryKey;size:26"`
	CanvasID   string `gorm:"size:26;index"`
	OwnerID    string `gorm:"size:26;index"`
	Status     string `gorm:"size:32"`
	Mode       string `gorm:"size:32"`
	StartNode  string `gorm:"column:start_node;size:128"`
	TaskIDs    string `gorm:"column:task_ids;type:text"`
	ErrorMsg   string `gorm:"column:error_msg;type:text"`
	CreatedAt  time.Time
	StartedAt  *time.Time
	FinishedAt *time.Time
}

func (CanvasRun) TableName() string { return "ext_ai_canvas_run" }

// ---------- View / RunResponse ----------

func toView(row Canvas) map[string]any {
	v := map[string]any{
		"id":          row.ID,
		"tenantId":    row.TenantID,
		"ownerId":     row.OwnerID,
		"title":       row.Title,
		"description": row.Description,
		"status":      row.Status,
		"version":     row.Version,
		"thumbnail":   row.Thumbnail,
		"autoSaveAt":  row.AutoSaveAt,
		"createdAt":   row.CreatedAt,
		"updatedAt":   row.UpdatedAt,
	}
	if nodes := sdk.ParseJSONField(row.NodesJSON); nodes != nil {
		v["nodes"] = nodes
	} else {
		v["nodes"] = []map[string]any{}
	}
	if edges := sdk.ParseJSONField(row.EdgesJSON); edges != nil {
		v["edges"] = edges
	} else {
		v["edges"] = []map[string]any{}
	}
	return v
}

type runResponse struct {
	Run             CanvasRun     `json:"run"`
	SortedNodes     []sdk.NodeRef `json:"sortedNodes"`
	ExecutableCount int           `json:"executableCount"`
}

// ---------- Handlers ----------

func listCanvases(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := sdk.RequirePrincipal(c)
		if err != nil {
			sdk.Fail(c, err)
			return
		}
		var rows []Canvas
		if err := sdk.Scope(db, p).Where("owner_id = ?", p.UserID).Order("updated_at desc").Find(&rows).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		// 只返回列表需要的摘要字段，且统一用 camelCase，避免把 GORM 模型字段名直接暴露给前端。
		out := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			out = append(out, map[string]any{
				"id":          row.ID,
				"tenantId":    row.TenantID,
				"ownerId":     row.OwnerID,
				"title":       row.Title,
				"description": row.Description,
				"status":      row.Status,
				"version":     row.Version,
				"thumbnail":   row.Thumbnail,
				"autoSaveAt":  row.AutoSaveAt,
				"createdAt":   row.CreatedAt,
				"updatedAt":   row.UpdatedAt,
			})
		}
		sdk.OK(c, out)
	}
}

func getCanvas(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := sdk.RequirePrincipal(c)
		if err != nil {
			sdk.Fail(c, err)
			return
		}
		var row Canvas
		if err := sdk.OwnerScope(db, p).Where("id = ?", c.Param("id")).First(&row).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		sdk.OK(c, toView(row))
	}
}

func createCanvas(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := sdk.RequirePrincipal(c)
		if err != nil {
			sdk.Fail(c, err)
			return
		}
		var req struct {
			Title       string           `json:"title"`
			Description string           `json:"description"`
			Nodes       []map[string]any `json:"nodes"`
			Edges       []map[string]any `json:"edges"`
		}
		_ = c.ShouldBindJSON(&req)
		now := time.Now()
		row := Canvas{
			ID:          sdk.GenID(),
			TenantID:    p.TenantID,
			OwnerID:     p.UserID,
			Title:       defaultStr(req.Title, "未命名画布"),
			Description: req.Description,
			NodesJSON:   marshalOrEmpty(req.Nodes),
			EdgesJSON:   marshalOrEmpty(req.Edges),
			Status:      "draft",
			Version:     1,
			AutoSaveAt:  now,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := db.Create(&row).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		sdk.OK(c, toView(row))
	}
}

func updateCanvas(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := sdk.RequirePrincipal(c)
		if err != nil {
			sdk.Fail(c, err)
			return
		}
		var row Canvas
		if err := sdk.OwnerScope(db, p).Where("id = ?", c.Param("id")).First(&row).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		var req struct {
			Title       *string          `json:"title"`
			Description *string          `json:"description"`
			Nodes       []map[string]any `json:"nodes"`
			Edges       []map[string]any `json:"edges"`
			Viewport    any              `json:"viewport"`
		}
		_ = c.ShouldBindJSON(&req)
		updates := map[string]any{
			"updated_at":   time.Now(),
			"auto_save_at": time.Now(),
			"version":      row.Version + 1,
		}
		if req.Title != nil {
			if v := defaultStr(*req.Title, ""); v != "" {
				updates["title"] = v
			}
		}
		if req.Description != nil {
			updates["description"] = *req.Description
		}
		if req.Nodes != nil {
			updates["nodes_json"] = marshalOrEmpty(req.Nodes)
		}
		if req.Edges != nil {
			updates["edges_json"] = marshalOrEmpty(req.Edges)
		}
		if req.Viewport != nil {
			if b, err := json.Marshal(req.Viewport); err == nil {
				updates["viewport"] = string(b)
			}
		}
		if err := db.Model(&row).Updates(updates).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		_ = db.First(&row, "id = ?", row.ID).Error
		sdk.OK(c, toView(row))
	}
}

func deleteCanvas(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := sdk.RequirePrincipal(c)
		if err != nil {
			sdk.Fail(c, err)
			return
		}
		var row Canvas
		if err := sdk.OwnerScope(db, p).Where("id = ?", c.Param("id")).First(&row).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		_ = db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Delete(&row).Error; err != nil {
				return err
			}
			_ = tx.Where("canvas_id = ?", row.ID).Delete(&CanvasSnapshot{}).Error
			_ = tx.Where("canvas_id = ?", row.ID).Delete(&CanvasRun{}).Error
			return nil
		})
		sdk.OK(c, gin.H{"ok": true})
	}
}

func createSnapshot(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := sdk.RequirePrincipal(c)
		if err != nil {
			sdk.Fail(c, err)
			return
		}
		var row Canvas
		if err := sdk.OwnerScope(db, p).Where("id = ?", c.Param("id")).First(&row).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		var body struct {
			Label string `json:"label"`
		}
		_ = c.ShouldBindJSON(&body)
		label := body.Label
		if label == "" {
			label = "快照 " + time.Now().Format("2006-01-02 15:04:05")
		}
		snap := CanvasSnapshot{
			ID:        sdk.GenID(),
			CanvasID:  row.ID,
			Label:     label,
			NodesJSON: row.NodesJSON,
			EdgesJSON: row.EdgesJSON,
			Viewport:  row.Viewport,
			CreatedBy: p.UserID,
			CreatedAt: time.Now(),
		}
		if err := db.Create(&snap).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		sdk.OK(c, snap)
	}
}

func listSnapshots(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := sdk.RequirePrincipal(c)
		if err != nil {
			sdk.Fail(c, err)
			return
		}
		var row Canvas
		if err := sdk.OwnerScope(db, p).Where("id = ?", c.Param("id")).First(&row).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		var rows []CanvasSnapshot
		_ = db.Where("canvas_id = ?", row.ID).Order("created_at desc").Find(&rows).Error
		sdk.OK(c, rows)
	}
}

func rollbackCanvas(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := sdk.RequirePrincipal(c)
		if err != nil {
			sdk.Fail(c, err)
			return
		}
		var snap CanvasSnapshot
		if err := db.Where("id = ? AND canvas_id = ?", c.Param("snapshotId"), c.Param("id")).First(&snap).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		var row Canvas
		if err := sdk.OwnerScope(db, p).Where("id = ?", c.Param("id")).First(&row).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		now := time.Now()
		updates := map[string]any{
			"nodes_json":   snap.NodesJSON,
			"edges_json":   snap.EdgesJSON,
			"viewport":     snap.Viewport,
			"version":      row.Version + 1,
			"updated_at":   now,
			"auto_save_at": now,
		}
		if err := db.Model(&row).Updates(updates).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		_ = db.First(&row, "id = ?", row.ID).Error
		sdk.OK(c, toView(row))
	}
}

func runCanvas(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, err := sdk.RequirePrincipal(c)
		if err != nil {
			sdk.Fail(c, err)
			return
		}
		var row Canvas
		if err := sdk.OwnerScope(db, p).Where("id = ?", c.Param("id")).First(&row).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		var req struct {
			StartNodeID string `json:"startNodeId"`
			Mode        string `json:"mode"`
		}
		_ = c.ShouldBindJSON(&req)

		var nodes, edges []map[string]any
		if raw := sdk.ParseJSONField(row.NodesJSON); raw != nil {
			nodes = raw.([]map[string]any)
		}
		if raw := sdk.ParseJSONField(row.EdgesJSON); raw != nil {
			edges = raw.([]map[string]any)
		}

		nodeByID := map[string]map[string]any{}
		for _, n := range nodes {
			if id, ok := n["id"].(string); ok && id != "" {
				nodeByID[id] = n
			}
		}
		sorted := sdk.TopologicalSort(nodes, edges)
		if req.StartNodeID != "" {
			filtered := sorted[:0]
			include := false
			for _, id := range sorted {
				if id == req.StartNodeID {
					include = true
				}
				if include {
					filtered = append(filtered, id)
				}
			}
			sorted = filtered
		}
		if len(sorted) == 0 {
			sdk.Fail(c, errors.New("画布没有可执行节点"))
			return
		}
		refs := make([]sdk.NodeRef, 0, len(sorted))
		for _, id := range sorted {
			n := nodeByID[id]
			if n == nil {
				continue
			}
			nType, _ := n["type"].(string)
			if nType == "" {
				nType = "default"
			}
			label, _ := n["label"].(string)
			if label == "" {
				if pos, ok := n["position"].(map[string]any); ok {
					label = fmt.Sprintf("%s@%v,%v", nType, pos["x"], pos["y"])
				} else {
					label = nType
				}
			}
			var data map[string]any
			if d, ok := n["data"].(map[string]any); ok {
				data = d
			}
			refs = append(refs, sdk.NodeRef{ID: id, Type: nType, Data: data, Label: label})
		}
		now := time.Now()
		run := CanvasRun{
			ID:        sdk.GenID(),
			CanvasID:  row.ID,
			OwnerID:   p.UserID,
			Status:    "running",
			Mode:      req.Mode,
			StartNode: req.StartNodeID,
			TaskIDs:   joinIDs(sorted),
			CreatedAt: now,
			StartedAt: &now,
		}
		if err := db.Create(&run).Error; err != nil {
			sdk.Fail(c, err)
			return
		}
		sdk.OK(c, runResponse{
			Run:             run,
			SortedNodes:     refs,
			ExecutableCount: len(refs),
		})
	}
}

// ---------- main ----------

func main() {
	err := sdk.Run("ai-canvas", func(r *gin.RouterGroup, db *gorm.DB) {
		g := r.Group("/canvas")
		g.GET("", listCanvases(db))
		g.POST("", createCanvas(db))
		g.GET("/:id", getCanvas(db))
		g.PUT("/:id", updateCanvas(db))
		g.DELETE("/:id", deleteCanvas(db))
		g.POST("/:id/snapshots", createSnapshot(db))
		g.GET("/:id/snapshots", listSnapshots(db))
		g.POST("/:id/rollback/:snapshotId", rollbackCanvas(db))
		g.POST("/:id/run", runCanvas(db))
	}, func(db *gorm.DB) error {
		return db.AutoMigrate(&Canvas{}, &CanvasSnapshot{}, &CanvasRun{})
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "canvas-plugin start failed: %v\n", err)
		os.Exit(1)
	}
}

// ---------- helpers ----------

func defaultStr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func marshalOrEmpty(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func joinIDs(ids []string) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ","
		}
		out += id
	}
	return out
}
