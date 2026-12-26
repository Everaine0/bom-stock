export type LossMode = 'default' | 'enabled' | 'disabled'

export interface ComponentInput {
  name: string
  footprint: string
  category: string
  aliases: string[]
  unit_price: number
  note: string
  location: string
  threshold: number | null
  no_loss?: boolean
  loss_mode: LossMode
}

export interface Component {
  id: number
  name: string
  footprint: string
  category: string
  aliases: string
  alias_list: string[]
  qty: number
  unit_price: number
  note: string
  location: string
  threshold: number | null
  no_loss: boolean
  loss_mode: LossMode
}

export interface Settings {
  default_loss_ratio: number
  low_stock_threshold: number
  location_prefix: Record<string, string>
  slots_per_box: number
  slot_digits: number
  footprint_presets: Record<string, string[]>
  categories: string[]
  loss_categories: string[]
}

export interface SettingsInput {
  default_loss_ratio: number
  low_stock_threshold: number
  location_prefix: Record<string, string>
  slots_per_box: number
  slot_digits: number
  footprint_presets: Record<string, string[]>
  loss_categories: string[]
}

export interface ProjectInput {
  name: string
  board_count: number
  loss_ratio: number | null
  needs_pcb: boolean
  pcb_cost: number
  needs_stencil: boolean
  stencil_cost: number
  other_cost: number
  note: string
}

export interface Project {
  id: number
  name: string
  status: string
  created_at: string
  board_count: number
  loss_ratio: number | null
  loss_ratio_effective: number
  needs_pcb: boolean
  pcb_cost: number
  needs_stencil: boolean
  stencil_cost: number
  other_cost: number
  revenue: number | null
  note: string
  closed_at: string | null
  completed_at: string | null
  parent_project_id: number | null
  allocated_cost: number
  purchase_cost: number
  loss_cost: number
  cost_total: number
  cost_per_board: number
  estimated_cost_total: number
  estimated_cost_per_board: number
  item_count: number
  series_count: number
}

export interface ComponentBrief {
  id: number
  name: string
  footprint: string
  category: string
  qty: number
  unit_price: number
  no_loss: boolean
  loss_mode: LossMode
  location: string
}

export interface ProjectItem {
  id: number
  component_id: number | null
  name: string
  footprint: string
  designator: string
  qty_per_board: number
  needed: number
  occupied: number
  estimated_occupied: number
  bought: number
  bought_cost: number
  allocated_cost: number
  estimated_cost: number
  shortage: number
  no_loss: boolean
  inferred_category: string
  component: ComponentBrief | null
}

export interface ProjectPurchase {
  id: number
  project_id: number
  kind: string
  qty: number
  cost: number
  note: string
  created_at: string
}

export interface PendingPurchase {
  kind: string
  name: string
  qty: number
}

export interface SeriesMember {
  id: number
  name: string
  status: string
  board_count: number
  cost_total: number
  cost_per_board: number
  revenue: number | null
}

export interface ProjectSeries {
  root: number
  members: SeriesMember[]
  total_cost: number
  total_revenue: number
  total_profit: number
}

export interface ProjectLoss {
  id: number
  project_id: number
  component_id: number | null
  name: string
  footprint: string
  qty: number
  unit_price: number
  cost: number
  deduct_stock: boolean
  note: string
  created_at: string
}

export interface ProjectLossInput {
  component_id?: number | null
  name?: string
  footprint?: string
  qty: number
  unit_price?: number | null
  cost?: number | null
  deduct_stock: boolean
  note: string
}

export interface ProjectDetail {
  project: Project
  items: ProjectItem[]
  purchases: ProjectPurchase[]
  pending_purchases: PendingPurchase[]
  losses: ProjectLoss[]
  series: ProjectSeries
  cost_components: number
  cost_bought: number
  cost_losses: number
  cost_extra: number
  cost_total: number
  cost_per_board: number
  estimated_cost_components: number
  estimated_cost_total: number
  estimated_cost_per_board: number
  shortage_total: number
}

export interface StockLog {
  id: number
  component_id: number
  delta: number
  type: string
  project_id: number | null
  note: string
  created_at: string
  cname: string
  cfoot: string
  pname: string
}

export interface LogPage {
  items: StockLog[]
  total: number
}

export interface PurchaseRow {
  id: number
  project_id: number
  kind: string
  qty: number
  cost: number
  note: string
  created_at: string
  pname: string
  pstatus: string
}

export interface PendingPurchaseRow {
  project_id: number
  project_name: string
  kind: string
  name: string
  qty: number
}

export interface ShortageRow {
  project_id: number
  project_name: string
  item_id: number
  component_id: number | null
  name: string
  footprint: string
  designator: string
  needed: number
  occupied: number
  bought: number
  shortage: number
  component_unit_price: number
}

export interface CategoryStat {
  category: string
  count: number
  qty: number
}

export interface WarningComponent {
  id: number
  name: string
  footprint: string
  category: string
  location: string
  qty: number
  threshold: number
  status: string
}

export interface TrendPoint {
  date: string
  in: number
  out: number
}

export interface TopConsumed {
  name: string
  footprint: string
  qty: number
}

export interface TopCost {
  name: string
  footprint: string
  cost: number
}

export interface MonthlyTrend {
  month: string
  cost: number
  revenue: number
  profit: number
}

export interface StatsOverview {
  inventory_qty: number
  inventory_count: number
  inventory_value: number
  by_category: CategoryStat[]
  occupied: number
  consumed: number
  cost_active: number
  cost_completed: number
  revenue: number
  profit: number
  pending_pcb: number
  pending_stencil: number
  low_stock_threshold: number
  stock_state: Record<string, number>
  warning_components: WarningComponent[]
  stock_trend: TrendPoint[]
  trend_range: number
  top_consumed: TopConsumed[]
  top_allocated_cost: TopCost[]
  top_cost: TopCost[]
  top_bought_cost: TopCost[]
  trend: MonthlyTrend[]
  project_counts: Record<string, number>
}

export interface BOMResult {
  matched: number
  total: number
}

export interface RematchResult {
  matched: number
  remaining: number
}

export interface CreatedComponentResult {
  component_id: number
  category: string
  location: string
}

export interface PurchaseItemInput {
  item_id: number
  qty: number
  unit_price: number
}

export interface PurchaseInput {
  items: PurchaseItemInput[]
}

export interface ExtraPurchaseInput {
  kind: string
  qty: number
  cost: number
  note: string
}

export interface CloneInput {
  board_count: number
  needs_pcb: boolean
  needs_stencil: boolean
}

export type ProjectStatus = 'draft' | 'in_progress' | 'completed'
