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
	if backup.App != "bom-stock" || backup.Version != 3 || len(backup.Components) != 1 {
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

func TestAPINoLossAndModalNewComponent(t *testing.T) {
	srv, _ := newTestServer(t)
	base := srv.URL

	status, body := requestJSON(t, http.MethodPost, base+"/api/projects", map[string]any{
		"name": "loss project", "board_count": 1,
	})
	if status != http.StatusCreated {
		t.Fatalf("create project status = %d: %s", status, body)
	}
	project := decode[struct {
		ID int64 `json:"id"`
	}](t, body)
	projectURL := base + "/api/projects/" + strconv.FormatInt(project.ID, 10)

	csv := []byte("Name,Designator,Footprint,Quantity\nWidget,R1,FP-W,1\n")
	if status, body = requestMultipart(t, projectURL+"/bom", "bom.csv", csv); status != http.StatusOK {
		t.Fatalf("upload bom status = %d: %s", status, body)
	}
	status, body = requestJSON(t, http.MethodGet, projectURL, nil)
	if status != http.StatusOK {
		t.Fatalf("get project status = %d: %s", status, body)
	}
	detail := decode[service.ProjectDetail](t, body)
	if len(detail.Items) != 1 || detail.Items[0].Needed != 2 || detail.Items[0].NoLoss {
		t.Fatalf("initial item = %+v, want needed 2 no_loss false", detail.Items)
	}
	itemURL := projectURL + "/items/" + strconv.FormatInt(detail.Items[0].ID, 10)

	status, body = requestJSON(t, http.MethodPost, itemURL+"/loss", map[string]any{"no_loss": true})
	if status != http.StatusOK {
		t.Fatalf("set loss true status = %d: %s", status, body)
	}
	detail = decode[service.ProjectDetail](t, body)
	if !detail.Items[0].NoLoss || detail.Items[0].Needed != 1 {
		t.Fatalf("after loss true item = %+v, want no_loss true needed 1", detail.Items[0])
	}

	status, body = requestJSON(t, http.MethodPost, itemURL+"/loss", map[string]any{"no_loss": false})
	if status != http.StatusOK {
		t.Fatalf("set loss false status = %d: %s", status, body)
	}
	detail = decode[service.ProjectDetail](t, body)
	if detail.Items[0].NoLoss || detail.Items[0].Needed != 2 {
		t.Fatalf("after loss false item = %+v, want no_loss false needed 2", detail.Items[0])
	}

	// Invalid JSON is a 400.
	badReq, err := http.NewRequest(http.MethodPost, itemURL+"/newcomponent", bytes.NewBufferString("{bad"))
	if err != nil {
		t.Fatal(err)
	}
	badReq.Header.Set("Content-Type", "application/json")
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	badBody, _ := io.ReadAll(badResp.Body)
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid newcomponent json status = %d: %s", badResp.StatusCode, badBody)
	}

	componentPayload := map[string]any{
		"name":       "Widget Module",
		"footprint":  "FP-W",
		"category":   "其他",
		"aliases":    []string{"WM"},
		"unit_price": 3.5,
		"note":       "created from modal",
		"location":   "",
		"no_loss":    true,
	}
	status, body = requestJSON(t, http.MethodPost, itemURL+"/newcomponent", componentPayload)
	if status != http.StatusCreated {
		t.Fatalf("newcomponent status = %d: %s", status, body)
	}
	created := decode[service.CreatedComponentResult](t, body)
	if created.ComponentID == 0 || created.Location != "" || created.Category != "其他" {
		t.Fatalf("newcomponent result = %+v", created)
	}

	status, body = requestJSON(t, http.MethodGet, projectURL, nil)
	if status != http.StatusOK {
		t.Fatalf("get project after newcomponent status = %d: %s", status, body)
	}
	detail = decode[service.ProjectDetail](t, body)
	item := detail.Items[0]
	if item.ComponentID == nil || *item.ComponentID != created.ComponentID {
		t.Fatalf("item component_id = %v, want %d", item.ComponentID, created.ComponentID)
	}
	if !item.NoLoss || item.Needed != 1 {
		t.Fatalf("item after newcomponent = no_loss %v needed %d, want true/1", item.NoLoss, item.Needed)
	}
	if item.Component == nil || !item.Component.NoLoss || item.Component.Name != "Widget Module" {
		t.Fatalf("component brief after newcomponent = %+v", item.Component)
	}

	status, body = requestJSON(t, http.MethodGet, base+"/api/components", nil)
	if status != http.StatusOK {
		t.Fatalf("list components status = %d: %s", status, body)
	}
	components := decode[[]service.Component](t, body)
	var stored *service.Component
	for i := range components {
		if components[i].ID == created.ComponentID {
			stored = &components[i]
			break
		}
	}
	if stored == nil || stored.Location != "" || !stored.NoLoss || stored.UnitPrice != 3.5 || stored.Note != "created from modal" {
		t.Fatalf("stored component = %+v", stored)
	}

	status, body = requestJSON(t, http.MethodPost, itemURL+"/newcomponent", map[string]any{
		"name": "widget module", "footprint": "fp-w", "category": "其他", "location": "",
	})
	if status != http.StatusConflict {
		t.Fatalf("duplicate newcomponent status = %d: %s", status, body)
	}
	if errBody := decode[map[string]string](t, body); errBody["detail"] == "" {
		t.Fatalf("duplicate newcomponent body = %s", body)
	}

	// Empty body still uses the backward-compatible inferred creation path.
	csv2 := []byte("Name,Designator,Footprint,Quantity\nLegacyPart,L1,FP-L,1\n")
	if status, body = requestMultipart(t, projectURL+"/bom", "bom.csv", csv2); status != http.StatusOK {
		t.Fatalf("upload second bom status = %d: %s", status, body)
	}
	status, body = requestJSON(t, http.MethodGet, projectURL, nil)
	if status != http.StatusOK {
		t.Fatalf("get project status = %d: %s", status, body)
	}
	detail = decode[service.ProjectDetail](t, body)
	legacyItemURL := projectURL + "/items/" + strconv.FormatInt(detail.Items[0].ID, 10)
	status, body = requestJSON(t, http.MethodPost, legacyItemURL+"/newcomponent", nil)
	if status != http.StatusCreated {
		t.Fatalf("empty-body newcomponent status = %d: %s", status, body)
	}
	legacy := decode[service.CreatedComponentResult](t, body)
	if legacy.ComponentID == 0 || legacy.Location == "" || legacy.Category == "" {
		t.Fatalf("empty-body newcomponent result = %+v", legacy)
	}
}

