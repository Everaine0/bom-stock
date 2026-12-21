package db

import (
	"context"
	"database/sql"
	"fmt"
)

const createSettings = `CREATE TABLE IF NOT EXISTS settings(
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL DEFAULT ''
)`

const createComponents = `CREATE TABLE IF NOT EXISTS components(
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT NOT NULL,
  footprint  TEXT NOT NULL DEFAULT '',
  category   TEXT NOT NULL DEFAULT '其他',
  aliases    TEXT NOT NULL DEFAULT '[]',
  qty        INTEGER NOT NULL DEFAULT 0,
  unit_price REAL NOT NULL DEFAULT 0,
  note       TEXT NOT NULL DEFAULT '',
  location   TEXT NOT NULL DEFAULT '',
  threshold  REAL,
  no_loss    INTEGER NOT NULL DEFAULT 0,
  loss_mode  TEXT NOT NULL DEFAULT 'default'
)`

const createStockLogs = `CREATE TABLE IF NOT EXISTS stock_logs(
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  component_id INTEGER NOT NULL,
  delta        INTEGER NOT NULL,
  type         TEXT NOT NULL DEFAULT '',
  project_id   INTEGER,
  note         TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL
)`

const createProjects = `CREATE TABLE IF NOT EXISTS projects(
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  name              TEXT NOT NULL,
  status            TEXT NOT NULL DEFAULT 'draft',
  created_at        TEXT NOT NULL,
  board_count       INTEGER NOT NULL DEFAULT 1,
  loss_ratio        REAL,
  needs_pcb         INTEGER NOT NULL DEFAULT 0,
  pcb_cost          REAL NOT NULL DEFAULT 0,
  needs_stencil     INTEGER NOT NULL DEFAULT 0,
  stencil_cost      REAL NOT NULL DEFAULT 0,
  other_cost        REAL NOT NULL DEFAULT 0,
  revenue           REAL,
  note              TEXT NOT NULL DEFAULT '',
  closed_at         TEXT,
  completed_at      TEXT,
  parent_project_id INTEGER
)`

const createProjectItems = `CREATE TABLE IF NOT EXISTS project_items(
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id     INTEGER NOT NULL,
  component_id   INTEGER,
  name           TEXT NOT NULL,
  footprint      TEXT NOT NULL DEFAULT '',
  designator     TEXT NOT NULL DEFAULT '',
  qty_per_board  INTEGER NOT NULL DEFAULT 1,
  total_needed   INTEGER NOT NULL DEFAULT 0,
  occupied       INTEGER NOT NULL DEFAULT 0,
  bought         INTEGER NOT NULL DEFAULT 0,
  bought_cost    REAL NOT NULL DEFAULT 0,
  allocated_cost REAL NOT NULL DEFAULT 0,
  no_loss        INTEGER
)`

const createProjectPurchases = `CREATE TABLE IF NOT EXISTS project_purchases(
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id INTEGER NOT NULL,
  kind       TEXT NOT NULL,
  qty        INTEGER NOT NULL DEFAULT 1,
  cost       REAL NOT NULL DEFAULT 0,
  note       TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE(project_id, kind)
)`

const createProjectLosses = `CREATE TABLE IF NOT EXISTS project_losses(
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id   INTEGER NOT NULL,
  component_id INTEGER,
  name         TEXT NOT NULL,
  footprint    TEXT NOT NULL DEFAULT '',
  qty          INTEGER NOT NULL DEFAULT 1,
  unit_price   REAL NOT NULL DEFAULT 0,
  cost         REAL NOT NULL DEFAULT 0,
  deduct_stock INTEGER NOT NULL DEFAULT 0,
  note         TEXT NOT NULL DEFAULT '',
  created_at   TEXT NOT NULL
)`

var indexStatements = []string{
	`CREATE INDEX IF NOT EXISTS idx_components_category ON components(category)`,
	`CREATE INDEX IF NOT EXISTS idx_stock_logs_comp_id ON stock_logs(component_id, id DESC)`,
	`CREATE INDEX IF NOT EXISTS idx_stock_logs_created ON stock_logs(created_at)`,
	`CREATE INDEX IF NOT EXISTS idx_project_items_proj ON project_items(project_id)`,
	`CREATE INDEX IF NOT EXISTS idx_project_items_comp ON project_items(component_id)`,
	`CREATE INDEX IF NOT EXISTS idx_projects_parent ON projects(parent_project_id)`,
	`CREATE INDEX IF NOT EXISTS idx_projects_status ON projects(status)`,
	`CREATE INDEX IF NOT EXISTS idx_project_purchases_proj ON project_purchases(project_id)`,
}

