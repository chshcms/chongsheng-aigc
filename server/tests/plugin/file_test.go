package plugin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chongsheng-aigc/server/internal/core"
	"github.com/chongsheng-aigc/server/internal/infra/storage"
	"github.com/chongsheng-aigc/server/internal/module/app"
	"github.com/chongsheng-aigc/server/internal/module/plugin"
	"github.com/gin-gonic/gin"
)

func newPluginFileEngine(h *plugin.Handler, tenantCtx context.Context) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(tenantCtx)
		c.Next()
	})
	r.POST("/plugins/:code/files", h.UploadFile)
	r.GET("/plugins/:code/files", h.ListFiles)
	r.DELETE("/plugins/:code/files/:id", h.DeleteFile)
	return r
}

func multipartBody(t *testing.T, field, name string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile(field, name)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	return &buf, w.FormDataContentType()
}

func decodeFileData(t *testing.T, w *httptest.ResponseRecorder, out any) {
	t.Helper()
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		t.Fatalf("decode data %q: %v", string(env.Data), err)
	}
}

func TestPluginFileLifecycle(t *testing.T) {
	mod, appSvc, platformCtx, tenantCtx := setupPlugin(t)
	st := storage.NewLocal(t.TempDir(), "")
	view, err := appSvc.Save(platformCtx, "", app.Input{
		Code: "file-app", Name: "文件应用", Status: app.StatusPublished,
		Manifest: map[string]any{"runtime": "none"},
	})
	if err != nil {
		t.Fatalf("save app: %v", err)
	}
	if _, err := appSvc.Install(tenantCtx, view.ID, nil); err != nil {
		t.Fatalf("install app: %v", err)
	}
	h := plugin.NewHandler(appSvc, mod.Host(), st, nil)
	r := newPluginFileEngine(h, tenantCtx)

	body, contentType := multipartBody(t, "file", "notes.TXT", []byte("hello plugin"))
	req := httptest.NewRequest(http.MethodPost, "/plugins/file-app/files", body)
	req.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	expectPluginStatus(t, w, http.StatusOK)
	var uploaded struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Path string `json:"path"`
		Size int64  `json:"size"`
		URL  string `json:"url"`
	}
	decodeFileData(t, w, &uploaded)
	if uploaded.ID == "" || uploaded.Name != "notes.TXT" || uploaded.Size != int64(len("hello plugin")) {
		t.Fatalf("unexpected upload result: %+v", uploaded)
	}
	if uploaded.Path == "" || uploaded.URL == "" {
		t.Fatalf("path/url missing: %+v", uploaded)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/plugins/file-app/files?page=1&pageSize=10", nil))
	expectPluginStatus(t, w, http.StatusOK)
	var listed struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Total int64 `json:"total"`
	}
	decodeFileData(t, w, &listed)
	if listed.Total != 1 || len(listed.Items) != 1 || listed.Items[0].ID != uploaded.ID {
		t.Fatalf("unexpected list result: %+v", listed)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/plugins/file-app/files/"+uploaded.ID, nil))
	expectPluginStatus(t, w, http.StatusOK)

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/plugins/file-app/files", nil))
	expectPluginStatus(t, w, http.StatusOK)
	decodeFileData(t, w, &listed)
	if listed.Total != 0 {
		t.Fatalf("file should be deleted: %+v", listed)
	}

	// 存储未配置：明确返回 500。
	missing := newPluginFileEngine(plugin.NewHandler(appSvc, mod.Host(), nil, nil), tenantCtx)
	body, contentType = multipartBody(t, "file", "a.txt", []byte("x"))
	req = httptest.NewRequest(http.MethodPost, "/plugins/file-app/files", body)
	req.Header.Set("Content-Type", contentType)
	w = httptest.NewRecorder()
	missing.ServeHTTP(w, req)
	expectPluginStatus(t, w, http.StatusInternalServerError)
	var failResp core.Response
	if err := json.Unmarshal(w.Body.Bytes(), &failResp); err != nil || failResp.Message == "" {
		t.Fatalf("expected explicit storage error: %s", w.Body.String())
	}
}