func TestAPIProjectLossesSettingsAndComponentLossMode(t *testing.T) {
	srv, _ := newTestServer(t)
	base := srv.URL

	status, body := requestJSON(t, http.MethodPost, base+"/api/components", map[string]any{
		"name": "10k", "footprint": "R0603", "category": "电阻", "unit_price": 0.5, "loss_mode": "disabled",
	})
	if status != http.StatusCreated {
		t.Fatalf("create component status = %d: %s", status, body)
	}
	created := decode[struct {
		ID int64 `json:"id"`
	}](t, body)
	compID := created.ID

	status, body = requestJSON(t, http.MethodGet, base+"/api/components", nil)
	if status != http.StatusOK {
		t.Fatalf("list components status = %d: %s", status, body)
	}
	comps := decode[[]service.Component](t, body)
	if len(comps) != 1 || comps[0].LossMode != "disabled" || !comps[0].NoLoss {
		t.Fatalf("components after disabled create = %+v", comps)
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/components", map[string]any{
		"name": "BadMode", "loss_mode": "nope",
	})
	if status != http.StatusBadRequest || !bytes.Contains(body, []byte("无效的损耗策略")) {
		t.Fatalf("bad loss_mode status = %d: %s", status, body)
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/components", map[string]any{
		"name": "FPC-24P", "footprint": "FPC-24", "category": "连接器", "unit_price": 1.0, "loss_mode": "enabled",
	})
	if status != http.StatusCreated {
		t.Fatalf("create enabled component status = %d: %s", status, body)
	}
	status, body = requestJSON(t, http.MethodGet, base+"/api/components", nil)
	if status != http.StatusOK {
		t.Fatalf("list components status = %d: %s", status, body)
	}
	comps = decode[[]service.Component](t, body)
	var enabled *service.Component
	for i := range comps {
		if comps[i].Name == "FPC-24P" {
			enabled = &comps[i]
		}
	}
	if enabled == nil || enabled.LossMode != "enabled" || enabled.NoLoss {
		t.Fatalf("enabled component = %+v, want enabled/effective loss", enabled)
	}

	settingsBody := func(lossCats []string) map[string]any {
		return map[string]any{
			"default_loss_ratio":  5,
			"low_stock_threshold": 0,
			"location_prefix":     map[string]string{"电阻": "R"},
			"slots_per_box":       8,
			"slot_digits":         2,
			"footprint_presets":   map[string][]string{},
			"loss_categories":     lossCats,
		}
	}
	status, body = requestJSON(t, http.MethodPut, base+"/api/settings", settingsBody([]string{"电阻", "LED"}))
	if status != http.StatusOK {
		t.Fatalf("update settings status = %d: %s", status, body)
	}
	status, body = requestJSON(t, http.MethodGet, base+"/api/settings", nil)
	if status != http.StatusOK {
		t.Fatalf("get settings status = %d: %s", status, body)
	}
	settings := decode[service.Settings](t, body)
	if len(settings.LossCategories) != 2 || settings.LossCategories[0] != "电阻" || settings.LossCategories[1] != "LED" {
		t.Fatalf("loss_categories = %v, want [电阻 LED]", settings.LossCategories)
	}

	status, body = requestJSON(t, http.MethodPut, base+"/api/settings", settingsBody([]string{}))
	if status != http.StatusOK {
		t.Fatalf("update empty loss_categories status = %d: %s", status, body)
	}
	status, body = requestJSON(t, http.MethodGet, base+"/api/settings", nil)
	if status != http.StatusOK {
		t.Fatalf("get settings status = %d: %s", status, body)
	}
	settings = decode[service.Settings](t, body)
	if settings.LossCategories == nil || len(settings.LossCategories) != 0 {
		t.Fatalf("empty loss_categories = %#v, want empty array", settings.LossCategories)
	}

	// Set categories back so the 10k (电阻, loss_mode=default) incurs loss.
	status, body = requestJSON(t, http.MethodPut, base+"/api/settings", settingsBody([]string{"电阻"}))
	if status != http.StatusOK {
		t.Fatalf("update categories status = %d: %s", status, body)
	}
	status, body = requestJSON(t, http.MethodPut, base+"/api/components/"+strconv.FormatInt(compID, 10), map[string]any{
		"name": "10k", "footprint": "R0603", "category": "电阻", "aliases": []string{},
		"unit_price": 0.5, "loss_mode": "default",
	})
	if status != http.StatusOK {
		t.Fatalf("update component loss_mode status = %d: %s", status, body)
	}
	status, body = requestJSON(t, http.MethodGet, base+"/api/components", nil)
	if status != http.StatusOK {
		t.Fatalf("list components status = %d: %s", status, body)
	}
	comps = decode[[]service.Component](t, body)
	if len(comps) == 0 || comps[0].LossMode != "default" || comps[0].NoLoss {
		t.Fatalf("component after default mode update = %+v", comps)
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/components/"+strconv.FormatInt(compID, 10)+"/adjust",
		map[string]any{"delta": 10, "note": "init"})
	if status != http.StatusOK {
		t.Fatalf("adjust status = %d: %s", status, body)
	}

	status, body = requestJSON(t, http.MethodPost, base+"/api/projects", map[string]any{
		"name": "api-losses", "board_count": 1, "loss_ratio": 0,
	})
	if status != http.StatusCreated {
		t.Fatalf("create project status = %d: %s", status, body)
	}
	project := decode[struct {
		ID int64 `json:"id"`
	}](t, body)
	projectURL := base + "/api/projects/" + strconv.FormatInt(project.ID, 10)

	status, body = requestMultipart(t, projectURL+"/bom", "bom.csv",
		[]byte("Name,Designator,Footprint,Quantity\n10k,R1,R0603,1\n"))
	if status != http.StatusOK {
		t.Fatalf("upload bom status = %d: %s", status, body)
	}
	status, body = requestJSON(t, http.MethodPost, projectURL+"/confirm", nil)
	if status != http.StatusOK {
		t.Fatalf("confirm status = %d: %s", status, body)
	}

	// Draft projects reject losses.
	status, body = requestJSON(t, http.MethodPost, base+"/api/projects", map[string]any{
		"name": "api-draft-loss", "board_count": 1,
	})
	if status != http.StatusCreated {
		t.Fatalf("create draft status = %d: %s", status, body)
	}
	draft := decode[struct {
		ID int64 `json:"id"`
	}](t, body)
	status, body = requestJSON(t, http.MethodPost,
		base+"/api/projects/"+strconv.FormatInt(draft.ID, 10)+"/losses",
		map[string]any{"name": "draft", "qty": 1, "unit_price": 1})
	if status != http.StatusBadRequest {
		t.Fatalf("draft loss status = %d: %s", status, body)
	}

	// Add stock-backed loss via API.
	status, body = requestJSON(t, http.MethodPost, projectURL+"/losses", map[string]any{
		"component_id": compID, "qty": 2, "deduct_stock": true, "note": "api",
	})
	if status != http.StatusCreated {
		t.Fatalf("add loss status = %d: %s", status, body)
	}
	detail := decode[service.ProjectDetail](t, body)
	if len(detail.Losses) != 1 || detail.CostLosses != 1.0 || detail.Losses[0].Cost != 1.0 ||
		detail.Losses[0].Note != "api" || !detail.Losses[0].DeductStock {
		t.Fatalf("detail after add loss = losses %+v cost %v", detail.Losses, detail.CostLosses)
	}
	status, body = requestJSON(t, http.MethodGet, base+"/api/components", nil)
	if status != http.StatusOK {
		t.Fatalf("list components status = %d: %s", status, body)
	}
	comps = decode[[]service.Component](t, body)
	if comps[0].Qty != 7 {
		t.Fatalf("stock after API loss = %d, want 7 (10 - 1 confirm - 2 loss)", comps[0].Qty)
	}

	// Add custom non-stock loss via API.
	status, body = requestJSON(t, http.MethodPost, projectURL+"/losses", map[string]any{
		"name": "运费", "qty": 1, "unit_price": 2.5,
	})
	if status != http.StatusCreated {
		t.Fatalf("add custom loss status = %d: %s", status, body)
	}
	detail = decode[service.ProjectDetail](t, body)
	if len(detail.Losses) != 2 || detail.CostLosses != 3.5 {
		t.Fatalf("detail after custom loss = losses %v cost %v", detail.Losses, detail.CostLosses)
	}

	// Delete both losses via API.
	for _, loss := range detail.Losses {
		url := projectURL + "/losses/" + strconv.FormatInt(loss.ID, 10)
		status, body = requestJSON(t, http.MethodDelete, url, nil)
		if status != http.StatusOK {
			t.Fatalf("delete loss status = %d: %s", status, body)
		}
		detail = decode[service.ProjectDetail](t, body)
	}
	if len(detail.Losses) != 0 || detail.CostLosses != 0 {
		t.Fatalf("detail after deleting all losses = losses %v cost %v", detail.Losses, detail.CostLosses)
	}
	status, body = requestJSON(t, http.MethodGet, base+"/api/components", nil)
	if status != http.StatusOK {
		t.Fatalf("list components status = %d: %s", status, body)
	}
	comps = decode[[]service.Component](t, body)
	if comps[0].Qty != 9 {
		t.Fatalf("stock after deleting losses = %d, want 9", comps[0].Qty)
	}
}
