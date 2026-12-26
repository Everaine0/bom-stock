package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"bom-stock/internal/bom"
	"bom-stock/internal/db"
	"bom-stock/internal/matching"
)

// Service implements all business rules on top of the SQLite store.
type Service struct {
	db      *db.DB
	sql     *sql.DB
	dataDir string
}

// New creates a Service.
func New(d *db.DB, dataDir string) *Service {
	return &Service{db: d, sql: d.SQL(), dataDir: dataDir}
}

// DBPath returns the SQLite file path.
func (s *Service) DBPath() string { return s.db.Path() }

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func now() string { return time.Now().Format("2006-01-02 15:04:05") }

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

func computeNeeded(perBoard, boardCount int, loss float64) int {
	if perBoard <= 0 || boardCount <= 0 {
		return 0
	}
	return int(math.Ceil(float64(perBoard*boardCount) * (1 + loss/100)))
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ------------------------------------------------------------------ settings

type settingsData struct {
	loss           float64
	lowStock       float64
	prefixes       map[string]string
	slots          int
	digits         int
	presets        map[string][]string
	presetRaw      map[string][]string
	lossCategories []string
	lossCatSet     map[string]bool
}

func parseFloatDefault(raw string, def float64) float64 {
	if raw == "" {
		return def
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return def
	}
	return v
}

func parseIntDefault(raw string, def int) int {
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return v
}

func loadSettingsData(ctx context.Context, q querier) (*settingsData, error) {
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	raw := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		raw[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sd := &settingsData{
		loss:      parseFloatDefault(raw["default_loss_ratio"], 5),
		lowStock:  parseFloatDefault(raw["low_stock_threshold"], 0),
		slots:     parseIntDefault(raw["slots_per_box"], 8),
		digits:    parseIntDefault(raw["slot_digits"], 2),
		presetRaw: map[string][]string{},
	}
	if v := raw["location_prefix"]; v != "" {
		_ = json.Unmarshal([]byte(v), &sd.prefixes)
	}
	if sd.prefixes == nil {
		sd.prefixes = map[string]string{}
	}
	if v := raw["footprint_presets"]; v != "" {
		_ = json.Unmarshal([]byte(v), &sd.presetRaw)
	}
	if sd.presetRaw == nil {
		sd.presetRaw = map[string][]string{}
	}
	sd.prefixes = mergedPrefix(sd.prefixes)
	sd.presets = mergedPresets(sd.presetRaw)
	if val, ok := raw["loss_categories"]; !ok {
		sd.lossCategories = append([]string{}, DefaultLossCategories...)
	} else {
		var cats []string
		if err := json.Unmarshal([]byte(val), &cats); err != nil {
			sd.lossCategories = append([]string{}, DefaultLossCategories...)
		} else if cats == nil {
			sd.lossCategories = []string{}
		} else {
			sd.lossCategories = cats
		}
	}
	sd.lossCatSet = map[string]bool{}
	for _, cat := range sd.lossCategories {
		sd.lossCatSet[cat] = true
	}
	return sd, nil
}

func clonePresets(src map[string][]string) map[string][]string {
	out := make(map[string][]string, len(src))
	for k, v := range src {
		cp := make([]string, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}

func mergedPrefix(stored map[string]string) map[string]string {
	out := make(map[string]string, len(DefaultPrefix))
	for k, v := range DefaultPrefix {
		out[k] = v
	}
	for k, v := range stored {
		out[k] = v
	}
	return out
}

func mergedPresets(stored map[string][]string) map[string][]string {
	out := clonePresets(DefaultPresets)
	for k, v := range stored {
		if v == nil {
			out[k] = []string{}
			continue
		}
		out[k] = v
	}
	return out
}

// GetSettings reads every setting in one query.
func (s *Service) GetSettings(ctx context.Context) (*Settings, error) {
	sd, err := loadSettingsData(ctx, s.sql)
	if err != nil {
		return nil, err
	}
	return &Settings{
		DefaultLossRatio:  sd.loss,
		LowStockThreshold: sd.lowStock,
		LocationPrefix:    sd.prefixes,
		SlotsPerBox:       sd.slots,
		SlotDigits:        sd.digits,
		FootprintPresets:  sd.presets,
		Categories:        Categories,
		LossCategories:    append([]string{}, sd.lossCategories...),
	}, nil
}

func upsertSetting(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// UpdateSettings validates and persists all six settings keys atomically.
func (s *Service) UpdateSettings(ctx context.Context, in SettingsInput) error {
	if in.DefaultLossRatio < 0 || in.LowStockThreshold < 0 {
		return badRequest("数值不能为负数")
	}
	if in.SlotsPerBox < 1 || in.SlotsPerBox > 999 {
		return badRequest("每个盒子的槽位数量需在 1~999 之间")
	}
	if in.SlotDigits < 1 || in.SlotDigits > 4 {
		return badRequest("槽位编号位数需在 1~4 之间")
	}
	prefixJSON, err := json.Marshal(in.LocationPrefix)
	if err != nil {
		return internalError("序列化位置前缀失败")
	}
	presetJSON, err := json.Marshal(in.FootprintPresets)
	if err != nil {
		return internalError("序列化封装预设失败")
	}
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		lossCatsJSON := ""
		if in.LossCategories == nil {
			var stored string
			err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='loss_categories'`).Scan(&stored)
			if err == nil && strings.TrimSpace(stored) != "" {
				lossCatsJSON = stored
			} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			} else {
				data, err := json.Marshal(DefaultLossCategories)
				if err != nil {
					return internalError("序列化损耗分类失败")
				}
				lossCatsJSON = string(data)
			}
		} else {
			data, err := json.Marshal(normalizeLossCategories(in.LossCategories))
			if err != nil {
				return internalError("序列化损耗分类失败")
			}
			lossCatsJSON = string(data)
		}
		values := [][2]string{
			{"default_loss_ratio", strconv.FormatFloat(in.DefaultLossRatio, 'f', -1, 64)},
			{"low_stock_threshold", strconv.FormatFloat(in.LowStockThreshold, 'f', -1, 64)},
			{"location_prefix", string(prefixJSON)},
			{"slots_per_box", strconv.Itoa(in.SlotsPerBox)},
			{"slot_digits", strconv.Itoa(in.SlotDigits)},
			{"footprint_presets", string(presetJSON)},
			{"loss_categories", lossCatsJSON},
		}
		for _, kv := range values {
			if err := upsertSetting(ctx, tx, kv[0], kv[1]); err != nil {
				return err
			}
		}
		return nil
	})
}

// ----------------------------------------------------------------- components

func normalizeLossCategories(cats []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, cat := range cats {
		v := strings.TrimSpace(cat)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func normalizeLossModeOrDefault(mode string) string {
	switch mode {
	case "enabled", "disabled":
		return mode
	default:
		return "default"
	}
}

func normalizeInputLossMode(lossMode string, noLoss bool) (string, error) {
	switch lossMode {
	case "", "default", "enabled", "disabled":
	default:
		return "", badRequest("无效的损耗策略")
	}
	if lossMode == "" {
		if noLoss {
			return "disabled", nil
		}
		return "default", nil
	}
	return lossMode, nil
}

func effectiveComponentNoLoss(lossMode, category string, lossCats map[string]bool) bool {
	switch lossMode {
	case "enabled":
		return false
	case "disabled":
		return true
	default:
		return !lossCats[category]
	}
}

func effectiveItemNoLoss(itemNoLoss sql.NullInt64, hasComp bool, compLossMode, compCategory, inferredCategory string, lossCats map[string]bool) bool {
	if itemNoLoss.Valid {
		return itemNoLoss.Int64 != 0
	}
	if hasComp {
		return effectiveComponentNoLoss(compLossMode, compCategory, lossCats)
	}
	return !lossCats[inferredCategory]
}

func scanComponentRow(scanner interface{ Scan(...any) error }) (db.Component, error) {
	var c db.Component
	var threshold sql.NullFloat64
	err := scanner.Scan(&c.ID, &c.Name, &c.Footprint, &c.Category, &c.Aliases, &c.Qty, &c.UnitPrice, &c.Note, &c.Location, &threshold, &c.NoLoss, &c.LossMode)
	if threshold.Valid {
		v := threshold.Float64
		c.Threshold = &v
	}
	return c, err
}

func (s *Service) toComponent(c db.Component, lossCats map[string]bool) Component {
	aliases := []string{}
	if strings.TrimSpace(c.Aliases) != "" {
		_ = json.Unmarshal([]byte(c.Aliases), &aliases)
	}
	if aliases == nil {
		aliases = []string{}
	}
	lossMode := normalizeLossModeOrDefault(c.LossMode)
	return Component{
		ID:        c.ID,
		Name:      c.Name,
		Footprint: c.Footprint,
		Category:  c.Category,
		Aliases:   c.Aliases,
		AliasList: aliases,
		Qty:       c.Qty,
		UnitPrice: c.UnitPrice,
		Note:      c.Note,
		Location:  c.Location,
		Threshold: c.Threshold,
		NoLoss:    effectiveComponentNoLoss(lossMode, c.Category, lossCats),
		LossMode:  lossMode,
	}
}

// ListComponents returns components sorted by name, optionally filtered.
func (s *Service) ListComponents(ctx context.Context, query, category string) ([]Component, error) {
	sd, err := loadSettingsData(ctx, s.sql)
	if err != nil {
		return nil, err
	}
	sqlText := `SELECT id, name, footprint, category, aliases, qty, unit_price, note, location, threshold, no_loss, loss_mode FROM components`
	var where []string
	var args []any
	if q := strings.TrimSpace(query); q != "" {
		like := "%" + q + "%"
		where = append(where, `(name LIKE ? OR footprint LIKE ? OR aliases LIKE ? OR location LIKE ?)`)
		args = append(args, like, like, like, like)
	}
	if category != "" {
		where = append(where, `category = ?`)
		args = append(args, category)
	}
	if len(where) > 0 {
		sqlText += ` WHERE ` + strings.Join(where, ` AND `)
	}
	sqlText += ` ORDER BY name`
	rows, err := s.sql.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Component{}
	for rows.Next() {
		c, err := scanComponentRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s.toComponent(c, sd.lossCatSet))
	}
	return out, rows.Err()
}

func normalizeAliases(aliases []string) []string {
	out := []string{}
	for _, a := range aliases {
		if v := strings.TrimSpace(a); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func marshalAliases(aliases []string) string {
	raw, err := json.Marshal(aliases)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func (s *Service) findDuplicate(ctx context.Context, q querier, name, footprint string, exclude int64) (int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, footprint FROM components`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	nn, nf := matching.Norm(name), matching.Norm(footprint)
	for rows.Next() {
		var id int64
		var n, f string
		if err := rows.Scan(&id, &n, &f); err != nil {
			return 0, err
		}
		if id == exclude {
			continue
		}
		if matching.Norm(n) == nn && matching.Norm(f) == nf {
			return id, nil
		}
	}
	return 0, rows.Err()
}

func validateComponentInput(in *ComponentInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Footprint = strings.TrimSpace(in.Footprint)
	in.Note = strings.TrimSpace(in.Note)
	in.Location = strings.TrimSpace(in.Location)
	in.Category = strings.TrimSpace(in.Category)
	if in.Category == "" {
		in.Category = "其他"
	}
	in.Aliases = normalizeAliases(in.Aliases)
	if in.Name == "" {
		return badRequest("名称不能为空")
	}
	if in.UnitPrice < 0 {
		return badRequest("单价不能为负数")
	}
	if in.Threshold != nil && *in.Threshold < 0 {
		return badRequest("预警阈值不能为负数")
	}
	lossMode, err := normalizeInputLossMode(in.LossMode, in.NoLoss)
	if err != nil {
		return err
	}
	in.LossMode = lossMode
	return nil
}

// CreateComponent creates a component and returns its id.
func (s *Service) CreateComponent(ctx context.Context, in ComponentInput) (int64, error) {
	if err := validateComponentInput(&in); err != nil {
		return 0, err
	}
	dup, err := s.findDuplicate(ctx, s.sql, in.Name, in.Footprint, 0)
	if err != nil {
		return 0, err
	}
	if dup > 0 {
		return 0, conflict("已存在相同名称+封装的元件（注意不区分大小写）")
	}
	res, err := s.sql.ExecContext(ctx, `INSERT INTO components(name, footprint, category, aliases, qty, unit_price, note, location, threshold, no_loss, loss_mode)
		VALUES(?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?)`,
		in.Name, in.Footprint, in.Category, marshalAliases(in.Aliases), in.UnitPrice, in.Note, in.Location, in.Threshold, boolInt(in.LossMode == "disabled"), in.LossMode)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateComponent updates component metadata (not stock).
func (s *Service) UpdateComponent(ctx context.Context, id int64, in ComponentInput) error {
	if err := validateComponentInput(&in); err != nil {
		return err
	}
	var exists int64
	if err := s.sql.QueryRowContext(ctx, `SELECT id FROM components WHERE id=?`, id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return notFound("元件不存在")
		}
		return err
	}
	dup, err := s.findDuplicate(ctx, s.sql, in.Name, in.Footprint, id)
	if err != nil {
		return err
	}
	if dup > 0 {
		return conflict("存在相同名称+封装的其它元件")
	}
	_, err = s.sql.ExecContext(ctx, `UPDATE components SET name=?, footprint=?, category=?, aliases=?, unit_price=?, note=?, location=?, threshold=?, no_loss=?, loss_mode=? WHERE id=?`,
		in.Name, in.Footprint, in.Category, marshalAliases(in.Aliases), in.UnitPrice, in.Note, in.Location, in.Threshold, boolInt(in.LossMode == "disabled"), in.LossMode, id)
	return err
}

// DeleteComponent deletes a component and unbinds it from project items.
func (s *Service) DeleteComponent(ctx context.Context, id int64) (int, error) {
	unbound := 0
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		var existing int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM components WHERE id=?`, id).Scan(&existing); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return notFound("元件不存在")
			}
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_items WHERE component_id=?`, id).Scan(&unbound); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE project_items SET component_id=NULL WHERE component_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE project_losses SET component_id=NULL WHERE component_id=?`, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM components WHERE id=?`, id)
		return err
	})
	return unbound, err
}

// AdjustStock applies a manual stock delta atomically.
func (s *Service) AdjustStock(ctx context.Context, id int64, delta int, note string) (int, error) {
	if delta == 0 {
		return 0, badRequest("数量不能为 0")
	}
	newQty := 0
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE components SET qty = qty + ? WHERE id=? AND qty + ? >= 0`, delta, id, delta)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			var qty int
			if err := tx.QueryRowContext(ctx, `SELECT qty FROM components WHERE id=?`, id).Scan(&qty); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return notFound("元件不存在")
				}
				return err
			}
			return badRequest(fmt.Sprintf("库存不足，当前仅 %d", qty))
		}
		if err := tx.QueryRowContext(ctx, `SELECT qty FROM components WHERE id=?`, id).Scan(&newQty); err != nil {
			return err
		}
		typ := "in"
		if delta < 0 {
			typ = "out"
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO stock_logs(component_id, delta, type, note, created_at) VALUES(?, ?, ?, ?, ?)`,
			id, delta, typ, note, now())
		return err
	})
	return newQty, err
}

