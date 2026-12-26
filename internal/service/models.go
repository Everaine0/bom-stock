package service

import "fmt"

// Categories is the fixed category order shared with the frontend.
var Categories = []string{
	"电阻", "电容", "电感", "IC", "晶振", "连接器", "LED", "保险丝",
	"开关", "二极管", "晶体管", "电池", "变压器", "电机", "测试点", "螺丝", "其他",
}

// DefaultLossCategories is the default set of categories that incur loss.
var DefaultLossCategories = []string{"电阻", "电容", "LED"}

// DefaultPrefix maps a category to its default location prefix.
var DefaultPrefix = map[string]string{
	"电阻": "R", "电容": "C", "电感": "L", "IC": "U", "晶振": "Y",
	"连接器": "J", "LED": "LED", "保险丝": "F", "开关": "SW",
	"二极管": "D", "晶体管": "Q", "电池": "BT", "变压器": "T",
	"电机": "M", "测试点": "TP", "螺丝": "S", "其他": "X",
}

// DefaultPresets are the built-in footprint presets (LCSC EDA style).
var DefaultPresets = map[string][]string{
	"电阻": {"R0402", "R0603", "R0805", "R1206", "R1210", "R2010", "R2512", "AXIAL-0.4", "AXIAL-0.6"},
	"电容": {"C0402", "C0603", "C0805", "C1206", "C1210", "C1812", "C2512", "CAP-D5.0xH5.0"},
	"电感": {"L0402", "L0603", "L0805", "L1008", "L1206", "L1210", "L2512"},
	"IC": {"SOT-23", "SOT-23-5", "SOT-23-6", "SOT-89", "SOT-223", "SOP-8", "SOP-16",
		"TSSOP-8", "TSSOP-16", "TSSOP-20", "QFN-16", "QFN-32", "LQFP-48",
		"DIP-8", "DIP-16", "TO-92", "TO-252", "TO-263", "TO-220"},
	"晶振": {"X3215", "X3225", "X5032", "HC-49S", "HC-49SMD"},
	"连接器": {"PH2.0-2P", "PH2.0-3P", "PH2.0-4P", "XH2.54-2P", "XH2.54-3P", "XH2.54-4P",
		"VH3.96-2P", "USB-A_4P", "USB-C_16P", "RJ45-8P"},
	"LED": {"LED-0402", "LED-0603", "LED-0805", "LED-1206", "LED-3528", "LED-3mm", "LED-5mm"},
	"保险丝": {"F0402", "F0603", "F0805", "F1206", "F1210"},
	"螺丝":  {"M1.2", "M1.4", "M1.6", "M2", "M2.5", "M3", "M3.5", "M4", "M5", "M6", "M8", "M10"},
	"其他":  {},
}

// APIError is a business error carrying an HTTP status code.
type APIError struct {
	Status int
	Detail string
}

func (e *APIError) Error() string { return e.Detail }

func badRequest(detail string) error { return &APIError{Status: 400, Detail: detail} }
func notFound(detail string) error   { return &APIError{Status: 404, Detail: detail} }
func conflict(detail string) error   { return &APIError{Status: 409, Detail: detail} }

func internalError(format string, args ...any) error {
	return &APIError{Status: 500, Detail: fmt.Sprintf(format, args...)}
}

// ComponentInput is the create/update payload.
type ComponentInput struct {
	Name      string   `json:"name"`
	Footprint string   `json:"footprint"`
	Category  string   `json:"category"`
	Aliases   []string `json:"aliases"`
	UnitPrice float64  `json:"unit_price"`
	Note      string   `json:"note"`
	Location  string   `json:"location"`
	Threshold *float64 `json:"threshold"`
	NoLoss    bool     `json:"no_loss"`
	LossMode  string   `json:"loss_mode"`
}

// Component is the API representation of a component.
type Component struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Footprint string   `json:"footprint"`
	Category  string   `json:"category"`
	Aliases   string   `json:"aliases"`
	AliasList []string `json:"alias_list"`
	Qty       int      `json:"qty"`
	UnitPrice float64  `json:"unit_price"`
	Note      string   `json:"note"`
	Location  string   `json:"location"`
	Threshold *float64 `json:"threshold"`
	NoLoss    bool     `json:"no_loss"`
	LossMode  string   `json:"loss_mode"`
}

// AdjustInput is a stock adjustment request.
type AdjustInput struct {
	Delta int    `json:"delta"`
	Note  string `json:"note"`
}

