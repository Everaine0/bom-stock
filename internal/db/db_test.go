package db

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func execStatements(t *testing.T, db *sql.DB, statements []string) {
	t.Helper()
	for _, stmt := range statements {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec statement: %v", err)
		}
	}
}

func hasColumnForTest(t *testing.T, d *DB, table, column string) bool {
	t.Helper()
	rows, err := d.SQL().Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid        int
			name       string
			colType    string
			notNull    int
			defaultVal sql.NullString
			pk         int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &defaultVal, &pk); err != nil {
			t.Fatal(err)
		}
		if name == column {
			return true
		}
	}
	return false
}

func TestMigrateLegacyDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	execStatements(t, raw, []string{
		`CREATE TABLE settings(key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE components(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, footprint TEXT NOT NULL DEFAULT '', category TEXT NOT NULL DEFAULT '其他', aliases TEXT NOT NULL DEFAULT '[]', qty INTEGER NOT NULL DEFAULT 0, unit_price REAL NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE stock_logs(id INTEGER PRIMARY KEY AUTOINCREMENT, component_id INTEGER NOT NULL, delta INTEGER NOT NULL, type TEXT NOT NULL DEFAULT '', project_id INTEGER, note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
		`CREATE TABLE projects(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'draft', created_at TEXT NOT NULL, board_count INTEGER NOT NULL DEFAULT 1, loss_ratio REAL, needs_pcb INTEGER NOT NULL DEFAULT 0, pcb_cost REAL NOT NULL DEFAULT 0, needs_stencil INTEGER NOT NULL DEFAULT 0, stencil_cost REAL NOT NULL DEFAULT 0, other_cost REAL NOT NULL DEFAULT 0, revenue REAL, note TEXT NOT NULL DEFAULT '', closed_at TEXT)`,
		`CREATE TABLE project_items(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL, component_id INTEGER, name TEXT NOT NULL, footprint TEXT NOT NULL DEFAULT '', designator TEXT NOT NULL DEFAULT '', qty_per_board INTEGER NOT NULL DEFAULT 1, total_needed INTEGER NOT NULL DEFAULT 0, occupied INTEGER NOT NULL DEFAULT 0, bought INTEGER NOT NULL DEFAULT 0, bought_cost REAL NOT NULL DEFAULT 0)`,
		`CREATE TABLE project_purchases(id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL, kind TEXT NOT NULL, qty INTEGER NOT NULL DEFAULT 1, cost REAL NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, UNIQUE(project_id, kind))`,
		`INSERT INTO settings(key, value) VALUES('default_loss_ratio', '7')`,
		`INSERT INTO components(id, name, footprint, qty) VALUES(1, '10k', '0603', 5)`,
		`INSERT INTO projects(id, name, status, created_at) VALUES(1, 'legacy', 'completed', '2024-01-01 00:00:00')`,
		`INSERT INTO project_items(id, project_id, component_id, name, total_needed, occupied, bought, bought_cost) VALUES(1, 1, 1, '10k', 10, 10, 10, 12.5)`,
	})
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open legacy db: %v", err)
	}
	defer d.Close()

	var version int
	if err := d.SQL().QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 1 {
		t.Fatalf("user_version = %d, want 1", version)
	}
	for _, col := range []struct{ table, column string }{
		{"components", "location"},
		{"components", "threshold"},
		{"projects", "parent_project_id"},
		{"projects", "completed_at"},
		{"project_items", "allocated_cost"},
	} {
		if !hasColumnForTest(t, d, col.table, col.column) {
			t.Errorf("missing column %s.%s", col.table, col.column)
		}
	}

	var allocated float64
	if err := d.SQL().QueryRow(`SELECT allocated_cost FROM project_items WHERE id=1`).Scan(&allocated); err != nil {
		t.Fatal(err)
	}
	if allocated != 12.5 {
		t.Fatalf("allocated_cost = %v, want 12.5", allocated)
	}

	var loss string
	if err := d.SQL().QueryRow(`SELECT value FROM settings WHERE key='default_loss_ratio'`).Scan(&loss); err != nil {
		t.Fatal(err)
	}
	if loss != "7" {
		t.Fatalf("default_loss_ratio = %q, want preserved 7", loss)
	}

	for _, index := range []string{
		"idx_components_category", "idx_stock_logs_comp_id", "idx_stock_logs_created",
		"idx_project_items_proj", "idx_project_items_comp", "idx_projects_parent",
		"idx_projects_status", "idx_project_purchases_proj",
	} {
		var name string
		err := d.SQL().QueryRow(`SELECT name FROM sqlite_master WHERE type='index' AND name=?`, index).Scan(&name)
		if err != nil {
			t.Errorf("missing index %s: %v", index, err)
		}
	}

	if _, err := d.SQL().Exec(`INSERT INTO components(name, footprint, category, aliases, qty, unit_price, note, location, threshold)
		VALUES('1uF', 'C0603', '电容', '[]', 0, 0, '', 'C1-01', NULL)`); err != nil {
		t.Fatalf("insert with new columns: %v", err)
	}
}

func TestDumpRestoreWithPurchases(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	execStatements(t, d.SQL(), []string{
		`INSERT INTO components(id, name, footprint, category, aliases, qty, unit_price, note, location, threshold)
			VALUES(1, '10k', '0603', '电阻', '["10000Ω"]', 5, 0.01, '', 'R1-01', NULL)`,
		`INSERT INTO projects(id, name, status, created_at, board_count, needs_pcb)
			VALUES(1, 'p', 'completed', '2024-01-01 00:00:00', 2, 1)`,
		`INSERT INTO project_items(id, project_id, component_id, name, qty_per_board, total_needed, occupied, bought, bought_cost, allocated_cost)
			VALUES(1, 1, 1, '10k', 2, 4, 4, 4, 0.04, 0.02)`,
		`INSERT INTO project_purchases(id, project_id, kind, qty, cost, note, created_at)
			VALUES(1, 1, 'pcb', 2, 8.5, 'board', '2024-01-01 00:00:00')`,
		`INSERT INTO stock_logs(id, component_id, delta, type, project_id, note, created_at)
			VALUES(1, 1, -4, 'occupy', 1, '项目占用', '2024-01-01 00:00:00')`,
	})

	backup, err := d.DumpAll(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(backup.Components) != 1 || len(backup.ProjectPurchases) != 1 || len(backup.ProjectItems) != 1 {
		t.Fatalf("unexpected dump: %+v", backup)
	}

	if err := d.RestoreAll(ctx, backup); err != nil {
		t.Fatalf("first restore: %v", err)
	}
	// Restoring again must not hit UNIQUE(project_id, kind) collisions.
	if err := d.RestoreAll(ctx, backup); err != nil {
		t.Fatalf("second restore: %v", err)
	}

	var purchases, components int
	if err := d.SQL().QueryRow(`SELECT COUNT(*) FROM project_purchases`).Scan(&purchases); err != nil {
		t.Fatal(err)
	}
	if err := d.SQL().QueryRow(`SELECT COUNT(*) FROM components`).Scan(&components); err != nil {
		t.Fatal(err)
	}
	if purchases != 1 || components != 1 {
		t.Fatalf("purchases=%d components=%d, want 1/1", purchases, components)
	}
	var allocated float64
	if err := d.SQL().QueryRow(`SELECT allocated_cost FROM project_items WHERE id=1`).Scan(&allocated); err != nil {
		t.Fatal(err)
	}
	if allocated != 0.02 {
		t.Fatalf("allocated_cost = %v, want 0.02", allocated)
	}

}

func TestRestoreV1BackfillsAllocatedCost(t *testing.T) {
	ctx := context.Background()
	d, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	backup := &Backup{
		App:        "bom-stock",
		Version:    1,
		Components: []Component{{ID: 1, Name: "10k", Aliases: "[]"}},
		Projects:   []Project{{ID: 1, Name: "legacy", Status: "completed", CreatedAt: "2024-01-01 00:00:00", BoardCount: 1}},
		ProjectItems: []ProjectItem{{
			ID: 1, ProjectID: 1, Name: "10k", QtyPerBoard: 1, TotalNeeded: 4,
			Occupied: 4, Bought: 4, BoughtCost: 9,
		}},
		ProjectPurchases: []ProjectPurchase{},
		StockLogs:        []StockLog{},
		Settings:         []Setting{},
	}
	if err := d.RestoreAll(ctx, backup); err != nil {
		t.Fatal(err)
	}
	var allocated float64
	if err := d.SQL().QueryRow(`SELECT allocated_cost FROM project_items WHERE id=1`).Scan(&allocated); err != nil {
		t.Fatal(err)
	}
	if allocated != 9 {
		t.Fatalf("v1 allocated_cost = %v, want 9", allocated)
	}
}