func nextLocationIn(sd *settingsData, used map[string]bool, category string) string {
	prefix := sd.prefixes[category]
	if prefix == "" {
		prefix = sd.prefixes["其他"]
	}
	if prefix == "" {
		prefix = "X"
	}
	slots := clamp(sd.slots, 1, 999)
	digits := clamp(sd.digits, 1, 4)
	for box := 1; box < 10000; box++ {
		for slot := 1; slot <= slots; slot++ {
			loc := fmt.Sprintf("%s%d-%0*d", prefix, box, digits, slot)
			key := strings.ToLower(loc)
			if !used[key] {
				used[key] = true
				return loc
			}
		}
	}
	return fmt.Sprintf("%s1-%0*d", prefix, digits, 1)
}

func loadUsedLocations(ctx context.Context, q querier) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT location FROM components WHERE location <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	used := map[string]bool{}
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			return nil, err
		}
		used[strings.ToLower(loc)] = true
	}
	return used, rows.Err()
}

// NextLocation returns the smallest free location for a category.
func (s *Service) NextLocation(ctx context.Context, category string) (string, error) {
	sd, err := loadSettingsData(ctx, s.sql)
	if err != nil {
		return "", err
	}
	used, err := loadUsedLocations(ctx, s.sql)
	if err != nil {
		return "", err
	}
	return nextLocationIn(sd, used, category), nil
}

// SuggestAliases returns generated aliases for a value/category.
func (s *Service) SuggestAliases(name, category string) []string {
	return matching.GenAliases(name, category)
}

// ------------------------------------------------------------------- projects

func toProject(p db.Project, loss float64) Project {
	return Project{
		ID:                 p.ID,
		Name:               p.Name,
		Status:             p.Status,
		CreatedAt:          p.CreatedAt,
		BoardCount:         p.BoardCount,
		LossRatio:          p.LossRatio,
		LossRatioEffective: loss,
		NeedsPCB:           p.NeedsPCB.Int() != 0,
		PCBCost:            p.PCBCost,
		NeedsStencil:       p.NeedsStencil.Int() != 0,
		StencilCost:        p.StencilCost,
		OtherCost:          p.OtherCost,
		Revenue:            p.Revenue,
		Note:               p.Note,
		ClosedAt:           p.ClosedAt,
		CompletedAt:        p.CompletedAt,
		ParentProjectID:    p.ParentProjectID,
	}
}

const projectSelectCols = `id, name, status, created_at, board_count, loss_ratio, needs_pcb, pcb_cost,
	needs_stencil, stencil_cost, other_cost, revenue, note, closed_at, completed_at, parent_project_id`

func scanProjectRow(scanner interface{ Scan(...any) error }) (db.Project, error) {
	var p db.Project
	var loss, revenue sql.NullFloat64
	var closedAt, completedAt sql.NullString
	var parent sql.NullInt64
	err := scanner.Scan(&p.ID, &p.Name, &p.Status, &p.CreatedAt, &p.BoardCount, &loss, &p.NeedsPCB, &p.PCBCost,
		&p.NeedsStencil, &p.StencilCost, &p.OtherCost, &revenue, &p.Note, &closedAt, &completedAt, &parent)
	if loss.Valid {
		v := loss.Float64
		p.LossRatio = &v
	}
	if revenue.Valid {
		v := revenue.Float64
		p.Revenue = &v
	}
	if closedAt.Valid {
		v := closedAt.String
		p.ClosedAt = &v
	}
	if completedAt.Valid {
		v := completedAt.String
		p.CompletedAt = &v
	}
	if parent.Valid {
		v := parent.Int64
		p.ParentProjectID = &v
	}
	return p, err
}