// Settings is the effective settings document.
type Settings struct {
	DefaultLossRatio  float64             `json:"default_loss_ratio"`
	LowStockThreshold float64             `json:"low_stock_threshold"`
	LocationPrefix    map[string]string   `json:"location_prefix"`
	SlotsPerBox       int                 `json:"slots_per_box"`
	SlotDigits        int                 `json:"slot_digits"`
	FootprintPresets  map[string][]string `json:"footprint_presets"`
	Categories        []string            `json:"categories"`
	LossCategories    []string            `json:"loss_categories"`
}

// SettingsInput is the settings update payload.
type SettingsInput struct {
	DefaultLossRatio  float64             `json:"default_loss_ratio"`
	LowStockThreshold float64             `json:"low_stock_threshold"`
	LocationPrefix    map[string]string   `json:"location_prefix"`
	SlotsPerBox       int                 `json:"slots_per_box"`
	SlotDigits        int                 `json:"slot_digits"`
	FootprintPresets  map[string][]string `json:"footprint_presets"`
	LossCategories    []string            `json:"loss_categories"`
}

// ProjectInput is the project create/update payload.
type ProjectInput struct {
	Name         string   `json:"name"`
	BoardCount   int      `json:"board_count"`
	LossRatio    *float64 `json:"loss_ratio"`
	NeedsPCB     bool     `json:"needs_pcb"`
	PCBCost      float64  `json:"pcb_cost"`
	NeedsStencil bool     `json:"needs_stencil"`
	StencilCost  float64  `json:"stencil_cost"`
	OtherCost    float64  `json:"other_cost"`
	Note         string   `json:"note"`
}

// Project is a project with computed cost fields.
type Project struct {
	ID                    int64    `json:"id"`
	Name                  string   `json:"name"`
	Status                string   `json:"status"`
	CreatedAt             string   `json:"created_at"`
	BoardCount            int      `json:"board_count"`
	LossRatio             *float64 `json:"loss_ratio"`
	LossRatioEffective    float64  `json:"loss_ratio_effective"`
	NeedsPCB              bool     `json:"needs_pcb"`
	PCBCost               float64  `json:"pcb_cost"`
	NeedsStencil          bool     `json:"needs_stencil"`
	StencilCost           float64  `json:"stencil_cost"`
	OtherCost             float64  `json:"other_cost"`
	Revenue               *float64 `json:"revenue"`
	Note                  string   `json:"note"`
	ClosedAt              *string  `json:"closed_at"`
	CompletedAt           *string  `json:"completed_at"`
	ParentProjectID       *int64   `json:"parent_project_id"`
	AllocatedCost         float64  `json:"allocated_cost"`
	PurchaseCost          float64  `json:"purchase_cost"`
	LossCost              float64  `json:"loss_cost"`
	CostTotal             float64  `json:"cost_total"`
	CostPerBoard          float64  `json:"cost_per_board"`
	EstimatedCostTotal    float64  `json:"estimated_cost_total"`
	EstimatedCostPerBoard float64  `json:"estimated_cost_per_board"`
	ItemCount             int      `json:"item_count"`
	SeriesCount           int      `json:"series_count"`
}

