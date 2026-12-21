// Package api exposes the HTTP JSON API.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"bom-stock/internal/service"
)

const (
	maxJSONBody   = 2 << 20
	maxUploadBody = 20 << 20
)

// Handler wires routes to the service.
type Handler struct {
	svc *service.Service
	mux *http.ServeMux
}

// NewHandler builds the API handler.
func NewHandler(svc *service.Service) http.Handler {
	h := &Handler{svc: svc, mux: http.NewServeMux()}
	h.routes()
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) routes() {
	h.mux.HandleFunc("GET /api/health", h.health)

	h.mux.HandleFunc("GET /api/components", h.listComponents)
	h.mux.HandleFunc("POST /api/components", h.createComponent)
	h.mux.HandleFunc("GET /api/components/next-location", h.nextLocation)
	h.mux.HandleFunc("GET /api/components/suggest-aliases", h.suggestAliases)
	h.mux.HandleFunc("PUT /api/components/{id}", h.updateComponent)
	h.mux.HandleFunc("DELETE /api/components/{id}", h.deleteComponent)
	h.mux.HandleFunc("POST /api/components/{id}/adjust", h.adjustStock)

	h.mux.HandleFunc("GET /api/projects", h.listProjects)
	h.mux.HandleFunc("POST /api/projects", h.createProject)
	h.mux.HandleFunc("GET /api/projects/{id}", h.getProject)
	h.mux.HandleFunc("PUT /api/projects/{id}", h.updateProject)
	h.mux.HandleFunc("DELETE /api/projects/{id}", h.deleteProject)
	h.mux.HandleFunc("POST /api/projects/{id}/bom", h.uploadBOM)
	h.mux.HandleFunc("POST /api/projects/{id}/items/create-missing", h.createMissing)
	h.mux.HandleFunc("POST /api/projects/{id}/rematch", h.rematch)
	h.mux.HandleFunc("POST /api/projects/{id}/items/{iid}/bind", h.bindItem)
	h.mux.HandleFunc("POST /api/projects/{id}/items/{iid}/newcomponent", h.newComponentFromItem)
	h.mux.HandleFunc("POST /api/projects/{id}/items/{iid}/loss", h.setItemLoss)
	h.mux.HandleFunc("DELETE /api/projects/{id}/items/{iid}", h.deleteItem)
	h.mux.HandleFunc("POST /api/projects/{id}/confirm", h.confirmProject)
	h.mux.HandleFunc("POST /api/projects/{id}/purchase", h.purchaseItems)
	h.mux.HandleFunc("POST /api/projects/{id}/complete", h.completeProject)
	h.mux.HandleFunc("POST /api/projects/{id}/close", h.closeProject)
	h.mux.HandleFunc("POST /api/projects/{id}/clone", h.cloneProject)
	h.mux.HandleFunc("POST /api/projects/{id}/revenue", h.setRevenue)
	h.mux.HandleFunc("POST /api/projects/{id}/purchases", h.saveProjectPurchase)
	h.mux.HandleFunc("POST /api/projects/{id}/losses", h.addProjectLoss)
	h.mux.HandleFunc("DELETE /api/projects/{id}/losses/{lid}", h.deleteProjectLoss)

	h.mux.HandleFunc("GET /api/purchases", h.listPurchases)
	h.mux.HandleFunc("GET /api/purchases/pending", h.listPendingPurchases)
	h.mux.HandleFunc("GET /api/purchases/shortages", h.listShortages)

	h.mux.HandleFunc("GET /api/stock/logs", h.listLogs)
	h.mux.HandleFunc("GET /api/settings", h.getSettings)
	h.mux.HandleFunc("PUT /api/settings", h.updateSettings)
	h.mux.HandleFunc("GET /api/stats/overview", h.statsOverview)
	h.mux.HandleFunc("GET /api/backup", h.exportBackup)
	h.mux.HandleFunc("POST /api/backup/import", h.importBackup)

	h.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "接口不存在")
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func handleError(w http.ResponseWriter, err error) {
	var apiErr *service.APIError
	if errors.As(err, &apiErr) {
		writeError(w, apiErr.Status, apiErr.Detail)
		return
	}
	writeError(w, http.StatusInternalServerError, err.Error())
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "请求体过大")
			return false
		}
		writeError(w, http.StatusBadRequest, "请求体不是有效 JSON："+err.Error())
		return false
	}
	return true
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil || r.ContentLength == 0 {
		return true
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		writeError(w, http.StatusBadRequest, "请求体不是有效 JSON："+err.Error())
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	raw := r.PathValue(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("无效的 %s", name))
		return 0, false
	}
	return id, true
}