func (s *Service) loadProject(ctx context.Context, q querier, id int64) (*db.Project, error) {
	p, err := scanProjectRow(q.QueryRowContext(ctx, `SELECT `+projectSelectCols+` FROM projects WHERE id=?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFound("项目不存在")
		}
		return nil, err
	}
	return &p, nil
}

func effectiveLoss(p *db.Project, defaultLoss float64) float64 {
	if p.LossRatio != nil {
		return *p.LossRatio
	}
	return defaultLoss
}

// ListProjects returns all projects with aggregated costs in one query.
func (s *Service) ListProjects(ctx context.Context) ([]Project, error) {
	sd, err := loadSettingsData(ctx, s.sql)
	if err != nil {
		return nil, err
	}
	rows, err := s.sql.QueryContext(ctx, `SELECT `+projectSelectCols+`,
		COALESCE((SELECT SUM(it.allocated_cost) FROM project_items it WHERE it.project_id=p.id), 0),
		COALESCE((SELECT SUM(x.cost) FROM project_purchases x WHERE x.project_id=p.id), 0),
		COALESCE((SELECT SUM(pl.cost) FROM project_losses pl WHERE pl.project_id=p.id), 0),
		(SELECT COUNT(*) FROM project_items it WHERE it.project_id=p.id),
		(SELECT COUNT(*) FROM projects c WHERE c.parent_project_id=p.id)
		FROM projects p ORDER BY p.created_at DESC, p.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type draftMeta struct {
		idx        int
		boardCount int
		loss       float64
		lossCost   float64
		purchase   float64
		otherCost  float64
	}
	drafts := map[int64]draftMeta{}
	out := []Project{}
	for rows.Next() {
		var p db.Project
		var loss, revenue sql.NullFloat64
		var closedAt, completedAt sql.NullString
		var parent sql.NullInt64
		var allocated, purchase, lossCost float64
		var itemCount, seriesCount int
		if err := rows.Scan(&p.ID, &p.Name, &p.Status, &p.CreatedAt, &p.BoardCount, &loss, &p.NeedsPCB, &p.PCBCost,
			&p.NeedsStencil, &p.StencilCost, &p.OtherCost, &revenue, &p.Note, &closedAt, &completedAt, &parent,
			&allocated, &purchase, &lossCost, &itemCount, &seriesCount); err != nil {
			return nil, err
		}
		if loss.Valid {
			v := loss.Float64
			p.LossRatio = &v
		}
		if revenue.Valid {
			v := revenue.Float64
			p.Revenue = &v
		}
		if closedAt.Valid {
			v := closedAt.String
			p.ClosedAt = &v
		}
		if completedAt.Valid {
			v := completedAt.String
			p.CompletedAt = &v
		}
		if parent.Valid {
			v := parent.Int64
			p.ParentProjectID = &v
		}
		item := toProject(p, effectiveLoss(&p, sd.loss))
		item.AllocatedCost = round2(allocated)
		item.PurchaseCost = round2(purchase)
		item.LossCost = round2(lossCost)
		item.CostTotal = round2(allocated + lossCost + purchase + p.OtherCost)
		item.CostPerBoard = round2(item.CostTotal / float64(maxInt(1, p.BoardCount)))
		item.EstimatedCostTotal = item.CostTotal
		item.EstimatedCostPerBoard = item.CostPerBoard
		if p.Status == "draft" {
			drafts[p.ID] = draftMeta{
				idx: len(out), boardCount: p.BoardCount, loss: item.LossRatioEffective,
				lossCost: lossCost, purchase: purchase, otherCost: p.OtherCost,
			}
		}
		item.ItemCount = itemCount
		item.SeriesCount = seriesCount
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	if len(drafts) > 0 {
		estRows, err := s.sql.QueryContext(ctx, `SELECT it.project_id, it.name, it.footprint, it.designator,
			it.qty_per_board, it.no_loss, c.id, c.unit_price, c.category, c.loss_mode
			FROM project_items it
			JOIN projects p ON p.id = it.project_id
			LEFT JOIN components c ON c.id = it.component_id
			WHERE p.status = 'draft'
			ORDER BY it.id`)
		if err != nil {
			return nil, err
		}
		accumulated := map[int64]float64{}
		for estRows.Next() {
			var pid int64
			var name, footprint, designator string
			var qtyPerBoard int
			var itemNoLoss, cID sql.NullInt64
			var cPrice sql.NullFloat64
			var cCategory, cLossMode sql.NullString
			if err := estRows.Scan(&pid, &name, &footprint, &designator,
				&qtyPerBoard, &itemNoLoss, &cID, &cPrice, &cCategory, &cLossMode); err != nil {
				estRows.Close()
				return nil, err
			}
			meta, ok := drafts[pid]
			if !ok {
				continue
			}
			inferred := matching.InferCategoryWithFootprint(name, footprint, designator)
			noLoss := effectiveItemNoLoss(itemNoLoss, cID.Valid, cLossMode.String, cCategory.String, inferred, sd.lossCatSet)
			itemLoss := meta.loss
			if noLoss {
				itemLoss = 0
			}
			needed := computeNeeded(qtyPerBoard, meta.boardCount, itemLoss)
			if cID.Valid {
				accumulated[pid] += float64(needed) * cPrice.Float64
			}
		}
		if err := estRows.Err(); err != nil {
			estRows.Close()
			return nil, err
		}
		estRows.Close()
		for pid, meta := range drafts {
			estComp := round2(accumulated[pid])
			estTotal := round2(estComp + round2(meta.lossCost) + round2(meta.purchase+meta.otherCost))
			out[meta.idx].EstimatedCostTotal = estTotal
			out[meta.idx].EstimatedCostPerBoard = round2(estTotal / float64(maxInt(1, meta.boardCount)))
		}
	}
	return out, nil
}

// seriesRoot walks parent links safely even when a cycle exists.
func seriesRoot(ctx context.Context, q querier, pid int64) (int64, error) {
	cur := pid
	visited := map[int64]bool{}
	for {
		if visited[cur] {
			return cur, nil
		}
		visited[cur] = true
		var parent sql.NullInt64
		if err := q.QueryRowContext(ctx, `SELECT parent_project_id FROM projects WHERE id=?`, cur).Scan(&parent); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return cur, nil
			}
			return 0, err
		}
		if !parent.Valid || parent.Int64 == 0 {
			return cur, nil
		}
		cur = parent.Int64
	}
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}

func (s *Service) seriesDetail(ctx context.Context, pid, root int64) (ProjectSeries, error) {
	rows, err := s.sql.QueryContext(ctx, `SELECT id, name, status, board_count, revenue, other_cost
		FROM projects WHERE id=? OR parent_project_id=? ORDER BY created_at, id`, root, root)
	if err != nil {
		return ProjectSeries{}, err
	}
	type member struct {
		id         int64
		name       string
		status     string
		boardCount int
		revenue    *float64
		otherCost  float64
	}
	var members []member
	var ids []any
	for rows.Next() {
		var m member
		var revenue sql.NullFloat64
		if err := rows.Scan(&m.id, &m.name, &m.status, &m.boardCount, &revenue, &m.otherCost); err != nil {
			rows.Close()
			return ProjectSeries{}, err
		}
		if revenue.Valid {
			v := revenue.Float64
			m.revenue = &v
		}
		members = append(members, m)
		ids = append(ids, m.id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ProjectSeries{}, err
	}
	rows.Close()

	allocated := map[int64]float64{}
	purchases := map[int64]float64{}
	losses := map[int64]float64{}
	if len(ids) > 0 {
		ph := placeholders(len(ids))
		items, err := s.sql.QueryContext(ctx, `SELECT project_id, COALESCE(SUM(allocated_cost), 0) FROM project_items WHERE project_id IN (`+ph+`) GROUP BY project_id`, ids...)
		if err != nil {
			return ProjectSeries{}, err
		}
		for items.Next() {
			var id int64
			var v float64
			if err := items.Scan(&id, &v); err != nil {
				items.Close()
				return ProjectSeries{}, err
			}
			allocated[id] = v
		}
		items.Close()
		purch, err := s.sql.QueryContext(ctx, `SELECT project_id, COALESCE(SUM(cost), 0) FROM project_purchases WHERE project_id IN (`+ph+`) GROUP BY project_id`, ids...)
		if err != nil {
			return ProjectSeries{}, err
		}
		for purch.Next() {
			var id int64
			var v float64
			if err := purch.Scan(&id, &v); err != nil {
				purch.Close()
				return ProjectSeries{}, err
			}
			purchases[id] = v
		}
		purch.Close()
		lossRows, err := s.sql.QueryContext(ctx, `SELECT project_id, COALESCE(SUM(cost), 0) FROM project_losses WHERE project_id IN (`+ph+`) GROUP BY project_id`, ids...)
		if err != nil {
			return ProjectSeries{}, err
		}
		for lossRows.Next() {
			var id int64
			var v float64
			if err := lossRows.Scan(&id, &v); err != nil {
				lossRows.Close()
				return ProjectSeries{}, err
			}
			losses[id] = v
		}
		lossRows.Close()
	}

	out := ProjectSeries{Root: root, Members: []SeriesMember{}}
	for _, m := range members {
		cost := round2(allocated[m.id] + purchases[m.id] + losses[m.id] + m.otherCost)
		out.Members = append(out.Members, SeriesMember{
			ID: m.id, Name: m.name, Status: m.status, BoardCount: m.boardCount,
			CostTotal: cost, CostPerBoard: round2(cost / float64(maxInt(1, m.boardCount))), Revenue: m.revenue,
		})
		out.TotalCost = round2(out.TotalCost + cost)
		if m.revenue != nil {
			out.TotalRevenue = round2(out.TotalRevenue + *m.revenue)
		}
	}
	out.TotalProfit = round2(out.TotalRevenue - out.TotalCost)
	return out, nil
}

// GetProjectDetail returns the full project view with zero per-item queries.
func (s *Service) GetProjectDetail(ctx context.Context, id int64) (*ProjectDetail, error) {
	sd, err := loadSettingsData(ctx, s.sql)
	if err != nil {
		return nil, err
	}
	p, err := s.loadProject(ctx, s.sql, id)
	if err != nil {
		return nil, err
	}
	loss := effectiveLoss(p, sd.loss)
	project := toProject(*p, loss)

	rows, err := s.sql.QueryContext(ctx, `SELECT it.id, it.component_id, it.name, it.footprint, it.designator,
		it.qty_per_board, it.total_needed, it.occupied, it.bought, it.bought_cost, it.allocated_cost, it.no_loss,
		c.id, c.name, c.footprint, c.qty, c.unit_price, c.no_loss, c.category, c.loss_mode, c.location
		FROM project_items it LEFT JOIN components c ON c.id = it.component_id
		WHERE it.project_id=? ORDER BY it.id`, id)
	if err != nil {
		return nil, err
	}
	items := []ProjectItem{}
	draftRemaining := map[int64]int{}
	costComponents := 0.0
	costBought := 0.0
	estimatedCostComponents := 0.0
	shortageTotal := 0
	for rows.Next() {
		var it ProjectItem
		var componentID, cID sql.NullInt64
		var cName, cFoot sql.NullString
		var cQty sql.NullInt64
		var cPrice sql.NullFloat64
		var itemNoLoss, compNoLoss sql.NullInt64
		var cCategory, cLossMode, cLocation sql.NullString
		if err := rows.Scan(&it.ID, &componentID, &it.Name, &it.Footprint, &it.Designator,
			&it.QtyPerBoard, &it.Needed, &it.Occupied, &it.Bought, &it.BoughtCost, &it.AllocatedCost, &itemNoLoss,
			&cID, &cName, &cFoot, &cQty, &cPrice, &compNoLoss, &cCategory, &cLossMode, &cLocation); err != nil {
			rows.Close()
			return nil, err
		}
		if componentID.Valid {
			v := componentID.Int64
			it.ComponentID = &v
		}
		it.InferredCategory = matching.InferCategoryWithFootprint(it.Name, it.Footprint, it.Designator)
		compLossMode := normalizeLossModeOrDefault(cLossMode.String)
		if project.Status == "draft" {
			it.NoLoss = effectiveItemNoLoss(itemNoLoss, cID.Valid, compLossMode, cCategory.String, it.InferredCategory, sd.lossCatSet)
			itemLoss := loss
			if it.NoLoss {
				itemLoss = 0
			}
			it.Needed = computeNeeded(it.QtyPerBoard, project.BoardCount, itemLoss)
		} else {
			it.NoLoss = itemNoLoss.Valid && itemNoLoss.Int64 != 0
			if it.Needed == 0 {
				itemLoss := loss
				if it.NoLoss {
					itemLoss = 0
				}
				it.Needed = computeNeeded(it.QtyPerBoard, project.BoardCount, itemLoss)
			}
		}
		if project.Status == "draft" {
			if cID.Valid {
				avail, ok := draftRemaining[cID.Int64]
				if !ok {
					avail = maxInt(0, int(cQty.Int64))
				}
				est := min(avail, it.Needed)
				draftRemaining[cID.Int64] = avail - est
				it.EstimatedOccupied = est
				it.Shortage = maxInt(0, it.Needed-est)
			} else {
				it.EstimatedOccupied = 0
				it.Shortage = it.Needed
			}
		} else {
			it.EstimatedOccupied = it.Occupied
			it.Shortage = maxInt(0, it.Needed-it.Occupied)
		}
		shortageTotal += it.Shortage
		costComponents += it.AllocatedCost
		costBought += it.BoughtCost
		if cID.Valid {
			it.Component = &ComponentBrief{
				ID: cID.Int64, Name: cName.String, Footprint: cFoot.String, Category: cCategory.String,
				Qty: int(cQty.Int64), UnitPrice: cPrice.Float64,
				NoLoss:   effectiveComponentNoLoss(compLossMode, cCategory.String, sd.lossCatSet),
				LossMode: compLossMode,
				Location: cLocation.String,
			}
		}
		if project.Status == "draft" {
			if cID.Valid {
				it.EstimatedCost = round2(float64(it.Needed) * cPrice.Float64)
				estimatedCostComponents += float64(it.Needed) * cPrice.Float64
			}
		} else {
			it.EstimatedCost = round2(it.AllocatedCost)
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	purchases, err := s.loadProjectPurchases(ctx, id)
	if err != nil {
		return nil, err
	}
	purchaseCost := 0.0
	have := map[string]bool{}
	for _, x := range purchases {
		have[x.Kind] = true
		purchaseCost += x.Cost
	}
	pending := []PendingPurchase{}
	if project.NeedsPCB && !have["pcb"] {
		pending = append(pending, PendingPurchase{Kind: "pcb", Name: "PCB打板", Qty: maxInt(1, project.BoardCount)})
	}
	if project.NeedsStencil && !have["stencil"] {
		pending = append(pending, PendingPurchase{Kind: "stencil", Name: "钢网", Qty: 1})
	}

	losses, err := loadProjectLosses(ctx, s.sql, id)
	if err != nil {
		return nil, err
	}
	costLosses := 0.0
	for _, l := range losses {
		costLosses += l.Cost
	}
	costLosses = round2(costLosses)

	costComponents = round2(costComponents)
	costBought = round2(costBought)
	costExtra := round2(purchaseCost + p.OtherCost)
	costTotal := round2(costComponents + costLosses + costExtra)
	costPerBoard := round2(costTotal / float64(maxInt(1, p.BoardCount)))

	var estComp, estTotal, estPerBoard float64
	if project.Status == "draft" {
		estComp = round2(estimatedCostComponents)
		estTotal = round2(estComp + costLosses + costExtra)
		estPerBoard = round2(estTotal / float64(maxInt(1, p.BoardCount)))
	} else {
		estComp = costComponents
		estTotal = costTotal
		estPerBoard = costPerBoard
	}

	project.AllocatedCost = costComponents
	project.PurchaseCost = round2(purchaseCost)
	project.LossCost = costLosses
	project.CostTotal = costTotal
	project.CostPerBoard = costPerBoard
	project.EstimatedCostTotal = estTotal
	project.EstimatedCostPerBoard = estPerBoard
	project.ItemCount = len(items)

	root, err := seriesRoot(ctx, s.sql, id)
	if err != nil {
		return nil, err
	}
	series, err := s.seriesDetail(ctx, id, root)
	if err != nil {
		return nil, err
	}
	if len(series.Members) > 0 {
		project.SeriesCount = len(series.Members) - 1
	}

	return &ProjectDetail{
		Project:                 project,
		Items:                   items,
		Purchases:               purchases,
		PendingPurchases:        pending,
		Losses:                  losses,
		Series:                  series,
		CostComponents:          costComponents,
		CostBought:              costBought,
		CostLosses:              costLosses,
		CostExtra:               costExtra,
		CostTotal:               costTotal,
		CostPerBoard:            costPerBoard,
		EstimatedCostComponents: estComp,
		EstimatedCostTotal:      estTotal,
		EstimatedCostPerBoard:   estPerBoard,
		ShortageTotal:           shortageTotal,
	}, nil
}

func (s *Service) loadProjectPurchases(ctx context.Context, pid int64) ([]ProjectPurchase, error) {
	rows, err := s.sql.QueryContext(ctx, `SELECT id, project_id, kind, qty, cost, note, created_at FROM project_purchases WHERE project_id=? ORDER BY id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProjectPurchase{}
	for rows.Next() {
		var x ProjectPurchase
		if err := rows.Scan(&x.ID, &x.ProjectID, &x.Kind, &x.Qty, &x.Cost, &x.Note, &x.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func loadProjectLosses(ctx context.Context, q querier, pid int64) ([]ProjectLoss, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, project_id, component_id, name, footprint, qty, unit_price, cost, deduct_stock, note, created_at
		FROM project_losses WHERE project_id=? ORDER BY id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProjectLoss{}
	for rows.Next() {
		var x ProjectLoss
		var componentID sql.NullInt64
		var deduct int
		if err := rows.Scan(&x.ID, &x.ProjectID, &componentID, &x.Name, &x.Footprint, &x.Qty,
			&x.UnitPrice, &x.Cost, &deduct, &x.Note, &x.CreatedAt); err != nil {
			return nil, err
		}
		if componentID.Valid {
			v := componentID.Int64
			x.ComponentID = &v
		}
		x.DeductStock = deduct != 0
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) validateProjectInput(in *ProjectInput, requireBoard bool) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Note = strings.TrimSpace(in.Note)
	if in.Name == "" {
		return badRequest("项目名称不能为空")
	}
	if requireBoard && in.BoardCount < 1 {
		return badRequest("制作块数需大于 0")
	}
	if in.LossRatio != nil && *in.LossRatio < 0 {
		return badRequest("损耗比不能为负数")
	}
	if in.OtherCost < 0 {
		return badRequest("其他费用不能为负数")
	}
	return nil
}

// CreateProject creates a draft project.
func (s *Service) CreateProject(ctx context.Context, in ProjectInput) (int64, error) {
	if err := s.validateProjectInput(&in, true); err != nil {
		return 0, err
	}
	res, err := s.sql.ExecContext(ctx, `INSERT INTO projects(name, status, created_at, board_count, loss_ratio,
		needs_pcb, pcb_cost, needs_stencil, stencil_cost, other_cost, note)
		VALUES(?, 'draft', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.Name, now(), in.BoardCount, in.LossRatio, boolInt(in.NeedsPCB), in.PCBCost,
		boolInt(in.NeedsStencil), in.StencilCost, in.OtherCost, in.Note)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// UpdateProject updates project fields respecting status locks.
func (s *Service) UpdateProject(ctx context.Context, id int64, in ProjectInput) (*ProjectDetail, error) {
	p, err := s.loadProject(ctx, s.sql, id)
	if err != nil {
		return nil, err
	}
	if err := s.validateProjectInput(&in, p.Status == "draft"); err != nil {
		return nil, err
	}
	boardCount := p.BoardCount
	loss := p.LossRatio
	if p.Status == "draft" {
		boardCount = in.BoardCount
		loss = in.LossRatio
	}
	_, err = s.sql.ExecContext(ctx, `UPDATE projects SET name=?, board_count=?, loss_ratio=?,
		needs_pcb=?, needs_stencil=?, other_cost=?, note=? WHERE id=?`,
		in.Name, boardCount, loss, boolInt(in.NeedsPCB), boolInt(in.NeedsStencil), in.OtherCost, in.Note, id)
	if err != nil {
		return nil, err
	}
	return s.GetProjectDetail(ctx, id)
}

// DeleteProject deletes a draft project that has no re-orders.
func (s *Service) DeleteProject(ctx context.Context, id int64) error {
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.Status != "draft" {
			return badRequest("只有草稿项目可以删除")
		}
		var children int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE parent_project_id=?`, id).Scan(&children); err != nil {
			return err
		}
		if children > 0 {
			return conflict("存在返单项目，不能删除")
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_losses WHERE project_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_purchases WHERE project_id=?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_items WHERE project_id=?`, id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM projects WHERE id=?`, id)
		return err
	})
}

func loadMatchTargets(ctx context.Context, q querier) ([]matching.MatchTarget, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, footprint, aliases FROM components ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []matching.MatchTarget{}
	for rows.Next() {
		var t matching.MatchTarget
		var aliases string
		if err := rows.Scan(&t.ID, &t.Name, &t.Footprint, &aliases); err != nil {
			return nil, err
		}
		if strings.TrimSpace(aliases) != "" {
			_ = json.Unmarshal([]byte(aliases), &t.Aliases)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// UploadBOM parses a BOM and replaces project items (draft only).
func (s *Service) UploadBOM(ctx context.Context, pid int64, filename string, data []byte) (*BOMResult, error) {
	rows, err := bom.Parse(filename, data)
	if err != nil {
		return nil, badRequest("BOM 解析失败：" + err.Error())
	}
	if len(rows) == 0 {
		return nil, badRequest("未能识别出 BOM 数据（需要 Name/数量 等列）")
	}
	result := &BOMResult{Total: len(rows)}
	err = s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "draft" {
			return badRequest("只有草稿项目可以上传 BOM")
		}
		comps, err := loadMatchTargets(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_items WHERE project_id=?`, pid); err != nil {
			return err
		}
		for _, row := range rows {
			cid, _ := matching.FindBestMatch(row.Name, row.Footprint, comps)
			var component any
			if cid > 0 {
				component = cid
				result.Matched++
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO project_items(project_id, component_id, name, footprint, designator, qty_per_board)
				VALUES(?, ?, ?, ?, ?, ?)`, pid, component, row.Name, row.Footprint, row.Designator, row.Qty); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func loadItem(ctx context.Context, q querier, pid, iid int64) (*db.ProjectItem, error) {
	var it db.ProjectItem
	var cid sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT id, project_id, component_id, name, footprint, designator,
		qty_per_board, total_needed, occupied, bought, bought_cost, allocated_cost
		FROM project_items WHERE id=? AND project_id=?`, iid, pid).
		Scan(&it.ID, &it.ProjectID, &cid, &it.Name, &it.Footprint, &it.Designator,
			&it.QtyPerBoard, &it.TotalNeeded, &it.Occupied, &it.Bought, &it.BoughtCost, &it.AllocatedCost)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, notFound("BOM 条目不存在")
		}
		return nil, err
	}
	if cid.Valid {
		v := cid.Int64
		it.ComponentID = &v
	}
	return &it, nil
}

func requireDraft(p *db.Project) error {
	if p.Status != "draft" {
		return badRequest("只有草稿项目可以修改 BOM")
	}
	return nil
}

// BindItem binds/unbinds a project item (draft only).
func (s *Service) BindItem(ctx context.Context, pid, iid, componentID int64) error {
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if err := requireDraft(p); err != nil {
			return err
		}
		if _, err := loadItem(ctx, tx, pid, iid); err != nil {
			return err
		}
		if componentID <= 0 {
			_, err = tx.ExecContext(ctx, `UPDATE project_items SET component_id=NULL WHERE id=?`, iid)
			return err
		}
		var exists int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM components WHERE id=?`, componentID).Scan(&exists); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return notFound("元件不存在")
			}
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE project_items SET component_id=? WHERE id=?`, componentID, iid)
		return err
	})
}

// DeleteItem removes a BOM line (draft only).
func (s *Service) DeleteItem(ctx context.Context, pid, iid int64) error {
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "draft" {
			return badRequest("只有草稿项目可以删除 BOM 行")
		}
		if _, err := loadItem(ctx, tx, pid, iid); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM project_items WHERE id=?`, iid)
		return err
	})
}

func createComponentTx(ctx context.Context, tx *sql.Tx, sd *settingsData, used map[string]bool,
	name, footprint, designator, note string) (int64, string, string, error) {
	category := matching.InferCategoryWithFootprint(name, footprint, designator)
	aliases := matching.GenAliases(name, category)
	location := nextLocationIn(sd, used, category)
	res, err := tx.ExecContext(ctx, `INSERT INTO components(name, footprint, category, aliases, qty, unit_price, note, location, loss_mode)
		VALUES(?, ?, ?, ?, 0, 0, ?, ?, 'default')`,
		name, footprint, category, marshalAliases(aliases), note, location)
	if err != nil {
		return 0, "", "", err
	}
	id, err := res.LastInsertId()
	return id, category, location, err
}

// SetItemLoss sets or clears a draft BOM item's no_loss override.
func (s *Service) SetItemLoss(ctx context.Context, pid, iid int64, noLoss *bool) (*ProjectDetail, error) {
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if err := requireDraft(p); err != nil {
			return err
		}
		if _, err := loadItem(ctx, tx, pid, iid); err != nil {
			return err
		}
		if noLoss == nil {
			_, err = tx.ExecContext(ctx, `UPDATE project_items SET no_loss=NULL WHERE id=?`, iid)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE project_items SET no_loss=? WHERE id=?`, boolInt(*noLoss), iid)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetProjectDetail(ctx, pid)
}