// ComponentBrief is the embedded component snapshot on a project item.
type ComponentBrief struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Footprint string  `json:"footprint"`
	Category  string  `json:"category"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
	NoLoss    bool    `json:"no_loss"`
	LossMode  string  `json:"loss_mode"`
	Location  string  `json:"location"`
}

// ProjectItem is a BOM line with computed requirement/shortage.
type ProjectItem struct {
	ID                int64           `json:"id"`
	ComponentID       *int64          `json:"component_id"`
	Name              string          `json:"name"`
	Footprint         string          `json:"footprint"`
	Designator        string          `json:"designator"`
	QtyPerBoard       int             `json:"qty_per_board"`
	Needed            int             `json:"needed"`
	Occupied          int             `json:"occupied"`
	EstimatedOccupied int             `json:"estimated_occupied"`
	Bought            int             `json:"bought"`
	BoughtCost        float64         `json:"bought_cost"`
	AllocatedCost     float64         `json:"allocated_cost"`
	EstimatedCost     float64         `json:"estimated_cost"`
	Shortage          int             `json:"shortage"`
	NoLoss            bool            `json:"no_loss"`
	InferredCategory  string          `json:"inferred_category"`
	Component         *ComponentBrief `json:"component"`
}

// ProjectPurchase is a PCB/stencil purchase row.
type ProjectPurchase struct {
	ID        int64   `json:"id"`
	ProjectID int64   `json:"project_id"`
	Kind      string  `json:"kind"`
	Qty       int     `json:"qty"`
	Cost      float64 `json:"cost"`
	Note      string  `json:"note"`
	CreatedAt string  `json:"created_at"`
}

// PendingPurchase is a not-yet-recorded PCB/stencil cost.
type PendingPurchase struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	Qty  int    `json:"qty"`
}

// SeriesMember is one project in a re-order series.
type SeriesMember struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Status       string   `json:"status"`
	BoardCount   int      `json:"board_count"`
	CostTotal    float64  `json:"cost_total"`
	CostPerBoard float64  `json:"cost_per_board"`
	Revenue      *float64 `json:"revenue"`
}

// ProjectSeries aggregates a re-order series.
type ProjectSeries struct {
	Root         int64          `json:"root"`
	Members      []SeriesMember `json:"members"`
	TotalCost    float64        `json:"total_cost"`
	TotalRevenue float64        `json:"total_revenue"`
	TotalProfit  float64        `json:"total_profit"`
}

// ProjectDetail is the full project view.
type ProjectDetail struct {
	Project                 Project           `json:"project"`
	Items                   []ProjectItem     `json:"items"`
	Purchases               []ProjectPurchase `json:"purchases"`
	PendingPurchases        []PendingPurchase `json:"pending_purchases"`
	Losses                  []ProjectLoss     `json:"losses"`
	Series                  ProjectSeries     `json:"series"`
	CostComponents          float64           `json:"cost_components"`
	CostBought              float64           `json:"cost_bought"`
	CostLosses              float64           `json:"cost_losses"`
	CostExtra               float64           `json:"cost_extra"`
	CostTotal               float64           `json:"cost_total"`
	CostPerBoard            float64           `json:"cost_per_board"`
	EstimatedCostComponents float64           `json:"estimated_cost_components"`
	EstimatedCostTotal      float64           `json:"estimated_cost_total"`
	EstimatedCostPerBoard   float64           `json:"estimated_cost_per_board"`
	ShortageTotal           int               `json:"shortage_total"`
}

// ProjectLoss is a project extra-loss record.
type ProjectLoss struct {
	ID          int64   `json:"id"`
	ProjectID   int64   `json:"project_id"`
	ComponentID *int64  `json:"component_id"`
	Name        string  `json:"name"`
	Footprint   string  `json:"footprint"`
	Qty         int     `json:"qty"`
	UnitPrice   float64 `json:"unit_price"`
	Cost        float64 `json:"cost"`
	DeductStock bool    `json:"deduct_stock"`
	Note        string  `json:"note"`
	CreatedAt   string  `json:"created_at"`
}

// ProjectLossInput is the payload for recording an extra project loss.
type ProjectLossInput struct {
	ComponentID *int64   `json:"component_id"`
	Name        string   `json:"name"`
	Footprint   string   `json:"footprint"`
	Qty         int      `json:"qty"`
	UnitPrice   *float64 `json:"unit_price"`
	Cost        *float64 `json:"cost"`
	DeductStock bool     `json:"deduct_stock"`
	Note        string   `json:"note"`
}

// ItemLossInput sets a project item's per-item no_loss override.
type ItemLossInput struct {
	NoLoss *bool `json:"no_loss"`
}

// BindInput binds or unbinds a project item.
type BindInput struct {
	ComponentID int64 `json:"component_id"`
}

// PurchaseItemInput is one purchased BOM line.
type PurchaseItemInput struct {
	ItemID    int64   `json:"item_id"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
}

// PurchaseInput is the purchase request.
type PurchaseInput struct {
	Items []PurchaseItemInput `json:"items"`
}

// CloneInput is the re-order request.
type CloneInput struct {
	BoardCount   int   `json:"board_count"`
	NeedsPCB     *bool `json:"needs_pcb"`
	NeedsStencil *bool `json:"needs_stencil"`
}

// RevenueInput sets a project's revenue.
type RevenueInput struct {
	Revenue *float64 `json:"revenue"`
}

// ExtraPurchaseInput records a PCB/stencil purchase.
type ExtraPurchaseInput struct {
	Kind string  `json:"kind"`
	Qty  int     `json:"qty"`
	Cost float64 `json:"cost"`
	Note string  `json:"note"`
}

// StockLog is a stock log row joined with component/project names.
type StockLog struct {
	ID          int64  `json:"id"`
	ComponentID int64  `json:"component_id"`
	Delta       int    `json:"delta"`
	Type        string `json:"type"`
	ProjectID   *int64 `json:"project_id"`
	Note        string `json:"note"`
	CreatedAt   string `json:"created_at"`
	CName       string `json:"cname"`
	CFoot       string `json:"cfoot"`
	PName       string `json:"pname"`
}

// LogPage is a paged stock log response.
type LogPage struct {
	Items []StockLog `json:"items"`
	Total int        `json:"total"`
}