func queryInt(r *http.Request, name string, def int) int {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return v
}

func queryInt64(r *http.Request, name string) int64 {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// ------------------------------------------------------------------- handlers

func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "db": h.svc.DBPath()})
}

func (h *Handler) listComponents(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListComponents(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("category"))
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *Handler) createComponent(w http.ResponseWriter, r *http.Request) {
	var in service.ComponentInput
	if !decodeJSON(w, r, &in) {
		return
	}
	id, err := h.svc.CreateComponent(r.Context(), in)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (h *Handler) updateComponent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.ComponentInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := h.svc.UpdateComponent(r.Context(), id, in); err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) deleteComponent(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	unbound, err := h.svc.DeleteComponent(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "unbound": unbound})
}

func (h *Handler) adjustStock(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.AdjustInput
	if !decodeJSON(w, r, &in) {
		return
	}
	qty, err := h.svc.AdjustStock(r.Context(), id, in.Delta, strings.TrimSpace(in.Note))
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"qty": qty})
}

func (h *Handler) nextLocation(w http.ResponseWriter, r *http.Request) {
	loc, err := h.svc.NextLocation(r.Context(), r.URL.Query().Get("category"))
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"location": loc})
}

func (h *Handler) suggestAliases(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	aliases := h.svc.SuggestAliases(q.Get("name"), q.Get("category"))
	writeJSON(w, http.StatusOK, map[string][]string{"aliases": aliases})
}

func (h *Handler) listProjects(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListProjects(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *Handler) createProject(w http.ResponseWriter, r *http.Request) {
	var in service.ProjectInput
	if !decodeJSON(w, r, &in) {
		return
	}
	id, err := h.svc.CreateProject(r.Context(), in)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (h *Handler) getProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	detail, err := h.svc.GetProjectDetail(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) updateProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.ProjectInput
	if !decodeJSON(w, r, &in) {
		return
	}
	detail, err := h.svc.UpdateProject(r.Context(), id, in)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) deleteProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.DeleteProject(r.Context(), id); err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": id})
}

func readUpload(w http.ResponseWriter, r *http.Request) (string, []byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
	if err := r.ParseMultipartForm(maxUploadBody); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return "", nil, fmt.Errorf("文件过大")
		}
		return "", nil, fmt.Errorf("解析上传内容失败：%w", err)
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		return "", nil, fmt.Errorf("缺少上传文件")
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return "", nil, err
	}
	return header.Filename, data, nil
}