// Migrate upgrades the schema to the current version. It is safe to call on an
// empty database and on a legacy Python database (user_version = 0).
func (d *DB) Migrate(ctx context.Context) error {
	var version int
	if err := d.sql.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	if version >= schemaVersion {
		return nil
	}
	return d.Tx(ctx, func(tx *sql.Tx) error {
		if version < 1 {
			if err := migrateV1(ctx, tx); err != nil {
				return err
			}
		}
		if version < 2 {
			if err := migrateV2(ctx, tx); err != nil {
				return err
			}
		}
		if version < 3 {
			if err := migrateV3(ctx, tx); err != nil {
				return err
			}
		}
		return nil
	})
}

func migrateV1(ctx context.Context, tx *sql.Tx) error {
	for _, stmt := range []string{createSettings, createComponents, createStockLogs, createProjects, createProjectItems, createProjectPurchases} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("create tables: %w", err)
		}
	}

	columns := []struct {
		table  string
		column string
		ddl    string
	}{
		{"components", "location", `ALTER TABLE components ADD COLUMN location TEXT NOT NULL DEFAULT ''`},
		{"components", "threshold", `ALTER TABLE components ADD COLUMN threshold REAL`},
		{"projects", "parent_project_id", `ALTER TABLE projects ADD COLUMN parent_project_id INTEGER`},
		{"projects", "completed_at", `ALTER TABLE projects ADD COLUMN completed_at TEXT`},
		{"project_items", "allocated_cost", `ALTER TABLE project_items ADD COLUMN allocated_cost REAL NOT NULL DEFAULT 0`},
	}
	for _, c := range columns {
		exists, err := hasColumn(ctx, tx, c.table, c.column)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := tx.ExecContext(ctx, c.ddl); err != nil {
				return fmt.Errorf("add %s.%s: %w", c.table, c.column, err)
			}
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE project_items SET allocated_cost = bought_cost WHERE allocated_cost = 0 AND bought_cost > 0`); err != nil {
		return fmt.Errorf("backfill allocated_cost: %w", err)
	}

	for _, stmt := range indexStatements {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("create index: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO settings(key, value) VALUES('default_loss_ratio', '5')`); err != nil {
		return fmt.Errorf("insert default setting: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `PRAGMA user_version = 1`); err != nil {
		return fmt.Errorf("set user_version: %w", err)
	}
	return nil
}

func migrateV2(ctx context.Context, tx *sql.Tx) error {
	columns := []struct {
		table  string
		column string
		ddl    string
	}{
		{"components", "no_loss", `ALTER TABLE components ADD COLUMN no_loss INTEGER NOT NULL DEFAULT 0`},
		{"project_items", "no_loss", `ALTER TABLE project_items ADD COLUMN no_loss INTEGER`},
	}
	for _, c := range columns {
		exists, err := hasColumn(ctx, tx, c.table, c.column)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := tx.ExecContext(ctx, c.ddl); err != nil {
				return fmt.Errorf("add %s.%s: %w", c.table, c.column, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `PRAGMA user_version = 2`); err != nil {
		return fmt.Errorf("set user_version: %w", err)
	}
	return nil
}

func migrateV3(ctx context.Context, tx *sql.Tx) error {
	exists, err := hasColumn(ctx, tx, "components", "loss_mode")
	if err != nil {
		return err
	}
	if !exists {
		if _, err := tx.ExecContext(ctx, `ALTER TABLE components ADD COLUMN loss_mode TEXT NOT NULL DEFAULT 'default'`); err != nil {
			return fmt.Errorf("add components.loss_mode: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE components SET loss_mode='disabled' WHERE no_loss=1 AND loss_mode='default'`); err != nil {
		return fmt.Errorf("backfill loss_mode: %w", err)
	}
	if _, err := tx.ExecContext(ctx, createProjectLosses); err != nil {
		return fmt.Errorf("create project_losses: %w", err)
	}
	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS idx_project_losses_proj ON project_losses(project_id)`,
		`CREATE INDEX IF NOT EXISTS idx_project_losses_comp ON project_losses(component_id)`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("create project_losses index: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO settings(key, value) VALUES('loss_categories', '["电阻","电容","LED"]')`); err != nil {
		return fmt.Errorf("insert loss_categories setting: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `PRAGMA user_version = 3`); err != nil {
		return fmt.Errorf("set user_version: %w", err)
	}
	return nil
}

func hasColumn(ctx context.Context, tx *sql.Tx, table, column string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid          int
			name         string
			columnType   string
			notNull      int
			defaultValue sql.NullString
			pk           int
		)
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}