// PurchaseRow is a purchase joined with project metadata.
type PurchaseRow struct {
	ID        int64   `json:"id"`
	ProjectID int64   `json:"project_id"`
	Kind      string  `json:"kind"`
	Qty       int     `json:"qty"`
	Cost      float64 `json:"cost"`
	Note      string  `json:"note"`
	CreatedAt string  `json:"created_at"`
	PName     string  `json:"pname"`
	PStatus   string  `json:"pstatus"`
}

// PendingPurchaseRow is a project-level pending PCB/stencil row.
type PendingPurchaseRow struct {
	ProjectID   int64  `json:"project_id"`
	ProjectName string `json:"project_name"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Qty         int    `json:"qty"`
}

// ShortageRow is a project item that still needs parts.
type ShortageRow struct {
	ProjectID          int64   `json:"project_id"`
	ProjectName        string  `json:"project_name"`
	ItemID             int64   `json:"item_id"`
	ComponentID        *int64  `json:"component_id"`
	Name               string  `json:"name"`
	Footprint          string  `json:"footprint"`
	Designator         string  `json:"designator"`
	Needed             int     `json:"needed"`
	Occupied           int     `json:"occupied"`
	Bought             int     `json:"bought"`
	Shortage           int     `json:"shortage"`
	ComponentUnitPrice float64 `json:"component_unit_price"`
}

// CategoryStat is inventory grouped by category.
type CategoryStat struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
	Qty      int    `json:"qty"`
}

// WarningComponent is a low/out-of-stock component.
type WarningComponent struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Footprint string  `json:"footprint"`
	Category  string  `json:"category"`
	Location  string  `json:"location"`
	Qty       int     `json:"qty"`
	Threshold float64 `json:"threshold"`
	Status    string  `json:"status"`
}

// TrendPoint is one day of stock in/out.
type TrendPoint struct {
	Date string `json:"date"`
	In   int    `json:"in"`
	Out  int    `json:"out"`
}

// TopConsumed is a consumed quantity ranking entry.
type TopConsumed struct {
	Name      string `json:"name"`
	Footprint string `json:"footprint"`
	Qty       int    `json:"qty"`
}

// TopCost is a cost ranking entry.
type TopCost struct {
	Name      string  `json:"name"`
	Footprint string  `json:"footprint"`
	Cost      float64 `json:"cost"`
}

// MonthlyTrend is one completed month.
type MonthlyTrend struct {
	Month   string  `json:"month"`
	Cost    float64 `json:"cost"`
	Revenue float64 `json:"revenue"`
	Profit  float64 `json:"profit"`
}

// StatsOverview is the dashboard payload.
type StatsOverview struct {
	InventoryQty      int                `json:"inventory_qty"`
	InventoryCount    int                `json:"inventory_count"`
	InventoryValue    float64            `json:"inventory_value"`
	ByCategory        []CategoryStat     `json:"by_category"`
	Occupied          int                `json:"occupied"`
	Consumed          int                `json:"consumed"`
	CostActive        float64            `json:"cost_active"`
	CostCompleted     float64            `json:"cost_completed"`
	Revenue           float64            `json:"revenue"`
	Profit            float64            `json:"profit"`
	PendingPCB        int                `json:"pending_pcb"`
	PendingStencil    int                `json:"pending_stencil"`
	LowStockThreshold float64            `json:"low_stock_threshold"`
	StockState        map[string]int     `json:"stock_state"`
	WarningComponents []WarningComponent `json:"warning_components"`
	StockTrend        []TrendPoint       `json:"stock_trend"`
	TrendRange        int                `json:"trend_range"`
	TopConsumed       []TopConsumed      `json:"top_consumed"`
	TopAllocatedCost  []TopCost          `json:"top_allocated_cost"`
	TopCost           []TopCost          `json:"top_cost"`
	TopBoughtCost     []TopCost          `json:"top_bought_cost"`
	Trend             []MonthlyTrend     `json:"trend"`
	ProjectCounts     map[string]int     `json:"project_counts"`
}

// CreatedComponentResult is returned when a BOM item creates an component.
type CreatedComponentResult struct {
	ComponentID int64  `json:"component_id"`
	Category    string `json:"category"`
	Location    string `json:"location"`
}

// MissingResult is the batch create-missing result.
type MissingResult struct {
	Created int `json:"created"`
	Bound   int `json:"bound"`
}

// RematchResult is the rematch result.
type RematchResult struct {
	Matched   int `json:"matched"`
	Remaining int `json:"remaining"`
}

// BOMResult is the BOM upload result.
type BOMResult struct {
	Matched int `json:"matched"`
	Total   int `json:"total"`
}