func (h *Handler) uploadBOM(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	filename, data, err := readUpload(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := h.svc.UploadBOM(r.Context(), id, filename, data)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) bindItem(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	iid, ok := pathID(w, r, "iid")
	if !ok {
		return
	}
	var in service.BindInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := h.svc.BindItem(r.Context(), pid, iid, in.ComponentID); err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) newComponentFromItem(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	iid, ok := pathID(w, r, "iid")
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "请求体过大")
			return
		}
		writeError(w, http.StatusBadRequest, "读取请求体失败")
		return
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		result, err := h.svc.NewComponentFromItem(r.Context(), pid, iid)
		if err != nil {
			handleError(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, result)
		return
	}
	var in service.ComponentInput
	if err := json.Unmarshal(raw, &in); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是有效 JSON："+err.Error())
		return
	}
	result, err := h.svc.CreateComponentForItem(r.Context(), pid, iid, in)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h *Handler) setItemLoss(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	iid, ok := pathID(w, r, "iid")
	if !ok {
		return
	}
	var in service.ItemLossInput
	if !decodeJSON(w, r, &in) {
		return
	}
	detail, err := h.svc.SetItemLoss(r.Context(), pid, iid, in.NoLoss)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) deleteItem(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	iid, ok := pathID(w, r, "iid")
	if !ok {
		return
	}
	if err := h.svc.DeleteItem(r.Context(), pid, iid); err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) createMissing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	result, err := h.svc.CreateMissingComponents(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) rematch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	result, err := h.svc.RematchItems(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) confirmProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	detail, err := h.svc.ConfirmProject(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) purchaseItems(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.PurchaseInput
	if !decodeJSON(w, r, &in) {
		return
	}
	detail, err := h.svc.PurchaseItems(r.Context(), id, in)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) completeProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	detail, err := h.svc.CompleteProject(r.Context(), id)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) closeProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := h.svc.CloseProject(r.Context(), id); err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": id})
}

func (h *Handler) cloneProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.CloneInput
	if !decodeOptionalJSON(w, r, &in) {
		return
	}
	newID, name, err := h.svc.CloneProject(r.Context(), id, in)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": newID, "name": name})
}

func (h *Handler) setRevenue(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.RevenueInput
	if !decodeJSON(w, r, &in) {
		return
	}
	detail, err := h.svc.SetRevenue(r.Context(), id, in.Revenue)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) saveProjectPurchase(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.ExtraPurchaseInput
	if !decodeJSON(w, r, &in) {
		return
	}
	detail, err := h.svc.SaveProjectPurchase(r.Context(), id, in)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) addProjectLoss(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in service.ProjectLossInput
	if !decodeJSON(w, r, &in) {
		return
	}
	detail, err := h.svc.AddProjectLoss(r.Context(), id, in)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (h *Handler) deleteProjectLoss(w http.ResponseWriter, r *http.Request) {
	pid, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	lid, ok := pathID(w, r, "lid")
	if !ok {
		return
	}
	detail, err := h.svc.DeleteProjectLoss(r.Context(), pid, lid)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) listPurchases(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListPurchases(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *Handler) listPendingPurchases(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListPendingPurchases(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *Handler) listShortages(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListShortages(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (h *Handler) listLogs(w http.ResponseWriter, r *http.Request) {
	page, err := h.svc.ListLogs(r.Context(), queryInt64(r, "component_id"), r.URL.Query().Get("type"),
		queryInt(r, "limit", 200), queryInt(r, "offset", 0))
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := h.svc.GetSettings(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (h *Handler) updateSettings(w http.ResponseWriter, r *http.Request) {
	var in service.SettingsInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := h.svc.UpdateSettings(r.Context(), in); err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) statsOverview(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.StatsOverview(r.Context(), queryInt(r, "range", 30))
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (h *Handler) exportBackup(w http.ResponseWriter, r *http.Request) {
	backup, err := h.svc.ExportBackup(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	data, err := json.MarshalIndent(backup, "", "  ")
	if err != nil {
		handleError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="bom-stock-backup.json"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) importBackup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
	var raw []byte
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(maxUploadBody); err != nil {
			writeError(w, http.StatusBadRequest, "解析上传内容失败："+err.Error())
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "缺少上传文件")
			return
		}
		defer file.Close()
		if raw, err = io.ReadAll(file); err != nil {
			writeError(w, http.StatusBadRequest, "读取备份文件失败")
			return
		}
	} else {
		var err error
		if raw, err = io.ReadAll(r.Body); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(w, http.StatusRequestEntityTooLarge, "请求体过大")
				return
			}
			writeError(w, http.StatusBadRequest, "读取备份文件失败")
			return
		}
	}
	count, err := h.svc.ImportBackup(r.Context(), raw)
	if err != nil {
		handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restored_components": count})
}
