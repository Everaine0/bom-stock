package api

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"bom-stock/internal/db"
	"bom-stock/internal/service"
)

func newTestServer(t *testing.T) (*httptest.Server, *service.Service) {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, "bom_stock.db"))
	if err != nil {
		t.Fatal(err)
	}
	svc := service.New(d, dir)
	srv := httptest.NewServer(NewHandler(svc))
	t.Cleanup(func() {
		srv.Close()
		_ = d.Close()
	})
	return srv, svc
}

func requestJSON(t *testing.T, method, url string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

func requestMultipart(t *testing.T, url, filename string, content []byte) (int, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

func decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return v
}

func TestAPIEndpointsAndBackup(t *testing.T) {
	srv, _ := newTestServer(t)
	base := srv.URL

	status, body := requestJSON(t, http.MethodGet, base+"/api/health", nil)
	if status != http.StatusOK {
		t.Fatalf("health status = %d", status)
	}
	var health map[string]string
	if err := json.Unmarshal(body, &health); err != nil {
		t.Fatal(err)
	}
	if health["status"] != "ok" || health["db"] == "" {
		t.Fatalf("health = %v", health)
	}

	status, body = requestJSON(t, http.MethodGet, base+"/api/components", nil)
	if status != http.StatusOK {
		t.Fatalf("list components status = %d", status)
	}
	var empty []service.Component
	if err := json.Unmarshal(body, &empty); err != nil {
		t.Fatalf("list should be a JSON array: %v %s", err, body)
	}
	if len(empty) != 0 {
		t.Fatalf("expected empty list, got %v", empty)
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/components", map[string]any{
		"name": "10k", "footprint": "R0603", "category": "电阻", "unit_price": 0.5,
	})
	if status != http.StatusCreated {
		t.Fatalf("create component status = %d: %s", status, body)
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == 0 {
		t.Fatalf("create component response = %s", body)
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/components", map[string]any{
		"name": "10K", "footprint": "R0603",
	})
	if status != http.StatusConflict {
		t.Fatalf("duplicate status = %d: %s", status, body)
	}
	var errBody map[string]string
	if err := json.Unmarshal(body, &errBody); err != nil || errBody["detail"] == "" {
		t.Fatalf("duplicate body = %s", body)
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/components/1/adjust", map[string]any{"delta": 10, "note": "init"})
	if status != http.StatusOK {
		t.Fatalf("adjust status = %d: %s", status, body)
	}

	status, body = requestJSON(t, http.MethodGet, base+"/api/components/next-location?category=电阻", nil)
	if status != http.StatusOK {
		t.Fatalf("next-location status = %d: %s", status, body)
	}
	var loc struct {
		Location string `json:"location"`
	}
	if err := json.Unmarshal(body, &loc); err != nil || loc.Location != "R1-01" {
		t.Fatalf("next-location = %s", body)
	}

	status, body = requestJSON(t, http.MethodGet, base+"/api/components/suggest-aliases?name=0.1uF&category=电容", nil)
	if status != http.StatusOK {
		t.Fatalf("suggest-aliases status = %d: %s", status, body)
	}
	var aliases struct {
		Aliases []string `json:"aliases"`
	}
	if err := json.Unmarshal(body, &aliases); err != nil || len(aliases.Aliases) == 0 {
		t.Fatalf("suggest-aliases = %s", body)
	}

	status, body = requestJSON(t, http.MethodGet, base+"/api/settings", nil)
	if status != http.StatusOK {
		t.Fatalf("settings status = %d", status)
	}
	settings := decode[service.Settings](t, body)
	if len(settings.Categories) != 17 {
		t.Fatalf("categories = %d, want 17", len(settings.Categories))
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/projects", map[string]any{
		"name": "api project", "board_count": 2, "loss_ratio": 0,
	})
	if status != http.StatusCreated {
		t.Fatalf("create project status = %d: %s", status, body)
	}
	var project struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(body, &project); err != nil || project.ID == 0 {
		t.Fatalf("project response = %s", body)
	}
	projectURL := base + "/api/projects/" + strconv.FormatInt(project.ID, 10)

	csv := []byte("Name,Designator,Footprint,Quantity\n10k,R1,R0603,1\n")
	status, body = requestMultipart(t, projectURL+"/bom", "bom.csv", csv)
	if status != http.StatusOK {
		t.Fatalf("upload bom status = %d: %s", status, body)
	}
	var upload service.BOMResult
	if err := json.Unmarshal(body, &upload); err != nil || upload.Matched != 1 || upload.Total != 1 {
		t.Fatalf("upload result = %s", body)
	}

	status, body = requestJSON(t, http.MethodGet, projectURL, nil)
	if status != http.StatusOK {
		t.Fatalf("get project status = %d: %s", status, body)
	}
	detail := decode[service.ProjectDetail](t, body)
	if len(detail.Items) != 1 || detail.Items[0].Component == nil || detail.Items[0].Component.Name != "10k" {
		t.Fatalf("project detail missing component name: %s", body)
	}

	status, body = requestJSON(t, http.MethodPost, projectURL+"/confirm", nil)
	if status != http.StatusOK {
		t.Fatalf("confirm status = %d: %s", status, body)
	}
	confirmed := decode[service.ProjectDetail](t, body)
	if confirmed.Project.Status != "in_progress" || confirmed.Items[0].Occupied != 2 {
		t.Fatalf("confirmed = %s", body)
	}

	status, body = requestMultipart(t, projectURL+"/bom", "bom.csv", csv)
	if status != http.StatusBadRequest {
		t.Fatalf("bom on in_progress status = %d: %s", status, body)
	}
	if err := json.Unmarshal(body, &errBody); err != nil || errBody["detail"] == "" {
		t.Fatalf("guard error body = %s", body)
	}

	status, body = requestJSON(t, http.MethodGet, base+"/api/stats/overview?range=30", nil)
	if status != http.StatusOK {
		t.Fatalf("stats status = %d: %s", status, body)
	}
	stats := decode[service.StatsOverview](t, body)
	if stats.Occupied != 2 {
		t.Fatalf("stats occupied = %d, want 2", stats.Occupied)
	}

	for _, path := range []string{"/api/purchases", "/api/purchases/pending", "/api/purchases/shortages"} {
		status, body = requestJSON(t, http.MethodGet, base+path, nil)
		if status != http.StatusOK {
			t.Fatalf("%s status = %d: %s", path, status, body)
		}
	}

	status, body = requestJSON(t, http.MethodGet, base+"/api/stock/logs?limit=10", nil)
	if status != http.StatusOK {
		t.Fatalf("logs status = %d: %s", status, body)
	}
	logs := decode[service.LogPage](t, body)
	if logs.Total == 0 || len(logs.Items) == 0 {
		t.Fatalf("logs = %s", body)
	}

	status, backupBody := requestJSON(t, http.MethodGet, base+"/api/backup", nil)
	if status != http.StatusOK {
		t.Fatalf("backup status = %d", status)
	}
	backup := decode[db.Backup](t, backupBody)
	if backup.App != "bom-stock" || backup.Version != 2 || len(backup.Components) != 1 {
		t.Fatalf("backup = app %q version %d components %d", backup.App, backup.Version, len(backup.Components))
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/backup/import", backup)
	if status != http.StatusOK {
		t.Fatalf("import backup status = %d: %s", status, body)
	}
	var imported struct {
		OK                 bool `json:"ok"`
		RestoredComponents int  `json:"restored_components"`
	}
	if err := json.Unmarshal(body, &imported); err != nil || !imported.OK || imported.RestoredComponents != 1 {
		t.Fatalf("import response = %s", body)
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/backup/import", map[string]any{"app": "other"})
	if status != http.StatusBadRequest {
		t.Fatalf("bad import status = %d: %s", status, body)
	}

	status, body = requestJSON(t, http.MethodGet, base+"/api/does-not-exist", nil)
	if status != http.StatusNotFound {
		t.Fatalf("unknown api status = %d: %s", status, body)
	}
	if err := json.Unmarshal(body, &errBody); err != nil || errBody["detail"] == "" {
		t.Fatalf("unknown api body = %s", body)
	}

	status, _ = requestJSON(t, http.MethodDelete, base+"/api/projects/9999", nil)
	if status != http.StatusNotFound {
		t.Fatalf("delete missing project status = %d", status)
	}

	if status, body := requestJSON(t, http.MethodPut, projectURL, map[string]any{
		"name": "renamed", "board_count": 1, "loss_ratio": 0,
	}); status != http.StatusOK {
		t.Fatalf("update project status = %d: %s", status, body)
	}
}
