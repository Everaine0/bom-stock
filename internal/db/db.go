// Package db owns the SQLite connection, schema migration and raw backups.
package db

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	_ "modernc.org/sqlite"
)

const schemaVersion = 3

// DB is the SQLite-backed store.
type DB struct {
	sql  *sql.DB
	path string
}

// BoolInt accepts both SQLite integers (0/1) and JSON booleans.
type BoolInt int

func (b *BoolInt) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	switch string(data) {
	case "true":
		*b = 1
		return nil
	case "false":
		*b = 0
		return nil
	case "null":
		*b = 0
		return nil
	}
	v, err := strconv.Atoi(string(data))
	if err != nil {
		return fmt.Errorf("bool int: %w", err)
	}
	*b = BoolInt(v)
	return nil
}

// Int returns the integer value of the flag.
func (b BoolInt) Int() int { return int(b) }

// Setting is a key/value settings row.
type Setting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Component is a components table row.
type Component struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Footprint string   `json:"footprint"`
	Category  string   `json:"category"`
	Aliases   string   `json:"aliases"`
	Qty       int      `json:"qty"`
	UnitPrice float64  `json:"unit_price"`
	Note      string   `json:"note"`
	Location  string   `json:"location"`
	Threshold *float64 `json:"threshold"`
	NoLoss    BoolInt  `json:"no_loss"`
	LossMode  string   `json:"loss_mode,omitempty"`
}

// StockLog is a stock_logs table row.
type StockLog struct {
	ID          int64  `json:"id"`
	ComponentID int64  `json:"component_id"`
	Delta       int    `json:"delta"`
	Type        string `json:"type"`
	ProjectID   *int64 `json:"project_id"`
	Note        string `json:"note"`
	CreatedAt   string `json:"created_at"`
}

// Project is a projects table row.
type Project struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	Status          string   `json:"status"`
	CreatedAt       string   `json:"created_at"`
	BoardCount      int      `json:"board_count"`
	LossRatio       *float64 `json:"loss_ratio"`
	NeedsPCB        BoolInt  `json:"needs_pcb"`
	PCBCost         float64  `json:"pcb_cost"`
	NeedsStencil    BoolInt  `json:"needs_stencil"`
	StencilCost     float64  `json:"stencil_cost"`
	OtherCost       float64  `json:"other_cost"`
	Revenue         *float64 `json:"revenue"`
	Note            string   `json:"note"`
	ClosedAt        *string  `json:"closed_at"`
	CompletedAt     *string  `json:"completed_at"`
	ParentProjectID *int64   `json:"parent_project_id"`
}

// ProjectItem is a project_items table row.
type ProjectItem struct {
	ID            int64    `json:"id"`
	ProjectID     int64    `json:"project_id"`
	ComponentID   *int64   `json:"component_id"`
	Name          string   `json:"name"`
	Footprint     string   `json:"footprint"`
	Designator    string   `json:"designator"`
	QtyPerBoard   int      `json:"qty_per_board"`
	TotalNeeded   int      `json:"total_needed"`
	Occupied      int      `json:"occupied"`
	Bought        int      `json:"bought"`
	BoughtCost    float64  `json:"bought_cost"`
	AllocatedCost float64  `json:"allocated_cost"`
	NoLoss        *BoolInt `json:"no_loss,omitempty"`
}

// ProjectPurchase is a project_purchases table row.
type ProjectPurchase struct {
	ID        int64   `json:"id"`
	ProjectID int64   `json:"project_id"`
	Kind      string  `json:"kind"`
	Qty       int     `json:"qty"`
	Cost      float64 `json:"cost"`
	Note      string  `json:"note"`
	CreatedAt string  `json:"created_at"`
}

// ProjectLoss is a project_losses table row.
type ProjectLoss struct {
	ID          int64   `json:"id"`
	ProjectID   int64   `json:"project_id"`
	ComponentID *int64  `json:"component_id"`
	Name        string  `json:"name"`
	Footprint   string  `json:"footprint"`
	Qty         int     `json:"qty"`
	UnitPrice   float64 `json:"unit_price"`
	Cost        float64 `json:"cost"`
	DeductStock BoolInt `json:"deduct_stock"`
	Note        string  `json:"note"`
	CreatedAt   string  `json:"created_at"`
}

// Backup is the JSON backup document (v1 legacy, v2, and v3 current).
type Backup struct {
	App              string            `json:"app"`
	Version          int               `json:"version"`
	ExportedAt       string            `json:"exported_at"`
	Settings         []Setting         `json:"settings"`
	Components       []Component       `json:"components"`
	StockLogs        []StockLog        `json:"stock_logs"`
	Projects         []Project         `json:"projects"`
	ProjectItems     []ProjectItem     `json:"project_items"`
	ProjectPurchases []ProjectPurchase `json:"project_purchases"`
	ProjectLosses    []ProjectLoss     `json:"project_losses,omitempty"`
}