// CreateComponentForItem creates a component from explicit input and binds it to a draft BOM item.
func (s *Service) CreateComponentForItem(ctx context.Context, pid, iid int64, in ComponentInput) (*CreatedComponentResult, error) {
	out := &CreatedComponentResult{}
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if err := requireDraft(p); err != nil {
			return err
		}
		if _, err := loadItem(ctx, tx, pid, iid); err != nil {
			return err
		}
		if err := validateComponentInput(&in); err != nil {
			return err
		}
		dup, err := s.findDuplicate(ctx, tx, in.Name, in.Footprint, 0)
		if err != nil {
			return err
		}
		if dup > 0 {
			return conflict("已存在相同名称+封装的元件（注意不区分大小写）")
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO components(name, footprint, category, aliases, qty, unit_price, note, location, threshold, no_loss, loss_mode)
			VALUES(?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?)`,
			in.Name, in.Footprint, in.Category, marshalAliases(in.Aliases), in.UnitPrice, in.Note, in.Location, in.Threshold, boolInt(in.LossMode == "disabled"), in.LossMode)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE project_items SET component_id=?, no_loss=NULL WHERE id=?`, id, iid); err != nil {
			return err
		}
		out.ComponentID = id
		out.Category = in.Category
		out.Location = in.Location
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// NewComponentFromItem creates (or reuses) a component for one BOM line.
func (s *Service) NewComponentFromItem(ctx context.Context, pid, iid int64) (*CreatedComponentResult, error) {
	out := &CreatedComponentResult{}
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if err := requireDraft(p); err != nil {
			return err
		}
		it, err := loadItem(ctx, tx, pid, iid)
		if err != nil {
			return err
		}
		out.Category = matching.InferCategoryWithFootprint(it.Name, it.Footprint, it.Designator)
		dup, err := s.findDuplicate(ctx, tx, it.Name, it.Footprint, 0)
		if err != nil {
			return err
		}
		if dup > 0 {
			out.ComponentID = dup
			_, err = tx.ExecContext(ctx, `UPDATE project_items SET component_id=? WHERE id=?`, dup, iid)
			return err
		}
		sd, err := loadSettingsData(ctx, tx)
		if err != nil {
			return err
		}
		used, err := loadUsedLocations(ctx, tx)
		if err != nil {
			return err
		}
		id, category, location, err := createComponentTx(ctx, tx, sd, used, it.Name, it.Footprint, it.Designator, "从BOM创建")
		if err != nil {
			return err
		}
		out.ComponentID = id
		out.Category = category
		out.Location = location
		_, err = tx.ExecContext(ctx, `UPDATE project_items SET component_id=? WHERE id=?`, id, iid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CreateMissingComponents creates and binds all unbound items in one transaction.
func (s *Service) CreateMissingComponents(ctx context.Context, pid int64) (*MissingResult, error) {
	out := &MissingResult{}
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if err := requireDraft(p); err != nil {
			return err
		}
		sd, err := loadSettingsData(ctx, tx)
		if err != nil {
			return err
		}
		used, err := loadUsedLocations(ctx, tx)
		if err != nil {
			return err
		}
		existing, err := loadExistingComponentKeys(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, name, footprint, designator FROM project_items
			WHERE project_id=? AND component_id IS NULL ORDER BY id`, pid)
		if err != nil {
			return err
		}
		type pending struct {
			id         int64
			name       string
			footprint  string
			designator string
		}
		var items []pending
		for rows.Next() {
			var it pending
			if err := rows.Scan(&it.id, &it.name, &it.footprint, &it.designator); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, it := range items {
			key := componentKey(it.name, it.footprint)
			cid := existing[key]
			if cid == 0 {
				newID, _, _, err := createComponentTx(ctx, tx, sd, used, it.name, it.footprint, it.designator, "从BOM创建")
				if err != nil {
					return err
				}
				cid = newID
				existing[key] = cid
				out.Created++
			}
			if _, err := tx.ExecContext(ctx, `UPDATE project_items SET component_id=? WHERE id=?`, cid, it.id); err != nil {
				return err
			}
			out.Bound++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func componentKey(name, footprint string) string {
	return matching.Norm(name) + "\x00" + matching.Norm(footprint)
}

func loadExistingComponentKeys(ctx context.Context, q querier) (map[string]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, footprint FROM components ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id int64
		var name, footprint string
		if err := rows.Scan(&id, &name, &footprint); err != nil {
			return nil, err
		}
		key := componentKey(name, footprint)
		if _, ok := out[key]; !ok {
			out[key] = id
		}
	}
	return out, rows.Err()
}

// RematchItems re-runs matching on unbound items (draft only).
func (s *Service) RematchItems(ctx context.Context, pid int64) (*RematchResult, error) {
	out := &RematchResult{}
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if err := requireDraft(p); err != nil {
			return err
		}
		comps, err := loadMatchTargets(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, name, footprint FROM project_items
			WHERE project_id=? AND component_id IS NULL ORDER BY id`, pid)
		if err != nil {
			return err
		}
		type pending struct {
			id        int64
			name      string
			footprint string
		}
		var items []pending
		for rows.Next() {
			var it pending
			if err := rows.Scan(&it.id, &it.name, &it.footprint); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		out.Remaining = len(items)
		for _, it := range items {
			cid, _ := matching.FindBestMatch(it.name, it.footprint, comps)
			if cid == 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE project_items SET component_id=? WHERE id=?`, cid, it.id); err != nil {
				return err
			}
			out.Matched++
			out.Remaining--
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ConfirmProject occupies stock and moves a draft project to in_progress.
func (s *Service) ConfirmProject(ctx context.Context, pid int64) (*ProjectDetail, error) {
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "draft" {
			return badRequest("只有草稿项目可以确认")
		}
		sd, err := loadSettingsData(ctx, tx)
		if err != nil {
			return err
		}
		loss := effectiveLoss(p, sd.loss)
		rows, err := tx.QueryContext(ctx, `SELECT id, component_id, name, footprint, designator, qty_per_board, no_loss FROM project_items WHERE project_id=? ORDER BY id`, pid)
		if err != nil {
			return err
		}
		type pending struct {
			id          int64
			componentID sql.NullInt64
			name        string
			footprint   string
			designator  string
			qtyPerBoard int
			noLoss      sql.NullInt64
		}
		var items []pending
		for rows.Next() {
			var it pending
			if err := rows.Scan(&it.id, &it.componentID, &it.name, &it.footprint, &it.designator, &it.qtyPerBoard, &it.noLoss); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(items) == 0 {
			return badRequest("项目还没有 BOM 条目")
		}
		for _, it := range items {
			if !it.componentID.Valid {
				return badRequest(fmt.Sprintf("存在未匹配元件：%s，请先在列表中绑定", it.name))
			}
		}
		for _, it := range items {
			var qty int
			var price float64
			var compCategory, compLossMode string
			if err := tx.QueryRowContext(ctx, `SELECT qty, unit_price, category, loss_mode FROM components WHERE id=?`, it.componentID.Int64).Scan(&qty, &price, &compCategory, &compLossMode); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return badRequest(fmt.Sprintf("元件已删除：%s", it.name))
				}
				return err
			}
			noLoss := effectiveItemNoLoss(it.noLoss, true, compLossMode, compCategory,
				matching.InferCategoryWithFootprint(it.name, it.footprint, it.designator), sd.lossCatSet)
			itemLoss := loss
			if noLoss {
				itemLoss = 0
			}
			need := computeNeeded(it.qtyPerBoard, p.BoardCount, itemLoss)
			take := min(qty, need)
			if _, err := tx.ExecContext(ctx, `UPDATE components SET qty = qty - ? WHERE id=?`, take, it.componentID.Int64); err != nil {
				return err
			}
			allocated := round4(float64(take) * price)
			if _, err := tx.ExecContext(ctx, `UPDATE project_items SET total_needed=?, occupied=?, allocated_cost=?, no_loss=? WHERE id=?`,
				need, take, allocated, boolInt(noLoss), it.id); err != nil {
				return err
			}
			if take > 0 {
				if _, err := tx.ExecContext(ctx, `INSERT INTO stock_logs(component_id, delta, type, project_id, note, created_at)
					VALUES(?, ?, 'occupy', ?, '项目占用', ?)`, it.componentID.Int64, -take, pid, now()); err != nil {
					return err
				}
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE projects SET status='in_progress' WHERE id=?`, pid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetProjectDetail(ctx, pid)
}

// PurchaseItems records purchases, auto-covering shortages.
func (s *Service) PurchaseItems(ctx context.Context, pid int64, in PurchaseInput) (*ProjectDetail, error) {
	if len(in.Items) == 0 {
		return nil, badRequest("没有购买条目")
	}
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "in_progress" && p.Status != "completed" {
			return badRequest("当前状态不允许采购")
		}
		for _, input := range in.Items {
			if input.Qty <= 0 {
				return badRequest("购买数量需要为正数")
			}
			if input.UnitPrice < 0 {
				return badRequest("单价不能为负数")
			}
			var itemID, componentID sql.NullInt64
			var needed, occupied int
			if err := tx.QueryRowContext(ctx, `SELECT id, component_id, total_needed, occupied FROM project_items WHERE id=? AND project_id=?`,
				input.ItemID, pid).Scan(&itemID, &componentID, &needed, &occupied); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return notFound("BOM 条目不存在")
				}
				return err
			}
			if !componentID.Valid {
				return badRequest("该条目未绑定元件，无法采购")
			}
			shortage := maxInt(0, needed-occupied)
			cover := min(input.Qty, shortage)
			net := input.Qty - cover
			if net > 0 {
				var compQty int
				var compPrice float64
				if err := tx.QueryRowContext(ctx, `SELECT qty, unit_price FROM components WHERE id=?`, componentID.Int64).Scan(&compQty, &compPrice); err != nil {
					return err
				}
				newPrice := compPrice
				if input.UnitPrice > 0 {
					if compQty <= 0 || compPrice <= 0 {
						newPrice = input.UnitPrice
					} else {
						newPrice = (float64(compQty)*compPrice + float64(net)*input.UnitPrice) / float64(compQty+net)
					}
				}
				if _, err := tx.ExecContext(ctx, `UPDATE components SET qty = qty + ?, unit_price = ? WHERE id=?`,
					net, newPrice, componentID.Int64); err != nil {
					return err
				}
			}
			if cover > 0 {
				if _, err := tx.ExecContext(ctx, `UPDATE project_items SET occupied = occupied + ?, allocated_cost = allocated_cost + ? WHERE id=?`,
					cover, float64(cover)*input.UnitPrice, itemID.Int64); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO stock_logs(component_id, delta, type, project_id, note, created_at)
					VALUES(?, ?, 'occupy', ?, '采购自动补齐缺件', ?)`, componentID.Int64, -cover, pid, now()); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE project_items SET bought = bought + ?, bought_cost = bought_cost + ? WHERE id=?`,
				input.Qty, float64(input.Qty)*input.UnitPrice, itemID.Int64); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO stock_logs(component_id, delta, type, project_id, note, created_at)
				VALUES(?, ?, 'purchase', ?, '项目采购', ?)`, componentID.Int64, input.Qty, pid, now()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetProjectDetail(ctx, pid)
}

// CompleteProject marks a fully occupied in-progress project as completed.
func (s *Service) CompleteProject(ctx context.Context, pid int64) (*ProjectDetail, error) {
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "in_progress" {
			return badRequest("仅进行中的项目可以完成")
		}
		var bad int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_items WHERE project_id=? AND total_needed > occupied`, pid).Scan(&bad); err != nil {
			return err
		}
		if bad > 0 {
			return badRequest(fmt.Sprintf("仍有 %d 种元件缺件未补齐，不能标记为已完成", bad))
		}
		_, err = tx.ExecContext(ctx, `UPDATE projects SET status='completed', completed_at=? WHERE id=?`, now(), pid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetProjectDetail(ctx, pid)
}

// CloseProject returns occupied stock and deletes the in-progress project.
func (s *Service) CloseProject(ctx context.Context, pid int64) error {
	return s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "in_progress" {
			return badRequest("只有「进行中」的项目可以关闭（关闭会退回元件并删除项目）")
		}
		rows, err := tx.QueryContext(ctx, `SELECT component_id, occupied FROM project_items WHERE project_id=?`, pid)
		if err != nil {
			return err
		}
		type occupiedItem struct {
			componentID int64
			occupied    int
		}
		var items []occupiedItem
		for rows.Next() {
			var cid sql.NullInt64
			var occupied int
			if err := rows.Scan(&cid, &occupied); err != nil {
				rows.Close()
				return err
			}
			if cid.Valid && occupied > 0 {
				items = append(items, occupiedItem{componentID: cid.Int64, occupied: occupied})
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, it := range items {
			var exists int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM components WHERE id=?`, it.componentID).Scan(&exists); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE components SET qty = qty + ? WHERE id=?`, it.occupied, it.componentID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO stock_logs(component_id, delta, type, project_id, note, created_at)
				VALUES(?, ?, 'return', ?, '项目关闭退回', ?)`, it.componentID, it.occupied, pid, now()); err != nil {
				return err
			}
		}
		lossRows, err := tx.QueryContext(ctx, `SELECT component_id, qty FROM project_losses
			WHERE project_id=? AND deduct_stock != 0 AND component_id IS NOT NULL AND qty > 0`, pid)
		if err != nil {
			return err
		}
		type occupiedLoss struct {
			componentID int64
			qty         int
		}
		var lossItems []occupiedLoss
		for lossRows.Next() {
			var cid sql.NullInt64
			var qty int
			if err := lossRows.Scan(&cid, &qty); err != nil {
				lossRows.Close()
				return err
			}
			if cid.Valid && qty > 0 {
				lossItems = append(lossItems, occupiedLoss{componentID: cid.Int64, qty: qty})
			}
		}
		if err := lossRows.Err(); err != nil {
			lossRows.Close()
			return err
		}
		lossRows.Close()
		for _, it := range lossItems {
			var exists int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM components WHERE id=?`, it.componentID).Scan(&exists); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE components SET qty = qty + ? WHERE id=?`, it.qty, it.componentID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO stock_logs(component_id, delta, type, project_id, note, created_at)
				VALUES(?, ?, 'return', ?, '项目关闭退回额外损耗', ?)`, it.componentID, it.qty, pid, now()); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_losses WHERE project_id=?`, pid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_purchases WHERE project_id=?`, pid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM project_items WHERE project_id=?`, pid); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM projects WHERE id=?`, pid)
		return err
	})
}

// AddProjectLoss records an extra loss (stock-backed or custom) on a
// non-draft project and returns the refreshed detail.
func (s *Service) AddProjectLoss(ctx context.Context, pid int64, in ProjectLossInput) (*ProjectDetail, error) {
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "in_progress" && p.Status != "completed" {
			return badRequest("草稿项目不能记录额外损耗，请先确认项目")
		}
		if in.Qty <= 0 {
			return badRequest("数量需要为正数")
		}
		note := strings.TrimSpace(in.Note)
		if in.ComponentID != nil && *in.ComponentID > 0 {
			cid := *in.ComponentID
			var compName, compFootprint string
			var compQty int
			var compPrice float64
			if err := tx.QueryRowContext(ctx, `SELECT name, footprint, qty, unit_price FROM components WHERE id=?`, cid).
				Scan(&compName, &compFootprint, &compQty, &compPrice); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return notFound("元件不存在")
				}
				return err
			}
			if strings.TrimSpace(in.Name) == "" {
				in.Name = compName
			}
			if strings.TrimSpace(in.Footprint) == "" {
				in.Footprint = compFootprint
			}
			var unitPrice, cost float64
			if in.Cost != nil {
				if *in.Cost < 0 {
					return badRequest("费用不能为负数")
				}
				cost = round2(*in.Cost)
				if in.UnitPrice != nil && *in.UnitPrice >= 0 {
					unitPrice = *in.UnitPrice
				} else {
					unitPrice = round4(cost / float64(in.Qty))
				}
			} else {
				if in.UnitPrice != nil {
					if *in.UnitPrice < 0 {
						return badRequest("单价不能为负数")
					}
					unitPrice = *in.UnitPrice
				} else {
					unitPrice = compPrice
				}
				cost = round2(float64(in.Qty) * unitPrice)
			}
			if in.DeductStock {
				res, err := tx.ExecContext(ctx, `UPDATE components SET qty = qty - ? WHERE id=? AND qty >= ?`, in.Qty, cid, in.Qty)
				if err != nil {
					return err
				}
				n, err := res.RowsAffected()
				if err != nil {
					return err
				}
				if n == 0 {
					return badRequest(fmt.Sprintf("库存不足，当前仅 %d（可取消勾选「扣减库存」仅记费用）", compQty))
				}
				logNote := "项目额外损耗"
				if note != "" {
					logNote = "项目额外损耗：" + note
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO stock_logs(component_id, delta, type, project_id, note, created_at)
					VALUES(?, ?, 'loss', ?, ?, ?)`, cid, -in.Qty, pid, logNote, now()); err != nil {
					return err
				}
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO project_losses(project_id, component_id, name, footprint, qty, unit_price, cost, deduct_stock, note, created_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				pid, cid, in.Name, in.Footprint, in.Qty, unitPrice, cost, boolInt(in.DeductStock), note, now())
			return err
		}

		in.ComponentID = nil
		in.DeductStock = false
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" {
			return badRequest("损耗名称不能为空")
		}
		var unitPrice, cost float64
		if in.Cost != nil {
			if *in.Cost < 0 {
				return badRequest("费用不能为负数")
			}
			cost = round2(*in.Cost)
			unitPrice = round4(cost / float64(in.Qty))
		} else if in.UnitPrice != nil {
			if *in.UnitPrice < 0 {
				return badRequest("单价不能为负数")
			}
			unitPrice = *in.UnitPrice
			cost = round2(float64(in.Qty) * unitPrice)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO project_losses(project_id, component_id, name, footprint, qty, unit_price, cost, deduct_stock, note, created_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			pid, nil, in.Name, in.Footprint, in.Qty, unitPrice, cost, 0, note, now())
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetProjectDetail(ctx, pid)
}

// DeleteProjectLoss removes an extra loss, returning stock when it was
// deducted from a component.
func (s *Service) DeleteProjectLoss(ctx context.Context, pid, lid int64) (*ProjectDetail, error) {
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "in_progress" && p.Status != "completed" {
			return badRequest("草稿项目不能删除额外损耗")
		}
		var componentID sql.NullInt64
		var qty, deduct int
		if err := tx.QueryRowContext(ctx, `SELECT component_id, qty, deduct_stock FROM project_losses WHERE id=? AND project_id=?`, lid, pid).
			Scan(&componentID, &qty, &deduct); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return notFound("额外损耗记录不存在")
			}
			return err
		}
		if deduct != 0 && componentID.Valid && qty > 0 {
			var exists int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM components WHERE id=?`, componentID.Int64).Scan(&exists); err != nil {
				if !errors.Is(err, sql.ErrNoRows) {
					return err
				}
			} else {
				if _, err := tx.ExecContext(ctx, `UPDATE components SET qty = qty + ? WHERE id=?`, qty, componentID.Int64); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO stock_logs(component_id, delta, type, project_id, note, created_at)
					VALUES(?, ?, 'return', ?, '撤销额外损耗退回', ?)`, componentID.Int64, qty, pid, now()); err != nil {
					return err
				}
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM project_losses WHERE id=?`, lid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetProjectDetail(ctx, pid)
}

// CloneProject creates a draft re-order from a completed project.
func (s *Service) CloneProject(ctx context.Context, pid int64, in CloneInput) (int64, string, error) {
	var newID int64
	var newName string
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "completed" {
			return badRequest("只有已完成的项目可以返单")
		}
		root, err := seriesRoot(ctx, tx, pid)
		if err != nil {
			return err
		}
		var childCount int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE parent_project_id=?`, root).Scan(&childCount); err != nil {
			return err
		}
		needsPCB := p.NeedsPCB.Int() != 0
		needsStencil := p.NeedsStencil.Int() != 0
		if in.NeedsPCB != nil {
			needsPCB = *in.NeedsPCB
		}
		if in.NeedsStencil != nil {
			needsStencil = *in.NeedsStencil
		}
		boardCount := in.BoardCount
		if boardCount < 1 {
			boardCount = 1
		}
		newName = fmt.Sprintf("%s · 返单%d", p.Name, childCount+1)
		res, err := tx.ExecContext(ctx, `INSERT INTO projects(name, status, created_at, board_count, loss_ratio,
			needs_pcb, pcb_cost, needs_stencil, stencil_cost, other_cost, note, parent_project_id)
			VALUES(?, 'draft', ?, ?, ?, ?, 0, ?, 0, ?, ?, ?)`,
			newName, now(), boardCount, p.LossRatio, boolInt(needsPCB), boolInt(needsStencil), p.OtherCost, p.Note, root)
		if err != nil {
			return err
		}
		newID, err = res.LastInsertId()
		if err != nil {
			return err
		}
		componentIDs, err := loadComponentIDSet(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT component_id, name, footprint, designator, qty_per_board, no_loss
			FROM project_items WHERE project_id=? ORDER BY id`, pid)
		if err != nil {
			return err
		}
		type copyItem struct {
			componentID sql.NullInt64
			name        string
			footprint   string
			designator  string
			qtyPerBoard int
			noLoss      sql.NullInt64
		}
		var items []copyItem
		for rows.Next() {
			var it copyItem
			if err := rows.Scan(&it.componentID, &it.name, &it.footprint, &it.designator, &it.qtyPerBoard, &it.noLoss); err != nil {
				rows.Close()
				return err
			}
			items = append(items, it)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, it := range items {
			var component any
			if it.componentID.Valid && componentIDs[it.componentID.Int64] {
				component = it.componentID.Int64
			}
			var noLoss any
			if it.noLoss.Valid {
				noLoss = it.noLoss.Int64
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO project_items(project_id, component_id, name, footprint, designator, qty_per_board, no_loss)
				VALUES(?, ?, ?, ?, ?, ?, ?)`, newID, component, it.name, it.footprint, it.designator, it.qtyPerBoard, noLoss); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, "", err
	}
	return newID, newName, nil
}

func loadComponentIDSet(ctx context.Context, q querier) (map[int64]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT id FROM components`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// SetRevenue updates project revenue for in-progress/completed projects.
func (s *Service) SetRevenue(ctx context.Context, pid int64, revenue *float64) (*ProjectDetail, error) {
	if revenue != nil && *revenue < 0 {
		return nil, badRequest("收益不能为负数")
	}
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "in_progress" && p.Status != "completed" {
			return badRequest("当前状态不可填写收益")
		}
		_, err = tx.ExecContext(ctx, `UPDATE projects SET revenue=? WHERE id=?`, revenue, pid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetProjectDetail(ctx, pid)
}

// SaveProjectPurchase records/updates a PCB or stencil purchase.
func (s *Service) SaveProjectPurchase(ctx context.Context, pid int64, in ExtraPurchaseInput) (*ProjectDetail, error) {
	if in.Kind != "pcb" && in.Kind != "stencil" {
		return nil, badRequest("kind 必须是 pcb 或 stencil")
	}
	if in.Qty <= 0 {
		return nil, badRequest("数量需要为正数")
	}
	if in.Cost < 0 {
		return nil, badRequest("成本不能为负数")
	}
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		p, err := s.loadProject(ctx, tx, pid)
		if err != nil {
			return err
		}
		if p.Status != "in_progress" && p.Status != "completed" {
			return badRequest("当前状态不允许记录采购")
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO project_purchases(project_id, kind, qty, cost, note, created_at)
			VALUES(?, ?, ?, ?, ?, ?)
			ON CONFLICT(project_id, kind) DO UPDATE SET
				qty=excluded.qty, cost=excluded.cost, note=excluded.note, created_at=excluded.created_at`,
			pid, in.Kind, in.Qty, in.Cost, strings.TrimSpace(in.Note), now())
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetProjectDetail(ctx, pid)
}

// --------------------------------------------------------------------- logs

// ListLogs returns paged stock logs.
func (s *Service) ListLogs(ctx context.Context, componentID int64, typ string, limit, offset int) (*LogPage, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	var where []string
	var args []any
	if componentID > 0 {
		where = append(where, `l.component_id = ?`)
		args = append(args, componentID)
	}
	if typ != "" {
		where = append(where, `l.type = ?`)
		args = append(args, typ)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = ` WHERE ` + strings.Join(where, ` AND `)
	}
	var total int
	if err := s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM stock_logs l`+whereSQL, args...).Scan(&total); err != nil {
		return nil, err
	}
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.sql.QueryContext(ctx, `SELECT l.id, l.component_id, l.delta, l.type, l.project_id, l.note, l.created_at,
		c.name, c.footprint, p.name
		FROM stock_logs l
		LEFT JOIN components c ON c.id = l.component_id
		LEFT JOIN projects p ON p.id = l.project_id`+whereSQL+`
		ORDER BY l.id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []StockLog{}
	for rows.Next() {
		var l StockLog
		var projectID sql.NullInt64
		var cName, cFoot, pName sql.NullString
		if err := rows.Scan(&l.ID, &l.ComponentID, &l.Delta, &l.Type, &projectID, &l.Note, &l.CreatedAt,
			&cName, &cFoot, &pName); err != nil {
			return nil, err
		}
		if projectID.Valid {
			v := projectID.Int64
			l.ProjectID = &v
		}
		l.CName = cName.String
		l.CFoot = cFoot.String
		l.PName = pName.String
		items = append(items, l)
	}
	return &LogPage{Items: items, Total: total}, rows.Err()
}

// ---------------------------------------------------------------- purchases

// ListPurchases returns all PCB/stencil purchases.
func (s *Service) ListPurchases(ctx context.Context) ([]PurchaseRow, error) {
	rows, err := s.sql.QueryContext(ctx, `SELECT x.id, x.project_id, x.kind, x.qty, x.cost, x.note, x.created_at,
		p.name, p.status
		FROM project_purchases x JOIN projects p ON p.id = x.project_id ORDER BY x.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PurchaseRow{}
	for rows.Next() {
		var x PurchaseRow
		if err := rows.Scan(&x.ID, &x.ProjectID, &x.Kind, &x.Qty, &x.Cost, &x.Note, &x.CreatedAt, &x.PName, &x.PStatus); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ListPendingPurchases returns pending PCB/stencil purchases in one query.
func (s *Service) ListPendingPurchases(ctx context.Context) ([]PendingPurchaseRow, error) {
	rows, err := s.sql.QueryContext(ctx, `SELECT p.id, p.name, k.kind,
		CASE WHEN k.kind='pcb' THEN (CASE WHEN p.board_count > 1 THEN p.board_count ELSE 1 END) ELSE 1 END
		FROM projects p
		JOIN (SELECT 'pcb' AS kind UNION ALL SELECT 'stencil' AS kind) k
		LEFT JOIN project_purchases x ON x.project_id = p.id AND x.kind = k.kind
		WHERE p.status IN ('in_progress','completed') AND x.id IS NULL
			AND ((k.kind='pcb' AND p.needs_pcb=1) OR (k.kind='stencil' AND p.needs_stencil=1))
		ORDER BY p.id, k.kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PendingPurchaseRow{}
	for rows.Next() {
		var x PendingPurchaseRow
		if err := rows.Scan(&x.ProjectID, &x.ProjectName, &x.Kind, &x.Qty); err != nil {
			return nil, err
		}
		if x.Kind == "pcb" {
			x.Name = "PCB打板"
		} else {
			x.Name = "钢网"
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ListShortages returns all project items still short of parts.
func (s *Service) ListShortages(ctx context.Context) ([]ShortageRow, error) {
	rows, err := s.sql.QueryContext(ctx, `SELECT it.id, it.project_id, p.name, it.component_id, it.name, it.footprint,
		it.designator, it.total_needed, it.occupied, it.bought, it.total_needed - it.occupied,
		COALESCE(c.unit_price, 0)
		FROM project_items it JOIN projects p ON p.id = it.project_id
		LEFT JOIN components c ON c.id = it.component_id
		WHERE p.status IN ('in_progress','completed') AND it.total_needed > it.occupied
		ORDER BY p.id, it.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ShortageRow{}
	for rows.Next() {
		var x ShortageRow
		var componentID sql.NullInt64
		if err := rows.Scan(&x.ItemID, &x.ProjectID, &x.ProjectName, &componentID, &x.Name, &x.Footprint,
			&x.Designator, &x.Needed, &x.Occupied, &x.Bought, &x.Shortage, &x.ComponentUnitPrice); err != nil {
			return nil, err
		}
		if componentID.Valid {
			v := componentID.Int64
			x.ComponentID = &v
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// -------------------------------------------------------------------- stats

func normalizeRange(v int) int {
	switch v {
	case 7, 30, 90, 365:
		return v
	default:
		return 30
	}
}

// StatsOverview computes the dashboard in a fixed number of queries.
func (s *Service) StatsOverview(ctx context.Context, rangeDays int) (*StatsOverview, error) {
	rangeDays = normalizeRange(rangeDays)
	out := &StatsOverview{
		ByCategory:        []CategoryStat{},
		StockState:        map[string]int{"ok": 0, "warn": 0, "out": 0},
		WarningComponents: []WarningComponent{},
		StockTrend:        []TrendPoint{},
		TopConsumed:       []TopConsumed{},
		TopAllocatedCost:  []TopCost{},
		TopCost:           []TopCost{},
		TopBoughtCost:     []TopCost{},
		Trend:             []MonthlyTrend{},
		ProjectCounts:     map[string]int{"draft": 0, "in_progress": 0, "completed": 0},
		TrendRange:        rangeDays,
	}

	if err := s.sql.QueryRowContext(ctx, `SELECT COALESCE(SUM(qty), 0), COUNT(*), COALESCE(SUM(qty * unit_price), 0) FROM components`).
		Scan(&out.InventoryQty, &out.InventoryCount, &out.InventoryValue); err != nil {
		return nil, err
	}
	out.InventoryValue = round2(out.InventoryValue)

	cats, err := s.sql.QueryContext(ctx, `SELECT category, COUNT(*), COALESCE(SUM(qty), 0) FROM components GROUP BY category ORDER BY 3 DESC`)
	if err != nil {
		return nil, err
	}
	for cats.Next() {
		var c CategoryStat
		if err := cats.Scan(&c.Category, &c.Count, &c.Qty); err != nil {
			cats.Close()
			return nil, err
		}
		out.ByCategory = append(out.ByCategory, c)
	}
	if err := cats.Err(); err != nil {
		cats.Close()
		return nil, err
	}
	cats.Close()

	projCounts, err := s.sql.QueryContext(ctx, `SELECT status, COUNT(*) FROM projects GROUP BY status`)
	if err != nil {
		return nil, err
	}
	for projCounts.Next() {
		var status string
		var n int
		if err := projCounts.Scan(&status, &n); err != nil {
			projCounts.Close()
			return nil, err
		}
		out.ProjectCounts[status] = n
	}
	if err := projCounts.Err(); err != nil {
		projCounts.Close()
		return nil, err
	}
	projCounts.Close()

	if err := s.sql.QueryRowContext(ctx, `SELECT COALESCE(SUM(it.occupied), 0) FROM project_items it
		JOIN projects p ON p.id = it.project_id WHERE p.status='in_progress'`).Scan(&out.Occupied); err != nil {
		return nil, err
	}
	if err := s.sql.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT SUM(it.total_needed) FROM project_items it
			JOIN projects p ON p.id = it.project_id WHERE p.status='completed'), 0)
		+ COALESCE((SELECT SUM(pl.qty) FROM project_losses pl
			JOIN projects p ON p.id = pl.project_id WHERE p.status='completed' AND pl.deduct_stock=1), 0)`).
		Scan(&out.Consumed); err != nil {
		return nil, err
	}

	costQuery := func(statusCond string) (float64, error) {
		var v float64
		err := s.sql.QueryRowContext(ctx, `SELECT COALESCE(SUM(
			COALESCE((SELECT SUM(it.allocated_cost) FROM project_items it WHERE it.project_id=p.id), 0)
			+ COALESCE((SELECT SUM(pl.cost) FROM project_losses pl WHERE pl.project_id=p.id), 0)
			+ COALESCE((SELECT SUM(x.cost) FROM project_purchases x WHERE x.project_id=p.id), 0)
			+ p.other_cost), 0)
			FROM projects p WHERE `+statusCond).Scan(&v)
		return v, err
	}
	if out.CostActive, err = costQuery(`p.status IN ('in_progress','completed')`); err != nil {
		return nil, err
	}
	if out.CostCompleted, err = costQuery(`p.status='completed'`); err != nil {
		return nil, err
	}
	out.CostActive = round2(out.CostActive)
	out.CostCompleted = round2(out.CostCompleted)

	if err := s.sql.QueryRowContext(ctx, `SELECT COALESCE(SUM(revenue), 0) FROM projects
		WHERE status='completed' AND revenue IS NOT NULL`).Scan(&out.Revenue); err != nil {
		return nil, err
	}
	out.Revenue = round2(out.Revenue)
	out.Profit = round2(out.Revenue - out.CostCompleted)

	if err := s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects p
		WHERE p.status IN ('in_progress','completed') AND p.needs_pcb=1
		AND NOT EXISTS (SELECT 1 FROM project_purchases x WHERE x.project_id=p.id AND x.kind='pcb')`).Scan(&out.PendingPCB); err != nil {
		return nil, err
	}
	if err := s.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects p
		WHERE p.status IN ('in_progress','completed') AND p.needs_stencil=1
		AND NOT EXISTS (SELECT 1 FROM project_purchases x WHERE x.project_id=p.id AND x.kind='stencil')`).Scan(&out.PendingStencil); err != nil {
		return nil, err
	}

	sd, err := loadSettingsData(ctx, s.sql)
	if err != nil {
		return nil, err
	}
	out.LowStockThreshold = sd.lowStock
	compRows, err := s.sql.QueryContext(ctx, `SELECT id, name, footprint, category, location, qty, threshold FROM components`)
	if err != nil {
		return nil, err
	}
	for compRows.Next() {
		var (
			id        int64
			name      string
			footprint string
			category  string
			location  string
			qty       int
			threshold sql.NullFloat64
		)
		if err := compRows.Scan(&id, &name, &footprint, &category, &location, &qty, &threshold); err != nil {
			compRows.Close()
			return nil, err
		}
		eff := sd.lowStock
		if threshold.Valid {
			eff = threshold.Float64
		}
		status := "ok"
		if qty <= 0 {
			status = "out"
		} else if float64(qty) <= eff {
			status = "warn"
		}
		out.StockState[status]++
		if status != "ok" {
			out.WarningComponents = append(out.WarningComponents, WarningComponent{
				ID: id, Name: name, Footprint: footprint, Category: category, Location: location,
				Qty: qty, Threshold: eff, Status: status,
			})
		}
	}
	if err := compRows.Err(); err != nil {
		compRows.Close()
		return nil, err
	}
	compRows.Close()
	sort.SliceStable(out.WarningComponents, func(i, j int) bool {
		if out.WarningComponents[i].Qty != out.WarningComponents[j].Qty {
			return out.WarningComponents[i].Qty < out.WarningComponents[j].Qty
		}
		return out.WarningComponents[i].Name < out.WarningComponents[j].Name
	})

	today := time.Now()
	start := today.AddDate(0, 0, -(rangeDays - 1))
	startStr := start.Format("2006-01-02")
	trendRows, err := s.sql.QueryContext(ctx, `SELECT date(created_at) AS d,
		COALESCE(SUM(CASE WHEN delta > 0 THEN delta ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN delta < 0 THEN -delta ELSE 0 END), 0)
		FROM stock_logs WHERE date(created_at) >= ? GROUP BY date(created_at)`, startStr)
	if err != nil {
		return nil, err
	}
	type daily struct{ in, out int }
	byDay := map[string]daily{}
	for trendRows.Next() {
		var d string
		var in, outV int
		if err := trendRows.Scan(&d, &in, &outV); err != nil {
			trendRows.Close()
			return nil, err
		}
		byDay[d] = daily{in: in, out: outV}
	}
	if err := trendRows.Err(); err != nil {
		trendRows.Close()
		return nil, err
	}
	trendRows.Close()
	for i := 0; i < rangeDays; i++ {
		d := start.AddDate(0, 0, i).Format("2006-01-02")
		v := byDay[d]
		label := d
		if len(d) >= 10 {
			label = d[5:]
		}
		out.StockTrend = append(out.StockTrend, TrendPoint{Date: label, In: v.in, Out: v.out})
	}

	topConsumed, err := s.sql.QueryContext(ctx, `SELECT it.name, it.footprint, SUM(it.total_needed) AS qty
		FROM project_items it JOIN projects p ON p.id = it.project_id
		WHERE p.status='completed' AND it.total_needed > 0
		GROUP BY it.name, it.footprint ORDER BY qty DESC LIMIT 10`)
	if err != nil {
		return nil, err
	}
	for topConsumed.Next() {
		var t TopConsumed
		if err := topConsumed.Scan(&t.Name, &t.Footprint, &t.Qty); err != nil {
			topConsumed.Close()
			return nil, err
		}
		out.TopConsumed = append(out.TopConsumed, t)
	}
	if err := topConsumed.Err(); err != nil {
		topConsumed.Close()
		return nil, err
	}
	topConsumed.Close()

	topAllocated, err := s.sql.QueryContext(ctx, `SELECT it.name, it.footprint, SUM(it.allocated_cost) AS cost
		FROM project_items it JOIN projects p ON p.id = it.project_id
		WHERE p.status IN ('in_progress','completed') AND it.allocated_cost > 0
		GROUP BY it.name, it.footprint ORDER BY cost DESC LIMIT 10`)
	if err != nil {
		return nil, err
	}
	for topAllocated.Next() {
		var t TopCost
		if err := topAllocated.Scan(&t.Name, &t.Footprint, &t.Cost); err != nil {
			topAllocated.Close()
			return nil, err
		}
		t.Cost = round2(t.Cost)
		out.TopAllocatedCost = append(out.TopAllocatedCost, t)
	}
	if err := topAllocated.Err(); err != nil {
		topAllocated.Close()
		return nil, err
	}
	topAllocated.Close()
	out.TopCost = append([]TopCost{}, out.TopAllocatedCost...)

	topBought, err := s.sql.QueryContext(ctx, `SELECT it.name, it.footprint, SUM(it.bought_cost) AS cost
		FROM project_items it JOIN projects p ON p.id = it.project_id
		WHERE p.status IN ('in_progress','completed') AND it.bought_cost > 0
		GROUP BY it.name, it.footprint ORDER BY cost DESC LIMIT 10`)
	if err != nil {
		return nil, err
	}
	for topBought.Next() {
		var t TopCost
		if err := topBought.Scan(&t.Name, &t.Footprint, &t.Cost); err != nil {
			topBought.Close()
			return nil, err
		}
		t.Cost = round2(t.Cost)
		out.TopBoughtCost = append(out.TopBoughtCost, t)
	}
	if err := topBought.Err(); err != nil {
		topBought.Close()
		return nil, err
	}
	topBought.Close()

	monthRows, err := s.sql.QueryContext(ctx, `SELECT substr(completed_at, 1, 7) AS ym,
		COALESCE(SUM(
			COALESCE((SELECT SUM(it.allocated_cost) FROM project_items it WHERE it.project_id=p.id), 0)
			+ COALESCE((SELECT SUM(pl.cost) FROM project_losses pl WHERE pl.project_id=p.id), 0)
			+ COALESCE((SELECT SUM(x.cost) FROM project_purchases x WHERE x.project_id=p.id), 0)
			+ p.other_cost), 0) AS cost,
		COALESCE(SUM(COALESCE(p.revenue, 0)), 0) AS revenue
		FROM projects p
		WHERE p.status='completed' AND p.completed_at IS NOT NULL AND p.completed_at <> ''
		GROUP BY ym ORDER BY ym`)
	if err != nil {
		return nil, err
	}
	for monthRows.Next() {
		var t MonthlyTrend
		if err := monthRows.Scan(&t.Month, &t.Cost, &t.Revenue); err != nil {
			monthRows.Close()
			return nil, err
		}
		t.Cost = round2(t.Cost)
		t.Revenue = round2(t.Revenue)
		t.Profit = round2(t.Revenue - t.Cost)
		out.Trend = append(out.Trend, t)
	}
	if err := monthRows.Err(); err != nil {
		monthRows.Close()
		return nil, err
	}
	monthRows.Close()

	return out, nil
}

// ------------------------------------------------------------------- backup

// ExportBackup builds a v3 backup document.
func (s *Service) ExportBackup(ctx context.Context) (*db.Backup, error) {
	b, err := s.db.DumpAll(ctx)
	if err != nil {
		return nil, err
	}
	b.App = "bom-stock"
	b.Version = 3
	b.ExportedAt = now()
	return b, nil
}

// ImportBackup validates a backup, snapshots current data and restores it.
func (s *Service) ImportBackup(ctx context.Context, raw []byte) (int, error) {
	b, err := db.UnmarshalBackup(raw)
	if err != nil {
		return 0, badRequest("备份文件不是有效 JSON：" + err.Error())
	}
	if b.App != "bom-stock" {
		return 0, badRequest("不是本工具的备份文件")
	}
	if current, err := s.ExportBackup(ctx); err == nil {
		if data, err := json.MarshalIndent(current, "", "  "); err == nil {
			_ = os.WriteFile(filepath.Join(s.dataDir, fmt.Sprintf("pre-import-%d.json", time.Now().Unix())), data, 0o644)
		}
	}
	if err := s.db.RestoreAll(ctx, b); err != nil {
		return 0, err
	}
	return len(b.Components), nil
}