// Open opens (and creates/migrates) the SQLite database.
func Open(path string) (*DB, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
	}
	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA synchronous=NORMAL;",
	} {
		if _, err := sqlDB.Exec(pragma); err != nil {
			sqlDB.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}
	d := &DB{sql: sqlDB, path: path}
	if err := d.Migrate(context.Background()); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return d, nil
}

// SQL exposes the underlying pool for read/write queries.
func (d *DB) SQL() *sql.DB { return d.sql }

// Path returns the database file path.
func (d *DB) Path() string { return d.path }

// Close closes the database.
func (d *DB) Close() error { return d.sql.Close() }

// Tx runs fn in a transaction.
func (d *DB) Tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func dumpRows[T any](ctx context.Context, d *DB, query string, scan func(*sql.Rows) (T, error)) ([]T, error) {
	rows, err := d.sql.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// DumpAll reads every table for backup.
func (d *DB) DumpAll(ctx context.Context) (*Backup, error) {
	b := &Backup{
		Settings:         []Setting{},
		Components:       []Component{},
		StockLogs:        []StockLog{},
		Projects:         []Project{},
		ProjectItems:     []ProjectItem{},
		ProjectPurchases: []ProjectPurchase{},
		ProjectLosses:    []ProjectLoss{},
	}
	var err error
	if b.Settings, err = dumpRows(ctx, d, `SELECT key, value FROM settings ORDER BY key`, func(r *sql.Rows) (Setting, error) {
		var s Setting
		err := r.Scan(&s.Key, &s.Value)
		return s, err
	}); err != nil {
		return nil, err
	}
	componentCols := `id, name, footprint, category, aliases, qty, unit_price, note, location, threshold, no_loss, loss_mode`
	if b.Components, err = dumpRows(ctx, d, `SELECT `+componentCols+` FROM components ORDER BY id`, scanComponent); err != nil {
		return nil, err
	}
	if b.StockLogs, err = dumpRows(ctx, d, `SELECT id, component_id, delta, type, project_id, note, created_at FROM stock_logs ORDER BY id`, scanStockLog); err != nil {
		return nil, err
	}
	if b.Projects, err = dumpRows(ctx, d, `SELECT `+projectCols+` FROM projects ORDER BY id`, scanProject); err != nil {
		return nil, err
	}
	if b.ProjectItems, err = dumpRows(ctx, d, `SELECT `+projectItemCols+` FROM project_items ORDER BY id`, scanProjectItem); err != nil {
		return nil, err
	}
	if b.ProjectPurchases, err = dumpRows(ctx, d, `SELECT id, project_id, kind, qty, cost, note, created_at FROM project_purchases ORDER BY id`, scanProjectPurchase); err != nil {
		return nil, err
	}
	if b.ProjectLosses, err = dumpRows(ctx, d, `SELECT id, project_id, component_id, name, footprint, qty, unit_price, cost, deduct_stock, note, created_at FROM project_losses ORDER BY id`, scanProjectLoss); err != nil {
		return nil, err
	}
	return b, nil
}

const projectCols = `id, name, status, created_at, board_count, loss_ratio, needs_pcb, pcb_cost,
	needs_stencil, stencil_cost, other_cost, revenue, note, closed_at, completed_at, parent_project_id`

const projectItemCols = `id, project_id, component_id, name, footprint, designator, qty_per_board,
	total_needed, occupied, bought, bought_cost, allocated_cost, no_loss`

func scanComponent(r *sql.Rows) (Component, error) {
	var c Component
	var threshold sql.NullFloat64
	err := r.Scan(&c.ID, &c.Name, &c.Footprint, &c.Category, &c.Aliases, &c.Qty, &c.UnitPrice, &c.Note, &c.Location, &threshold, &c.NoLoss, &c.LossMode)
	if threshold.Valid {
		v := threshold.Float64
		c.Threshold = &v
	}
	return c, err
}

func scanStockLog(r *sql.Rows) (StockLog, error) {
	var l StockLog
	var projectID sql.NullInt64
	err := r.Scan(&l.ID, &l.ComponentID, &l.Delta, &l.Type, &projectID, &l.Note, &l.CreatedAt)
	if projectID.Valid {
		v := projectID.Int64
		l.ProjectID = &v
	}
	return l, err
}

func scanProject(r *sql.Rows) (Project, error) {
	var p Project
	var loss, revenue sql.NullFloat64
	var closedAt, completedAt sql.NullString
	var parent sql.NullInt64
	err := r.Scan(&p.ID, &p.Name, &p.Status, &p.CreatedAt, &p.BoardCount, &loss, &p.NeedsPCB, &p.PCBCost,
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

func scanProjectItem(r *sql.Rows) (ProjectItem, error) {
	var it ProjectItem
	var componentID sql.NullInt64
	var noLoss sql.NullInt64
	err := r.Scan(&it.ID, &it.ProjectID, &componentID, &it.Name, &it.Footprint, &it.Designator,
		&it.QtyPerBoard, &it.TotalNeeded, &it.Occupied, &it.Bought, &it.BoughtCost, &it.AllocatedCost, &noLoss)
	if componentID.Valid {
		v := componentID.Int64
		it.ComponentID = &v
	}
	if noLoss.Valid {
		v := BoolInt(noLoss.Int64)
		it.NoLoss = &v
	}
	return it, err
}

func scanProjectPurchase(r *sql.Rows) (ProjectPurchase, error) {
	var x ProjectPurchase
	err := r.Scan(&x.ID, &x.ProjectID, &x.Kind, &x.Qty, &x.Cost, &x.Note, &x.CreatedAt)
	return x, err
}

func scanProjectLoss(r *sql.Rows) (ProjectLoss, error) {
	var x ProjectLoss
	var componentID sql.NullInt64
	err := r.Scan(&x.ID, &x.ProjectID, &componentID, &x.Name, &x.Footprint, &x.Qty, &x.UnitPrice, &x.Cost, &x.DeductStock, &x.Note, &x.CreatedAt)
	if componentID.Valid {
		v := componentID.Int64
		x.ComponentID = &v
	}
	return x, err
}

// RestoreAll replaces all data with a backup (v1, v2, or v3).
func (d *DB) RestoreAll(ctx context.Context, b *Backup) error {
	return d.Tx(ctx, func(tx *sql.Tx) error {
		for _, table := range []string{"project_losses", "project_items", "project_purchases", "projects", "stock_logs", "components", "settings"} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+table); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sqlite_sequence`); err != nil {
			return err
		}
		for _, s := range b.Settings {
			if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES(?, ?)`, s.Key, s.Value); err != nil {
				return err
			}
		}
		for _, c := range b.Components {
			lossMode := c.LossMode
			if lossMode == "" {
				if c.NoLoss.Int() != 0 {
					lossMode = "disabled"
				} else {
					lossMode = "default"
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO components(id, name, footprint, category, aliases, qty, unit_price, note, location, threshold, no_loss, loss_mode)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				c.ID, c.Name, c.Footprint, c.Category, c.Aliases, c.Qty, c.UnitPrice, c.Note, c.Location, c.Threshold, c.NoLoss.Int(), lossMode); err != nil {
				return err
			}
		}
		for _, l := range b.StockLogs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO stock_logs(id, component_id, delta, type, project_id, note, created_at)
				VALUES(?, ?, ?, ?, ?, ?, ?)`,
				l.ID, l.ComponentID, l.Delta, l.Type, l.ProjectID, l.Note, l.CreatedAt); err != nil {
				return err
			}
		}
		for _, p := range b.Projects {
			if _, err := tx.ExecContext(ctx, `INSERT INTO projects(`+projectCols+`) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				p.ID, p.Name, p.Status, p.CreatedAt, p.BoardCount, p.LossRatio, p.NeedsPCB, p.PCBCost,
				p.NeedsStencil, p.StencilCost, p.OtherCost, p.Revenue, p.Note, p.ClosedAt, p.CompletedAt, p.ParentProjectID); err != nil {
				return err
			}
		}
		for _, it := range b.ProjectItems {
			allocated := it.AllocatedCost
			if b.Version < 2 && allocated == 0 && it.BoughtCost > 0 {
				allocated = it.BoughtCost
			}
			var noLoss any
			if it.NoLoss != nil {
				noLoss = it.NoLoss.Int()
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO project_items(`+projectItemCols+`) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				it.ID, it.ProjectID, it.ComponentID, it.Name, it.Footprint, it.Designator,
				it.QtyPerBoard, it.TotalNeeded, it.Occupied, it.Bought, it.BoughtCost, allocated, noLoss); err != nil {
				return err
			}
		}
		for _, x := range b.ProjectPurchases {
			if _, err := tx.ExecContext(ctx, `INSERT INTO project_purchases(id, project_id, kind, qty, cost, note, created_at)
				VALUES(?, ?, ?, ?, ?, ?, ?)`,
				x.ID, x.ProjectID, x.Kind, x.Qty, x.Cost, x.Note, x.CreatedAt); err != nil {
				return err
			}
		}
		for _, x := range b.ProjectLosses {
			if _, err := tx.ExecContext(ctx, `INSERT INTO project_losses(id, project_id, component_id, name, footprint, qty, unit_price, cost, deduct_stock, note, created_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				x.ID, x.ProjectID, x.ComponentID, x.Name, x.Footprint, x.Qty, x.UnitPrice, x.Cost, x.DeductStock.Int(), x.Note, x.CreatedAt); err != nil {
				return err
			}
		}
		return nil
	})
}

// UnmarshalBackup decodes a backup document.
func UnmarshalBackup(raw []byte) (*Backup, error) {
	var b Backup
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	return &b, nil
}
