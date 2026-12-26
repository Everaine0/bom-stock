<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { api, errorMessage } from '../api'
import AppModal from '../components/AppModal.vue'
import ComponentModal from '../components/ComponentModal.vue'
import type { ComponentPrefill } from '../components/ComponentModal.vue'
import { useConfirm } from '../composables/useConfirm'
import { useIsMobile } from '../composables/useIsMobile'
import { useToast } from '../composables/useToast'
import type {
  BOMResult,
  CloneInput,
  Component,
  ComponentInput,
  CreatedComponentResult,
  LossMode,
  Project,
  ProjectDetail,
  ProjectInput,
  ProjectItem,
  ProjectLoss,
  ProjectLossInput,
  RematchResult,
  Settings,
} from '../types'
import {
  fmtDate,
  fmtMoney,
  fmtNum,
  fmtUnitPrice,
  projectStatusName,
  projectStatusTag,
} from '../utils/format'
import { rankBindCandidates, scoreBindTargets } from '../utils/fuzzyBind'
import {
  buildDisplayBomRows,
  isRowPartial,
  isRowPicked,
  loadPickedIds,
  savePickedIds,
  toggleRowPicked,
} from '../utils/projectBom'
import type { BomSortMode, DisplayBomRow } from '../utils/projectBom'

const kindName: Record<string, string> = { pcb: 'PCB打板', stencil: '钢网' }

const route = useRoute()
const router = useRouter()
const isMobile = useIsMobile()
const { toast } = useToast()
const { confirmDialog } = useConfirm()

const detail = ref<ProjectDetail | null>(null)
const components = ref<Component[]>([])
const settings = ref<Settings | null>(null)
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const uploading = ref(false)
const bomInput = ref<HTMLInputElement | null>(null)

const bomSort = ref<BomSortMode>('bom')
const mergeByComponent = ref(false)
const showFinance = ref(false)
const onlyUnpicked = ref(false)
const pickedIds = ref<Set<number>>(new Set())

const projectId = computed(() => Number(route.params.id))

const project = computed(() => (detail.value?.project ?? null) as Project)
const isDraft = computed(() => project.value?.status === 'draft')
const isActive = computed(() => project.value?.status === 'in_progress')
const isDone = computed(() => project.value?.status === 'completed')
const unboundCount = computed(
  () => detail.value?.items.filter((item) => item.component_id === null).length ?? 0,
)
const componentCategories = computed(() => {
  const base = settings.value?.categories ? [...settings.value.categories] : []
  for (const component of components.value) {
    if (!base.includes(component.category)) base.push(component.category)
  }
  return base
})
const profit = computed(() => {
  if (!detail.value || detail.value.project.revenue === null) return null
  return detail.value.project.revenue - detail.value.cost_total
})

const allDisplayRows = computed<DisplayBomRow[]>(() =>
  buildDisplayBomRows(detail.value?.items ?? [], {
    merge: mergeByComponent.value,
    sort: bomSort.value,
  }),
)
const prunedPickedIds = computed<Set<number>>(() => {
  const validIds = new Set((detail.value?.items ?? []).map((item) => item.id))
  const next = new Set<number>()
  for (const id of pickedIds.value) {
    if (validIds.has(id)) next.add(id)
  }
  return next
})
const pickedRowCount = computed(
  () => allDisplayRows.value.filter((row) => isRowPicked(row, prunedPickedIds.value)).length,
)
const visibleRows = computed(() =>
  onlyUnpicked.value
    ? allDisplayRows.value.filter((row) => !isRowPicked(row, prunedPickedIds.value))
    : allDisplayRows.value,
)
const allVisiblePicked = computed(
  () =>
    visibleRows.value.length > 0 &&
    visibleRows.value.every((row) => isRowPicked(row, prunedPickedIds.value)),
)
const someVisiblePicked = computed(
  () =>
    !allVisiblePicked.value &&
    visibleRows.value.some((row) =>
      row.items.some((item) => prunedPickedIds.value.has(item.id)),
    ),
)

function applyPicked(next: Set<number>): void {
  pickedIds.value = next
  savePickedIds(projectId.value, next)
}

function toggleRowPickedState(row: DisplayBomRow): void {
  applyPicked(toggleRowPicked(row, prunedPickedIds.value))
}

function toggleAllVisible(): void {
  if (!visibleRows.value.length) return
  const next = new Set(prunedPickedIds.value)
  if (allVisiblePicked.value) {
    for (const row of visibleRows.value) {
      for (const item of row.items) next.delete(item.id)
    }
  } else {
    for (const row of visibleRows.value) {
      for (const item of row.items) next.add(item.id)
    }
  }
  applyPicked(next)
}

function clearPicked(): void {
  applyPicked(new Set<number>())
}

function loadPickedForProject(): void {
  pickedIds.value = loadPickedIds(projectId.value)
  onlyUnpicked.value = false
}

async function load(showLoading = true): Promise<void> {
  if (!Number.isFinite(projectId.value) || projectId.value <= 0) {
    error.value = '无效的项目编号'
    loading.value = false
    return
  }
  if (showLoading) loading.value = true
  error.value = ''
  try {
    const [projectDetail, componentList, loadedSettings] = await Promise.all([
      api.get<ProjectDetail>(`/projects/${projectId.value}`),
      api.get<Component[]>('/components'),
      api.get<Settings>('/settings'),
    ])
    detail.value = projectDetail
    components.value = componentList
    settings.value = loadedSettings
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    if (showLoading) loading.value = false
  }
}

async function refreshPreservingScroll(): Promise<void> {
  const main = document.getElementById('main')
  const top = main?.scrollTop ?? 0
  await load(false)
  await nextTick()
  if (main) main.scrollTop = top
}

function applyDetail(value: ProjectDetail): void {
  detail.value = value
}

async function refreshComponents(): Promise<void> {
  try {
    components.value = await api.get<Component[]>('/components')
  } catch {
    /* silent: detail already updated */
  }
}

/* ------------------------------------------------------------ BOM upload */
function pickBom(): void {
  bomInput.value?.click()
}

function onBomInput(event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) void uploadBom(file)
  input.value = ''
}

function onBomDrop(event: DragEvent): void {
  const file = event.dataTransfer?.files?.[0]
  if (file) void uploadBom(file)
}

async function uploadBom(file: File): Promise<void> {
  const lower = file.name.toLowerCase()
  if (!lower.endsWith('.xlsx') && !lower.endsWith('.csv')) {
    toast('请选择 .xlsx 或 .csv 格式的 BOM', 'warn')
    return
  }
  uploading.value = true
  try {
    const form = new FormData()
    form.append('file', file)
    const result = await api.post<BOMResult>(`/projects/${projectId.value}/bom`, form)
    toast(`解析完成：${result.matched}/${result.total} 自动匹配`)
    await refreshPreservingScroll()
  } catch (err) {
    toast(errorMessage(err), 'err')
  } finally {
    uploading.value = false
  }
}

/* ------------------------------------------------------------ item actions */
async function rematch(): Promise<void> {
  if (busy.value) return
  busy.value = true
  try {
    const result = await api.post<RematchResult>(`/projects/${projectId.value}/rematch`)
    toast(`已匹配 ${result.matched} 行，剩余 ${result.remaining} 行未匹配`)
    await refreshPreservingScroll()
  } catch (err) {
    toast(errorMessage(err), 'err')
  } finally {
    busy.value = false
  }
}

const newCompOpen = ref(false)
const newCompTarget = ref<ProjectItem | null>(null)
const newCompPrefill = computed<ComponentPrefill | null>(() => {
  const item = newCompTarget.value
  if (!item) return null
  const inferredCat = item.inferred_category || '其他'
  const catDefaultLoss = settings.value?.loss_categories?.includes(inferredCat) ?? false
  let lossMode: LossMode
  if (!item.no_loss === catDefaultLoss) lossMode = 'default'
  else if (!item.no_loss) lossMode = 'enabled'
  else lossMode = 'disabled'
  return {
    name: item.name,
    footprint: item.footprint,
    category: inferredCat,
    note: '',
    no_loss: item.no_loss,
    loss_mode: lossMode,
  }
})

function openNewComponent(item: ProjectItem): void {
  newCompTarget.value = item
  newCompOpen.value = true
}

async function saveNewComponent(payload: ComponentInput): Promise<void> {
  const target = newCompTarget.value
  if (!target) return
  const result = await api.post<CreatedComponentResult>(
    `/projects/${projectId.value}/items/${target.id}/newcomponent`,
    payload,
  )
  toast(result.location ? `已创建元件并绑定（位置 ${result.location}）` : '已创建元件并绑定')
  await refreshPreservingScroll()
}

const togglingLossId = ref<number | null>(null)

async function toggleItemLoss(item: ProjectItem): Promise<void> {
  if (!isDraft.value || togglingLossId.value !== null) return
  togglingLossId.value = item.id
  try {
    const result = await api.post<ProjectDetail>(
      `/projects/${projectId.value}/items/${item.id}/loss`,
      { no_loss: !item.no_loss },
    )
    applyDetail(result)
    toast(item.no_loss ? '已恢复计入损耗' : '已设为免损耗')
  } catch (err) {
    toast(errorMessage(err), 'err')
  } finally {
    togglingLossId.value = null
  }
}

async function deleteItem(item: ProjectItem): Promise<void> {
  const ok = await confirmDialog(`删除 BOM 行「${item.name}」？`, '删除 BOM 行')
  if (!ok) return
  try {
    await api.del(`/projects/${projectId.value}/items/${item.id}`)
    toast('已删除')
    await refreshPreservingScroll()
  } catch (err) {
    toast(errorMessage(err), 'err')
  }
}

async function unbindItem(item: ProjectItem): Promise<void> {
  const ok = await confirmDialog(`解除「${item.name}」与当前元件的绑定？`, '解绑元件')
  if (!ok) return
  try {
    await api.post(`/projects/${projectId.value}/items/${item.id}/bind`, { component_id: 0 })
    toast('已解绑')
    await refreshPreservingScroll()
  } catch (err) {
    toast(errorMessage(err), 'err')
  }
}

/* ------------------------------------------------------------ bind modal */
const bindOpen = ref(false)
const bindTarget = ref<ProjectItem | null>(null)
const bindSearch = ref('')
const bindSelected = ref(0)

const bindTargets = computed(() => scoreBindTargets(bindTarget.value, components.value))
const bindList = computed(() => rankBindCandidates(bindTargets.value, bindSearch.value))
const quickBinding = ref(false)

function openBind(item: ProjectItem): void {
  bindTarget.value = item
  bindSelected.value = item.component_id ?? 0
  bindSearch.value = ''
  bindOpen.value = true
}

async function saveBind(): Promise<void> {
  const target = bindTarget.value
  if (!target) return
  if (!bindSelected.value) throw new Error('请选择一个元件')
  await api.post(`/projects/${projectId.value}/items/${target.id}/bind`, {
    component_id: bindSelected.value,
  })
  toast('已绑定')
  void refreshPreservingScroll()
}

async function quickBind(componentId: number): Promise<void> {
  if (quickBinding.value) return
  bindSelected.value = componentId
  quickBinding.value = true
  try {
    await saveBind()
    bindOpen.value = false
  } catch (err) {
    toast(errorMessage(err), 'err')
  } finally {
    quickBinding.value = false
  }
}

/* ------------------------------------------------------------ purchase modal */
const purchaseOpen = ref(false)
const purchaseTarget = ref<ProjectItem | null>(null)
const purchaseQty = ref(1)
const purchasePrice = ref<number | ''>('')

function openPurchase(item: ProjectItem): void {
  purchaseTarget.value = item
  purchaseQty.value = Math.max(1, item.shortage)
  purchasePrice.value =
    item.component && item.component.unit_price > 0 ? item.component.unit_price : ''
  purchaseOpen.value = true
}

async function savePurchase(): Promise<void> {
  const target = purchaseTarget.value
  if (!target) return
  const qty = Math.floor(Number(purchaseQty.value || 0))
  if (qty <= 0) throw new Error('购买数量需要为正数')
  const price = Number(purchasePrice.value || 0)
  if (price < 0) throw new Error('单价不能为负数')
  const result = await api.post<ProjectDetail>(`/projects/${projectId.value}/purchase`, {
    items: [{ item_id: target.id, qty, unit_price: price }],
  })
  applyDetail(result)
  toast(`已入库 ${qty} 件`)
}

/* ------------------------------------------------------------ extra purchases */
const extraOpen = ref(false)
const extraKind = ref('pcb')
const extraQty = ref(1)
const extraCost = ref<number | ''>('')
const extraNote = ref('')

function openExtra(kind: string, qty: number): void {
  extraKind.value = kind
  extraQty.value = Math.max(1, qty)
  extraCost.value = ''
  extraNote.value = ''
  extraOpen.value = true
}

async function saveExtra(): Promise<void> {
  const qty = Math.floor(Number(extraQty.value || 0))
  if (qty <= 0) throw new Error('数量需要为正数')
  const cost = Number(extraCost.value || 0)
  if (cost < 0) throw new Error('成本不能为负数')
  const result = await api.post<ProjectDetail>(`/projects/${projectId.value}/purchases`, {
    kind: extraKind.value,
    qty,
    cost,
    note: extraNote.value.trim(),
  })
  applyDetail(result)
  toast('已记录采购成本')
}

/* ------------------------------------------------------------ extra losses */
const lossOpen = ref(false)
const lossMode = ref<'component' | 'custom'>('component')
const lossSearch = ref('')
const lossComponentId = ref<number | null>(null)
const lossQty = ref<number | ''>(1)
const lossUnitPrice = ref<number | ''>('')
const lossDeductStock = ref(true)
const lossCost = ref<number | ''>('')
const lossName = ref('')
const lossNote = ref('')

const lossSelectedComponent = computed(
  () => components.value.find((component) => component.id === lossComponentId.value) ?? null,
)
const lossComponentList = computed(() => {
  const needle = lossSearch.value.trim().toLowerCase()
  if (!needle) return components.value
  return components.value.filter((component) =>
    [component.name, component.footprint, component.category, component.aliases, component.alias_list.join(' ')]
      .join(' ')
      .toLowerCase()
      .includes(needle),
  )
})
const lossSubtotal = computed(
  () => Math.max(0, Number(lossQty.value || 0)) * Math.max(0, Number(lossUnitPrice.value || 0)),
)

function selectLossComponent(component: Component): void {
  lossComponentId.value = component.id
  lossUnitPrice.value = component.unit_price
}

function openLossModal(componentId?: number | null): void {
  lossMode.value = 'component'
  lossSearch.value = ''
  lossQty.value = 1
  lossDeductStock.value = true
  lossCost.value = ''
  lossName.value = ''
  lossNote.value = ''
  lossUnitPrice.value = ''
  const selected =
    componentId !== null && componentId !== undefined
      ? components.value.find((component) => component.id === componentId) ?? null
      : null
  lossComponentId.value = selected?.id ?? null
  if (selected) lossUnitPrice.value = selected.unit_price
  lossOpen.value = true
}

async function saveLoss(): Promise<void> {
  const qty = Math.floor(Number(lossQty.value || 0))
  if (qty <= 0) throw new Error('数量需要为正数')
  const payload: ProjectLossInput = {
    qty,
    deduct_stock: false,
    note: lossNote.value.trim(),
  }
  if (lossMode.value === 'component') {
    const component = lossSelectedComponent.value
    if (!component) throw new Error('请选择元件')
    const unitPrice = Number(lossUnitPrice.value || 0)
    if (unitPrice < 0) throw new Error('单价不能为负数')
    payload.component_id = component.id
    payload.name = component.name
    payload.footprint = component.footprint
    payload.unit_price = unitPrice
    payload.deduct_stock = lossDeductStock.value
  } else {
    const name = lossName.value.trim()
    if (!name) throw new Error('损耗名称不能为空')
    const cost = Number(lossCost.value || 0)
    if (cost < 0) throw new Error('费用不能为负数')
    payload.name = name
    payload.cost = cost
  }
  const result = await api.post<ProjectDetail>(`/projects/${projectId.value}/losses`, payload)
  applyDetail(result)
  void refreshComponents()
  toast('已记录额外损耗')
}

async function deleteLoss(loss: ProjectLoss): Promise<void> {
  const ok = await confirmDialog(
    `确定撤销额外损耗「${loss.name} ×${loss.qty}」？${loss.deduct_stock ? '（将自动退回已扣减的库存）' : ''}`,
    '撤销额外损耗',
  )
  if (!ok) return
  try {
    const result = await api.del<ProjectDetail>(`/projects/${projectId.value}/losses/${loss.id}`)
    applyDetail(result)
    void refreshComponents()
    toast('已撤销额外损耗')
  } catch (err) {
    toast(errorMessage(err), 'err')
  }
}

/* ------------------------------------------------------------ project actions */
async function confirmProject(): Promise<void> {
  const ok = await confirmDialog(
    '确认项目后将按需求量扣除库存（不足部分即为缺件），进入「进行中」。继续？',
    '确认项目',
  )
  if (!ok) return
  try {
    const result = await api.post<ProjectDetail>(`/projects/${projectId.value}/confirm`)
    applyDetail(result)
    toast('已确认，项目进行中')
  } catch (err) {
    toast(errorMessage(err), 'err')
  }
}

async function completeProject(): Promise<void> {
  const ok = await confirmDialog(
    '标记为已完成？消耗的元件将不再退回（缺件需全部补齐才能完成）。',
    '标记完成',
  )
  if (!ok) return
  try {
    const result = await api.post<ProjectDetail>(`/projects/${projectId.value}/complete`)
    applyDetail(result)
    toast('项目已完成')
  } catch (err) {
    toast(errorMessage(err), 'err')
  }
}

async function closeProject(): Promise<void> {
  const ok = await confirmDialog(
    '关闭将退回该项目全部占用的元件，并彻底删除该项目（不可恢复）。确定？',
    '关闭并删除',
  )
  if (!ok) return
  try {
    await api.post(`/projects/${projectId.value}/close`)
    toast('已关闭删除，元件已退回')
    void router.push('/projects')
  } catch (err) {
    toast(errorMessage(err), 'err')
  }
}

/* ------------------------------------------------------------ edit modal */
interface EditForm {
  name: string
  board_count: number
  loss_ratio: number | ''
  needs_pcb: boolean
  needs_stencil: boolean
  other_cost: number
  note: string
}

const editOpen = ref(false)
const editForm = reactive<EditForm>({
  name: '',
  board_count: 1,
  loss_ratio: '',
  needs_pcb: false,
  needs_stencil: false,
  other_cost: 0,
  note: '',
})

function openEdit(): void {
  const current = project.value
  if (!current) return
  editForm.name = current.name
  editForm.board_count = current.board_count
  editForm.loss_ratio = current.loss_ratio ?? ''
  editForm.needs_pcb = current.needs_pcb
  editForm.needs_stencil = current.needs_stencil
  editForm.other_cost = current.other_cost
  editForm.note = current.note
  editOpen.value = true
}

async function saveEdit(): Promise<void> {
  const current = project.value
  if (!current) return
  const payload: ProjectInput = {
    name: editForm.name.trim(),
    board_count: Math.max(1, Math.floor(Number(editForm.board_count || 1))),
    loss_ratio: editForm.loss_ratio === '' ? null : Number(editForm.loss_ratio),
    needs_pcb: editForm.needs_pcb,
    pcb_cost: current.pcb_cost,
    needs_stencil: editForm.needs_stencil,
    stencil_cost: current.stencil_cost,
    other_cost: Number(editForm.other_cost || 0),
    note: editForm.note.trim(),
  }
  const result = await api.put<ProjectDetail>(`/projects/${projectId.value}`, payload)
  applyDetail(result)
  toast('项目信息已保存')
}

/* ------------------------------------------------------------ revenue / clone */
const revenueOpen = ref(false)
const revenueInput = ref<number | ''>('')

function openRevenue(): void {
  revenueInput.value = project.value?.revenue ?? ''
  revenueOpen.value = true
}

async function saveRevenue(): Promise<void> {
  const revenue = revenueInput.value === '' ? null : Number(revenueInput.value)
  if (revenue !== null && revenue < 0) throw new Error('收益不能为负数')
  const result = await api.post<ProjectDetail>(`/projects/${projectId.value}/revenue`, { revenue })
  applyDetail(result)
  toast('收益已更新')
}

const cloneOpen = ref(false)
const cloneBoard = ref(1)
const clonePcb = ref(false)
const cloneStencil = ref(false)

function openClone(): void {
  cloneBoard.value = 1
  clonePcb.value = project.value?.needs_pcb ?? false
  cloneStencil.value = project.value?.needs_stencil ?? false
  cloneOpen.value = true
}

async function saveClone(): Promise<void> {
  const payload: CloneInput = {
    board_count: Math.max(1, Math.floor(Number(cloneBoard.value || 1))),
    needs_pcb: clonePcb.value,
    needs_stencil: cloneStencil.value,
  }
  const result = await api.post<{ id: number; name: string }>(
    `/projects/${projectId.value}/clone`,
    payload,
  )
  toast(`已创建：${result.name}`)
  void router.push(`/projects/${result.id}`)
}

watch(
  () => route.params.id,
  () => {
    detail.value = null
    loadPickedForProject()
    void load()
  },
)

onMounted(() => {
  loadPickedForProject()
  void load()
})
</script>

<template>
  <div>
    <div v-if="loading" class="loading">加载中…</div>
    <div v-else-if="error" class="danger-box">
      {{ error }}
      <div class="mt8"><RouterLink class="link" to="/projects">← 返回项目列表</RouterLink></div>
    </div>
    <template v-else-if="detail && project">
      <div class="page-head">
        <button class="btn sm" type="button" @click="router.push('/projects')">← 返回列表</button>
        <h1>{{ project.name }}</h1>
        <span class="tag" :class="projectStatusTag[project.status]">
          {{ projectStatusName[project.status] || project.status }}
        </span>
        <span class="muted small">创建于 {{ fmtDate(project.created_at) }}</span>
        <span class="spacer"></span>
        <button class="btn sm" type="button" @click="openEdit">编辑信息</button>
        <button v-if="isActive || isDone" class="btn sm" type="button" @click="openRevenue">
          {{ project.revenue === null ? '填写收益' : '修改收益' }}
        </button>
        <button v-if="isDone" class="btn sm primary" type="button" @click="openClone">↻ 返单</button>
      </div>

      <div class="card">
        <div class="status-row" style="margin-bottom: 12px">
          <span>板数 <b>{{ fmtNum(project.board_count) }}</b></span>
          <span>
            损耗 <b>{{ project.loss_ratio_effective }}%</b>
            <span v-if="project.loss_ratio === null" class="muted small">(全局)</span>
          </span>
          <span v-if="project.needs_pcb" class="tag org">PCB打板</span>
          <span v-if="project.needs_stencil" class="tag org">钢网</span>
          <span v-if="project.note" class="muted small">备注：{{ project.note }}</span>
        </div>
        <div class="grid-stats" style="grid-template-columns: repeat(auto-fill, minmax(180px, 1fr)); margin-bottom: 0">
          <template v-if="isDraft">
            <div class="stat">
              <div class="k">预计元件成本</div>
              <div class="v">{{ fmtMoney(detail.estimated_cost_components) }}</div>
              <div class="small muted">按已绑定元件单价试算</div>
            </div>
            <div class="stat">
              <div class="k">PCB / 钢网 / 其他</div>
              <div class="v">{{ fmtMoney(detail.cost_extra) }}</div>
            </div>
            <div class="stat">
              <div class="k">预计总成本</div>
              <div class="v org">{{ fmtMoney(detail.estimated_cost_total) }}</div>
              <div class="small muted">确认后按实际占用结算</div>
            </div>
            <div class="stat">
              <div class="k">预计单板成本</div>
              <div class="v acc">{{ fmtMoney(detail.estimated_cost_per_board) }}</div>
              <div class="small muted">按 {{ fmtNum(project.board_count) }} 块均摊</div>
            </div>
          </template>
          <template v-else>
            <div class="stat">
              <div class="k">元件成本</div>
              <div class="v">{{ fmtMoney(detail.cost_components) }}</div>
              <div v-if="detail.cost_bought > 0" class="small muted">采购总支出 {{ fmtMoney(detail.cost_bought) }}</div>
            </div>
            <div class="stat">
              <div class="k">额外损耗 / 打板 / 其他</div>
              <div class="v">{{ fmtMoney(detail.cost_losses + detail.cost_extra) }}</div>
              <div v-if="detail.cost_losses > 0" class="small muted">
                额外损耗 {{ fmtMoney(detail.cost_losses) }} · 打板/其他 {{ fmtMoney(detail.cost_extra) }}
              </div>
            </div>
            <div class="stat">
              <div class="k">项目总成本</div>
              <div class="v org">{{ fmtMoney(detail.cost_total) }}</div>
            </div>
            <div class="stat">
              <div class="k">单板均摊成本</div>
              <div class="v acc">{{ fmtMoney(detail.cost_per_board) }}</div>
              <div class="small muted">按 {{ fmtNum(project.board_count) }} 块均摊</div>
            </div>
            <div class="stat">
              <div class="k">收益 / 毛利</div>
              <div class="v" :class="profit === null ? '' : profit >= 0 ? 'grn' : 'red'">
                {{ project.revenue === null ? '未填' : fmtMoney(project.revenue) }}
                /
                {{ profit === null ? '—' : fmtMoney(profit) }}
              </div>
              <div v-if="profit !== null" class="small muted">
                单板毛利 {{ fmtMoney(profit / Math.max(1, project.board_count)) }}
              </div>
            </div>
          </template>
        </div>
      </div>

      <div v-if="isDraft" class="card">
        <h2>上传 BOM <span class="sub">立创 .xlsx / .csv</span></h2>
        <div
          class="dropzone"
          role="button"
          tabindex="0"
          @click="pickBom"
          @keydown.enter.prevent="pickBom"
          @dragover.prevent
          @dragenter.prevent
          @drop.prevent="onBomDrop"
        >
          <svg class="dz-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">
            <path d="M12 15V4" /><path d="m7.5 8.5 4.5-4.5 4.5 4.5" />
            <path d="M4.5 15.5v1.8a1.7 1.7 0 0 0 1.7 1.7h11.6a1.7 1.7 0 0 0 1.7-1.7v-1.8" />
          </svg>
          <div class="dz-name">
            {{ uploading ? '上传解析中…' : '点击或拖入 BOM 文件' }}
            <div class="small muted">支持 .xlsx / .csv，重新上传会覆盖现有条目</div>
          </div>
        </div>
        <input ref="bomInput" type="file" accept=".xlsx,.csv" style="display: none" @change="onBomInput" />
      </div>

      <div class="card">
        <h2>
          物料清单
          <span class="sub">
            <template v-if="!isDraft && mergeByComponent">
              {{ allDisplayRows.length }} 种元件（原 {{ detail.items.length }} 行）
            </template>
            <template v-else>{{ detail.items.length }} 行</template>
          </span>
          <span v-if="!isDraft && detail.shortage_total === 0" class="tag green">全部已齐</span>
          <span v-else-if="!isDraft" class="tag org">缺 {{ fmtNum(detail.shortage_total) }} 件</span>
        </h2>
        <div v-if="isDraft && detail.items.length && unboundCount > 0" class="bar" style="margin-bottom: 12px">
          <span class="tag red">{{ unboundCount }} 行未匹配</span>
          <button class="btn sm" type="button" :disabled="busy" @click="rematch">重新匹配</button>
        </div>

        <div v-if="!detail.items.length" class="empty">
          尚未上传 BOM{{ isDraft ? '，请先上传立创 BOM 文件' : '' }}
        </div>
        <template v-else>
          <div v-if="!isDraft" class="bom-toolbar">
            <div class="seg" role="group" aria-label="排序方式">
              <button
                type="button"
                class="seg-btn"
                :class="{ active: bomSort === 'bom' }"
                @click="bomSort = 'bom'"
              >
                BOM 原序
              </button>
              <button
                type="button"
                class="seg-btn"
                :class="{ active: bomSort === 'location' }"
                @click="bomSort = 'location'"
              >
                按位置
              </button>
            </div>
            <div class="seg" role="group" aria-label="视图方式">
              <button
                type="button"
                class="seg-btn"
                :class="{ active: !mergeByComponent }"
                @click="mergeByComponent = false"
              >
                按 BOM 行
              </button>
              <button
                type="button"
                class="seg-btn"
                :class="{ active: mergeByComponent }"
                @click="mergeByComponent = true"
              >
                合并同元件
              </button>
            </div>
            <span class="tag blue">已备 {{ pickedRowCount }}/{{ allDisplayRows.length }}</span>
            <label class="flt">
              <input v-model="onlyUnpicked" type="checkbox" />
              只看未备
            </label>
            <button
              v-if="prunedPickedIds.size > 0"
              class="btn sm ghost"
              type="button"
              @click="clearPicked"
            >
              清空勾选
            </button>
            <span class="spacer"></span>
            <button
              type="button"
              class="btn sm"
              :class="{ 'active-toggle': showFinance }"
              @click="showFinance = !showFinance"
            >
              成本/采购明细
            </button>
          </div>

          <template v-if="isDraft">
            <div v-if="!isMobile" class="desktop-only table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>#</th><th>元件 / 封装</th><th>位号</th><th class="num">单板量</th>
                    <th class="num">需求量</th><th class="num">预计占用</th><th class="num">已购买</th>
                    <th class="num">预计缺件</th><th class="num">预计成本</th><th>库存匹配</th><th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(item, index) in detail.items" :key="item.id" :style="item.component_id === null ? 'background: rgba(242,105,109,.07)' : ''">
                    <td class="num">{{ index + 1 }}</td>
                    <td>
                      <b>{{ item.name }}</b>
                      <span class="sub">{{ item.footprint || '封装?' }}</span>
                    </td>
                    <td class="small">{{ item.designator || '—' }}</td>
                    <td class="num">{{ fmtNum(item.qty_per_board) }}</td>
                    <td class="num">
                      <b>{{ fmtNum(item.needed) }}</b>
                      <span class="sub">
                        ×{{ fmtNum(project.board_count) }}
                        <button
                          type="button"
                          class="loss-toggle"
                          :class="{ exempt: item.no_loss }"
                          :disabled="togglingLossId === item.id"
                          :title="item.no_loss ? '当前免损耗，点击改为计入项目损耗' : '当前计入项目损耗，点击改为免损耗'"
                          @click="toggleItemLoss(item)"
                        >
                          {{ item.no_loss ? '免损耗' : `+${project.loss_ratio_effective}%` }}
                        </button>
                      </span>
                    </td>
                    <td class="num">{{ fmtNum(item.estimated_occupied) }}</td>
                    <td class="num">{{ fmtNum(item.bought) }}</td>
                    <td class="num">
                      <b v-if="item.shortage > 0" class="warn-text">{{ fmtNum(item.shortage) }}</b>
                      <span v-else class="muted">0</span>
                    </td>
                    <td class="num">{{ fmtMoney(item.estimated_cost) }}</td>
                    <td>
                      <template v-if="item.component">
                        <b>{{ item.component.name }}</b>
                        <span v-if="item.component.location" class="loc-pill">{{ item.component.location }}</span>
                        <span class="sub">{{ item.component.footprint || '无封装' }} · 库存 {{ fmtNum(item.component.qty) }}</span>
                      </template>
                      <span v-else class="tag red">未匹配</span>
                    </td>
                    <td>
                      <div class="bar" style="flex-wrap: nowrap">
                        <template v-if="item.component_id === null">
                          <button class="btn sm" type="button" @click="openBind(item)">绑定</button>
                          <button class="btn sm" type="button" @click="openNewComponent(item)">建新元件</button>
                        </template>
                        <template v-else>
                          <button class="btn sm ghost" type="button" @click="openBind(item)">改绑</button>
                          <button class="btn sm ghost" type="button" @click="unbindItem(item)">解绑</button>
                        </template>
                        <button class="btn sm danger" type="button" @click="deleteItem(item)">删行</button>
                      </div>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>

            <div v-else class="mobile-only m-list">
              <div
                v-for="(item, index) in detail.items"
                :key="item.id"
                class="m-card"
                :class="{ 'draft-unmatched': item.component_id === null }"
              >
                <div class="m-card-head">
                  <div>
                    <div class="m-title">{{ index + 1 }}. {{ item.name }}</div>
                    <div class="m-sub">{{ item.footprint || '封装?' }} · {{ item.designator || '—' }}</div>
                  </div>
                  <span v-if="item.component" class="tag green">已匹配</span>
                  <span v-else class="tag red">未匹配</span>
                </div>
                <div class="m-row">
                  <span class="m-label">单板量 / 需求量</span>
                  <span class="m-value">
                    {{ fmtNum(item.qty_per_board) }} / {{ fmtNum(item.needed) }}
                    ×{{ fmtNum(project.board_count) }}
                    <button
                      type="button"
                      class="loss-toggle"
                      :class="{ exempt: item.no_loss }"
                      :disabled="togglingLossId === item.id"
                      :title="item.no_loss ? '当前免损耗，点击改为计入项目损耗' : '当前计入项目损耗，点击改为免损耗'"
                      @click="toggleItemLoss(item)"
                    >
                      {{ item.no_loss ? '免损耗' : `+${project.loss_ratio_effective}%` }}
                    </button>
                  </span>
                </div>
                <div class="m-row"><span class="m-label">预计占用 / 已购买</span><span class="m-value">{{ fmtNum(item.estimated_occupied) }} / {{ fmtNum(item.bought) }}</span></div>
                <div class="m-row"><span class="m-label">预计缺件</span><span class="m-value" :class="item.shortage > 0 ? 'warn-text' : ''">{{ fmtNum(item.shortage) }}</span></div>
                <div class="m-row"><span class="m-label">预计成本</span><span class="m-value">{{ fmtMoney(item.estimated_cost) }}</span></div>
                <div class="m-row">
                  <span class="m-label">库存匹配</span>
                  <span class="m-value">
                    <template v-if="item.component">
                      {{ item.component.name }}
                      <span v-if="item.component.location" class="loc-pill">{{ item.component.location }}</span>
                      · {{ item.component.footprint || '无封装' }} · 库存 {{ fmtNum(item.component.qty) }}
                    </template>
                    <template v-else>—</template>
                  </span>
                </div>
                <div class="m-actions">
                  <template v-if="item.component_id === null">
                    <button class="btn sm" type="button" @click="openBind(item)">绑定</button>
                    <button class="btn sm" type="button" @click="openNewComponent(item)">建新元件</button>
                  </template>
                  <template v-else>
                    <button class="btn sm ghost" type="button" @click="openBind(item)">改绑</button>
                    <button class="btn sm ghost" type="button" @click="unbindItem(item)">解绑</button>
                  </template>
                  <button class="btn sm danger" type="button" @click="deleteItem(item)">删行</button>
                </div>
              </div>
            </div>
          </template>

          <template v-else>
            <div v-if="!visibleRows.length" class="empty">
              全部物料已备齐 ✓
              <div class="mt8">
                <button class="btn sm" type="button" @click="onlyUnpicked = false">显示全部</button>
              </div>
            </div>
            <template v-else>
              <div v-if="!isMobile" class="desktop-only table-wrap">
                <table>
                  <thead>
                    <tr>
                      <th class="col-check">
                        <input
                          type="checkbox"
                          :checked="allVisiblePicked"
                          :indeterminate.prop="someVisiblePicked"
                          aria-label="全选/取消全选"
                          @change="toggleAllVisible"
                        />
                      </th>
                      <th>#</th>
                      <th>位置</th>
                      <th>{{ mergeByComponent ? '库存元件 / 封装' : '元件 / 封装' }}</th>
                      <th v-if="!mergeByComponent">库存匹配</th>
                      <th>位号</th>
                      <th class="num">单板量</th>
                      <th class="num">需求量</th>
                      <th v-if="showFinance" class="num">已占用</th>
                      <th v-if="showFinance" class="num">已购买</th>
                      <th v-if="showFinance" class="num">缺件</th>
                      <th v-if="showFinance" class="num">归属成本</th>
                      <th v-if="!showFinance && detail.shortage_total > 0" class="num">缺件</th>
                      <th>操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr
                      v-for="(row, index) in visibleRows"
                      :key="row.key"
                      :class="{ 'row-picked': isRowPicked(row, prunedPickedIds) }"
                    >
                      <td class="col-check">
                        <input
                          type="checkbox"
                          :checked="isRowPicked(row, prunedPickedIds)"
                          :indeterminate.prop="isRowPartial(row, prunedPickedIds)"
                          @change="toggleRowPickedState(row)"
                        />
                      </td>
                      <td class="num">{{ index + 1 }}</td>
                      <td>
                        <span v-if="row.location" class="loc-pill">{{ row.location }}</span>
                        <span v-else class="muted">—</span>
                      </td>
                      <td>
                        <template v-if="!mergeByComponent">
                          <b class="item-title">{{ row.name }}</b>
                          <span class="sub">{{ row.footprint || '封装?' }}</span>
                        </template>
                        <template v-else>
                          <b class="item-title">{{ row.name }}</b>
                          <span v-if="row.items.length > 1" class="tag blue merge-badge">合并 {{ row.items.length }} 行</span>
                          <span class="sub">
                            {{ row.footprint || '无封装' }}<template v-if="row.component"> · 库存 {{ fmtNum(row.component.qty) }}</template>
                          </span>
                          <span v-if="row.bomNames.some((name) => name !== row.name)" class="sub">
                            BOM: {{ row.bomNames.join(' / ') }}
                          </span>
                        </template>
                      </td>
                      <td v-if="!mergeByComponent">
                        <template v-if="row.component">
                          <b>{{ row.component.name }}</b>
                          <span class="sub">{{ row.component.footprint || '无封装' }} · 库存 {{ fmtNum(row.component.qty) }}</span>
                        </template>
                        <span v-else class="tag red">未匹配</span>
                      </td>
                      <td class="small col-desig">{{ row.designator || '—' }}</td>
                      <td class="num">{{ fmtNum(row.qtyPerBoard) }}</td>
                      <td class="num">
                        <b>{{ fmtNum(row.needed) }}</b>
                        <span v-if="row.merged && row.items.length > 1" class="sub">{{ row.neededParts.join(' + ') }}</span>
                        <span v-else class="sub">
                          ×{{ fmtNum(project.board_count) }} ({{ row.noLoss ? '免损耗' : `+${project.loss_ratio_effective}%` }})
                        </span>
                      </td>
                      <td v-if="showFinance" class="num">{{ fmtNum(row.occupied) }}</td>
                      <td v-if="showFinance" class="num">{{ fmtNum(row.bought) }}</td>
                      <td v-if="showFinance" class="num">
                        <b v-if="row.shortage > 0" class="warn-text">{{ fmtNum(row.shortage) }}</b>
                        <span v-else class="muted">0</span>
                      </td>
                      <td v-if="showFinance" class="num">{{ fmtMoney(row.allocatedCost) }}</td>
                      <td v-if="!showFinance && detail.shortage_total > 0" class="num">
                        <b v-if="row.shortage > 0" class="warn-text">{{ fmtNum(row.shortage) }}</b>
                        <span v-else class="muted">0</span>
                      </td>
                      <td>
                        <div class="bar">
                          <template v-if="row.shortage > 0">
                            <button
                              v-if="row.shortageItems.length === 1"
                              class="btn sm"
                              type="button"
                              @click="openPurchase(row.shortageItems[0])"
                            >
                              采购 {{ fmtNum(row.shortageItems[0].shortage) }}
                            </button>
                            <template v-else>
                              <button
                                v-for="sItem in row.shortageItems"
                                :key="sItem.id"
                                class="btn sm"
                                type="button"
                                @click="openPurchase(sItem)"
                              >
                                采购 {{ sItem.name }}({{ fmtNum(sItem.shortage) }})
                              </button>
                            </template>
                          </template>
                          <span v-else-if="detail.shortage_total > 0" class="tag green">已齐</span>
                          <button
                            v-if="row.component"
                            class="btn sm ghost"
                            type="button"
                            @click="openLossModal(row.component.id)"
                          >
                            ＋损耗
                          </button>
                        </div>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>

              <div v-else class="mobile-only m-list">
                <div
                  v-for="row in visibleRows"
                  :key="row.key"
                  class="m-card"
                  :class="{ picked: isRowPicked(row, prunedPickedIds) }"
                >
                  <div class="m-card-head">
                    <div class="m-pick-head">
                      <input
                        type="checkbox"
                        :checked="isRowPicked(row, prunedPickedIds)"
                        :indeterminate.prop="isRowPartial(row, prunedPickedIds)"
                        @change="toggleRowPickedState(row)"
                      />
                      <div class="m-pick-text">
                        <div class="m-title item-title">
                          {{ row.name }}
                          <span v-if="row.merged && row.items.length > 1" class="tag blue merge-badge">
                            合并 {{ row.items.length }} 行
                          </span>
                        </div>
                        <div class="m-sub">{{ row.footprint || '无封装' }}</div>
                      </div>
                    </div>
                    <span v-if="row.location" class="loc-pill">{{ row.location }}</span>
                    <span v-else class="tag gray">无位置</span>
                  </div>
                  <div class="m-row">
                    <span class="m-label">位号</span>
                    <span class="m-value">{{ row.designator || '—' }}</span>
                  </div>
                  <div class="m-row">
                    <span class="m-label">单板 / 需求</span>
                    <span class="m-value">
                      {{ fmtNum(row.qtyPerBoard) }} / <b>{{ fmtNum(row.needed) }}</b>
                      <template v-if="row.merged && row.items.length > 1">
                        （{{ row.neededParts.join(' + ') }}）
                      </template>
                      <template v-else>
                        （×{{ fmtNum(project.board_count) }} {{ row.noLoss ? '免损耗' : `+${project.loss_ratio_effective}%` }}）
                      </template>
                    </span>
                  </div>
                  <div v-if="!mergeByComponent" class="m-row">
                    <span class="m-label">库存匹配</span>
                    <span class="m-value">
                      <template v-if="row.component">
                        {{ row.component.name }} · {{ row.component.footprint || '无封装' }} · 库存
                        {{ fmtNum(row.component.qty) }}
                      </template>
                      <span v-else class="tag red">未匹配</span>
                    </span>
                  </div>
                  <template v-else>
                    <div v-if="row.bomNames.some((name) => name !== row.name)" class="m-row">
                      <span class="m-label">BOM 原名</span>
                      <span class="m-value">{{ row.bomNames.join(' / ') }}</span>
                    </div>
                    <div class="m-row">
                      <span class="m-label">当前库存</span>
                      <span class="m-value">{{ row.component ? fmtNum(row.component.qty) : '—' }}</span>
                    </div>
                  </template>
                  <div v-if="row.shortage > 0 || showFinance" class="m-row">
                    <span class="m-label">缺件</span>
                    <span class="m-value" :class="row.shortage > 0 ? 'warn-text' : ''">{{ fmtNum(row.shortage) }}</span>
                  </div>
                  <template v-if="showFinance">
                    <div class="m-row">
                      <span class="m-label">已占用 / 已购买</span>
                      <span class="m-value">{{ fmtNum(row.occupied) }} / {{ fmtNum(row.bought) }}</span>
                    </div>
                    <div class="m-row">
                      <span class="m-label">归属成本</span>
                      <span class="m-value">{{ fmtMoney(row.allocatedCost) }}</span>
                    </div>
                  </template>
                  <div class="m-actions">
                    <template v-if="row.shortage > 0">
                      <button
                        v-if="row.shortageItems.length === 1"
                        class="btn sm"
                        type="button"
                        @click="openPurchase(row.shortageItems[0])"
                      >
                        采购 {{ fmtNum(row.shortageItems[0].shortage) }}
                      </button>
                      <template v-else>
                        <button
                          v-for="sItem in row.shortageItems"
                          :key="sItem.id"
                          class="btn sm"
                          type="button"
                          @click="openPurchase(sItem)"
                        >
                          采购 {{ sItem.name }}({{ fmtNum(sItem.shortage) }})
                        </button>
                      </template>
                    </template>
                    <span v-else-if="detail.shortage_total > 0" class="tag green">已齐</span>
                    <button
                      v-if="row.component"
                      class="btn sm ghost"
                      type="button"
                      @click="openLossModal(row.component.id)"
                    >
                      ＋损耗
                    </button>
                  </div>
                </div>
              </div>
            </template>
          </template>

          <div class="bar mt12">
            <template v-if="isDraft">
              <span class="muted small">预计缺件合计：<b :class="detail.shortage_total > 0 ? 'warn-text' : ''">{{ fmtNum(detail.shortage_total) }}</b> 件</span>
              <span class="muted small">按当前实时库存试算，确认项目后实际扣减库存</span>
            </template>
            <template v-else>
              <span v-if="detail.shortage_total > 0 || showFinance" class="muted small">
                缺件合计：<b :class="detail.shortage_total > 0 ? 'warn-text' : ''">{{ fmtNum(detail.shortage_total) }}</b> 件
              </span>
              <span class="muted small">已备 <b>{{ pickedRowCount }}</b> / {{ allDisplayRows.length }}</span>
            </template>
          </div>
        </template>
      </div>

      <div v-if="isActive || isDone || detail.losses.length > 0" class="card">
        <h2>
          额外损耗
          <span class="sub">{{ detail.losses.length }} 条 · 合计 {{ fmtMoney(detail.cost_losses) }}</span>
          <span class="spacer"></span>
          <button v-if="isActive || isDone" class="btn sm" type="button" @click="openLossModal()">
            ＋ 添加额外损耗
          </button>
        </h2>
        <div v-if="!detail.losses.length" class="empty">
          暂无额外损耗记录（焊接/调试中出现个别元件或耗材损耗时可在此单独记账）
        </div>
        <template v-else>
          <div v-if="!isMobile" class="desktop-only table-wrap">
            <table>
              <thead>
                <tr>
                  <th>名称 / 封装</th>
                  <th class="num">数量</th>
                  <th class="num">单价</th>
                  <th class="num">费用</th>
                  <th>库存</th>
                  <th>备注</th>
                  <th>时间</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="loss in detail.losses" :key="loss.id">
                  <td>
                    <b>{{ loss.name }}</b>
                    <span class="sub">{{ loss.footprint || '—' }}</span>
                  </td>
                  <td class="num">{{ fmtNum(loss.qty) }}</td>
                  <td class="num">{{ fmtUnitPrice(loss.unit_price) }}</td>
                  <td class="num">{{ fmtMoney(loss.cost) }}</td>
                  <td>
                    <span class="tag" :class="loss.deduct_stock ? 'org' : 'blue'">
                      {{ loss.deduct_stock ? '已扣库存' : '仅记费用' }}
                    </span>
                  </td>
                  <td class="small muted">{{ loss.note || '—' }}</td>
                  <td class="small muted">{{ fmtDate(loss.created_at) }}</td>
                  <td>
                    <button
                      v-if="isActive || isDone"
                      class="btn sm danger"
                      type="button"
                      @click="deleteLoss(loss)"
                    >
                      撤销
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="mobile-only m-list">
            <div v-for="loss in detail.losses" :key="loss.id" class="m-card">
              <div class="m-card-head">
                <div>
                  <div class="m-title">{{ loss.name }}</div>
                  <div class="m-sub">{{ loss.footprint || '—' }}</div>
                </div>
                <span class="tag" :class="loss.deduct_stock ? 'org' : 'blue'">
                  {{ loss.deduct_stock ? '已扣库存' : '仅记费用' }}
                </span>
              </div>
              <div class="m-row">
                <span class="m-label">数量 / 单价 / 费用</span>
                <span class="m-value">
                  {{ fmtNum(loss.qty) }} / {{ fmtUnitPrice(loss.unit_price) }} / {{ fmtMoney(loss.cost) }}
                </span>
              </div>
              <div class="m-row">
                <span class="m-label">备注</span>
                <span class="m-value">{{ loss.note || '—' }}</span>
              </div>
              <div class="m-row">
                <span class="m-label">时间</span>
                <span class="m-value">{{ fmtDate(loss.created_at) }}</span>
              </div>
              <div v-if="isActive || isDone" class="m-actions">
                <button class="btn sm danger" type="button" @click="deleteLoss(loss)">撤销</button>
              </div>
            </div>
          </div>
        </template>
      </div>

      <div v-if="project.needs_pcb || project.needs_stencil || detail.purchases.length" class="card">
        <h2>PCB / 钢网采购</h2>
        <div v-if="detail.purchases.length" class="table-wrap">
          <table>
            <thead><tr><th>类型</th><th class="num">数量</th><th class="num">成本</th><th>备注</th><th>时间</th></tr></thead>
            <tbody>
              <tr v-for="purchase in detail.purchases" :key="purchase.id">
                <td>{{ kindName[purchase.kind] || purchase.kind }}</td>
                <td class="num">{{ fmtNum(purchase.qty) }}</td>
                <td class="num">{{ fmtMoney(purchase.cost) }}</td>
                <td class="small muted">{{ purchase.note }}</td>
                <td class="small muted">{{ purchase.created_at }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <template v-if="isActive || isDone">
          <div v-for="item in detail.pending_purchases" :key="item.kind" class="bar mt8">
            <span class="tag org">待采购 {{ item.name }} ×{{ fmtNum(item.qty) }}</span>
            <button class="btn sm" type="button" @click="openExtra(item.kind, item.qty)">记录成本</button>
          </div>
        </template>
        <div v-else class="muted small">确认项目后，可在此记录实际采购成本。</div>
      </div>

      <div v-if="detail.series.members.length" class="card">
        <h2>返单系列</h2>
        <div class="table-wrap">
          <table>
            <thead><tr><th>批次</th><th>状态</th><th class="num">板数</th><th class="num">成本</th><th class="num">单板成本</th><th class="num">收益</th><th class="num">毛利</th></tr></thead>
            <tbody>
              <tr v-for="member in detail.series.members" :key="member.id">
                <td>
                  <RouterLink class="link" :to="`/projects/${member.id}`">{{ member.name }}</RouterLink>
                  <span v-if="member.id === project.id" class="tag blue">当前</span>
                </td>
                <td><span class="tag" :class="projectStatusTag[member.status]">{{ projectStatusName[member.status] || member.status }}</span></td>
                <td class="num">{{ fmtNum(member.board_count) }}</td>
                <td class="num">{{ fmtMoney(member.cost_total) }}</td>
                <td class="num">{{ fmtMoney(member.cost_per_board) }}</td>
                <td class="num">{{ member.revenue === null ? '—' : fmtMoney(member.revenue) }}</td>
                <td class="num">{{ member.revenue === null ? '—' : fmtMoney(member.revenue - member.cost_total) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="bar mt12">
          <span class="muted small">
            系列合计：成本 {{ fmtMoney(detail.series.total_cost) }} ·
            收益 {{ fmtMoney(detail.series.total_revenue) }} ·
            毛利 <b>{{ fmtMoney(detail.series.total_profit) }}</b>
          </span>
        </div>
        <div
          v-if="detail.series.members.filter((member) => member.revenue !== null).length > 1"
          class="muted small mt8"
        >
          系列毛利趋势（按批次）：
          {{
            detail.series.members
              .filter((member) => member.revenue !== null)
              .map((member) => fmtMoney((member.revenue ?? 0) - member.cost_total))
              .join(' → ')
          }}
        </div>
      </div>

      <div class="card">
        <div class="bar">
          <template v-if="isDraft">
            <button
              class="btn green"
              type="button"
              :disabled="unboundCount > 0 || !detail.items.length"
              @click="confirmProject"
            >
              ✓ 确认项目
            </button>
            <span v-if="unboundCount > 0" class="muted small">还有 {{ unboundCount }} 行未匹配</span>
          </template>
          <template v-else-if="isActive">
            <button class="btn green" type="button" :disabled="detail.shortage_total > 0" @click="completeProject">
              标记完成
            </button>
            <span v-if="detail.shortage_total > 0" class="muted small">尚有 {{ fmtNum(detail.shortage_total) }} 件缺件</span>
            <span class="spacer"></span>
            <button class="btn sm danger" type="button" @click="closeProject">关闭并删除</button>
          </template>
          <template v-else>
            <span class="tag green">已完成</span>
            <span class="muted small">可填写收益，或返单继续制作下一批</span>
          </template>
        </div>
      </div>
    </template>

    <ComponentModal
      v-model="newCompOpen"
      :settings="settings"
      :categories="componentCategories"
      :prefill="newCompPrefill"
      :auto-fill-location="false"
      title="新建元件并绑定"
      ok-text="创建并绑定"
      :on-submit="saveNewComponent"
    />

    <AppModal v-model="editOpen" title="编辑项目信息" :on-ok="saveEdit">
      <label class="f">
        项目名称
        <input v-model="editForm.name" type="text" />
      </label>
      <div class="row2">
        <label class="f">
          制作块数
          <input v-model.number="editForm.board_count" type="number" min="1" step="1" :disabled="project?.status !== 'draft'" />
        </label>
        <label class="f">
          损耗比 %
          <input v-model.number="editForm.loss_ratio" type="number" min="0" step="0.1" :disabled="project?.status !== 'draft'" />
        </label>
      </div>
      <div v-if="project?.status !== 'draft'" class="hint" style="margin: -4px 0 12px">
        项目已确认，板数与损耗比已锁定，仅可修改名称、采购需求、费用和备注。
      </div>
      <label class="checkline">
        <input v-model="editForm.needs_pcb" type="checkbox" />
        需 PCB 打板
      </label>
      <label class="checkline">
        <input v-model="editForm.needs_stencil" type="checkbox" />
        需钢网
      </label>
      <label class="f">
        其他费用
        <input v-model.number="editForm.other_cost" type="number" min="0" step="0.01" />
      </label>
      <label class="f">
        备注
        <input v-model="editForm.note" type="text" />
      </label>
    </AppModal>

    <AppModal v-model="revenueOpen" title="填写收益" :on-ok="saveRevenue">
      <label class="f">
        收益 / 售价（元）
        <small class="muted">（留空表示未填）</small>
        <input v-model.number="revenueInput" type="number" min="0" step="0.01" />
      </label>
    </AppModal>

    <AppModal v-model="cloneOpen" title="返单" :ok-text="'创建返单'" :on-ok="saveClone">
      <p class="muted small" style="margin-bottom: 12px">以当前已完成项目为母项目，复制 BOM 生成新的草稿项目。</p>
      <label class="f">
        这一批制作块数
        <input v-model.number="cloneBoard" type="number" min="1" step="1" />
      </label>
      <label class="checkline"><input v-model="clonePcb" type="checkbox" /> 需 PCB 打板</label>
      <label class="checkline"><input v-model="cloneStencil" type="checkbox" /> 需钢网</label>
    </AppModal>

    <AppModal v-model="bindOpen" title="绑定元件" :on-ok="saveBind">
      <p style="margin-bottom: 10px">
        待匹配：<b>{{ bindTarget?.name }}</b>
        <span class="muted small">
          {{ bindTarget?.footprint ? ' · ' + bindTarget.footprint : '' }}
          {{ bindTarget?.designator ? ' · ' + bindTarget.designator : '' }}
        </span>
      </p>
      <label class="f">
        搜索
        <input
          v-model="bindSearch"
          type="text"
          placeholder="已按相似度优先排序；支持多词模糊与单位换算，双击可直接绑定"
        />
      </label>
      <div class="bind-list">
        <button
          v-for="entry in bindList"
          :key="entry.component.id"
          type="button"
          class="bind-option"
          :class="{ selected: bindSelected === entry.component.id }"
          @click="bindSelected = entry.component.id"
          @dblclick="quickBind(entry.component.id)"
        >
          <span class="bind-main">
            <b>{{ entry.component.name }}</b>
            <span v-if="entry.component.location" class="loc-pill">{{ entry.component.location }}</span>
            <span class="muted small">
              · {{ entry.component.footprint || '无封装' }} · {{ entry.component.category }} · 库存
              {{ fmtNum(entry.component.qty) }}
            </span>
          </span>
          <span v-if="entry.tags.length" class="bind-tags">
            <span
              v-for="tag in entry.tags"
              :key="tag"
              class="tag"
              :class="tag === '同名' || tag === '别名' || tag === '同值' ? 'green' : tag === '同封装' || tag === '同尺寸' ? 'blue' : 'gray'"
            >
              {{ tag }}
            </span>
          </span>
        </button>
        <div v-if="!bindList.length" class="empty" style="padding: 18px">无匹配元件</div>
      </div>
    </AppModal>

    <AppModal v-model="purchaseOpen" title="采购入库" :on-ok="savePurchase">
      <p style="margin-bottom: 10px">
        元件：<b>{{ purchaseTarget?.name }}</b>
        <span class="muted small"> · 缺件 {{ fmtNum(purchaseTarget?.shortage) }}</span>
      </p>
      <label class="f">
        购买数量
        <input v-model.number="purchaseQty" type="number" min="1" step="1" />
      </label>
      <label class="f">
        单价(元/个)
        <input v-model.number="purchasePrice" type="number" min="0" step="0.001" />
      </label>
      <div class="hint">仅补缺部分计入本项目成本，超出缺件的数量自动转入库存并更新加权均价。</div>
    </AppModal>

    <AppModal v-model="extraOpen" title="记录 PCB / 钢网采购" :on-ok="saveExtra">
      <p style="margin-bottom: 12px">
        类型：<b>{{ kindName[extraKind] || extraKind }}</b>
      </p>
      <label class="f">
        数量
        <input v-model.number="extraQty" type="number" min="1" step="1" />
      </label>
      <label class="f">
        实际成本(元)
        <input v-model.number="extraCost" type="number" min="0" step="0.01" />
      </label>
      <label class="f">
        备注
        <input v-model="extraNote" type="text" />
      </label>
    </AppModal>

    <AppModal v-model="lossOpen" title="添加额外损耗" :wide="lossMode === 'component'" :ok-text="'记录损耗'" :on-ok="saveLoss">
      <div class="bar" style="margin-bottom: 12px">
        <button
          type="button"
          class="btn sm"
          :class="{ primary: lossMode === 'component' }"
          @click="lossMode = 'component'"
        >
          库存元件
        </button>
        <button
          type="button"
          class="btn sm"
          :class="{ primary: lossMode === 'custom' }"
          @click="lossMode = 'custom'"
        >
          自定义项目
        </button>
      </div>
      <template v-if="lossMode === 'component'">
        <label class="f">
          搜索元件
          <input v-model="lossSearch" type="text" placeholder="名称 / 封装 / 类别" />
        </label>
        <div class="bind-list">
          <button
            v-for="component in lossComponentList"
            :key="component.id"
            type="button"
            class="bind-option"
            :class="{ selected: lossComponentId === component.id }"
            @click="selectLossComponent(component)"
          >
            <span class="bind-main">
              <b>{{ component.name }}</b>
              <span class="muted small">
                · {{ component.footprint || '无封装' }} · {{ component.category }} · 库存
                {{ fmtNum(component.qty) }} · {{ fmtUnitPrice(component.unit_price) }}
              </span>
            </span>
          </button>
          <div v-if="!lossComponentList.length" class="empty" style="padding: 18px">无匹配元件</div>
        </div>
        <div class="row2" style="margin-top: 12px">
          <label class="f">
            数量
            <input v-model.number="lossQty" type="number" min="1" step="1" />
          </label>
          <label class="f">
            单价(元/个)
            <input v-model.number="lossUnitPrice" type="number" min="0" step="0.001" />
          </label>
        </div>
        <div class="hint" style="margin: -6px 0 10px">预计费用：{{ fmtMoney(lossSubtotal) }}</div>
        <label class="checkline">
          <input v-model="lossDeductStock" type="checkbox" />
          同步扣减库存
          <span v-if="lossSelectedComponent" class="muted small">
            （当前库存 {{ fmtNum(lossSelectedComponent.qty) }}）
          </span>
        </label>
        <div
          v-if="lossDeductStock && lossSelectedComponent && Number(lossQty || 0) > lossSelectedComponent.qty"
          class="hint"
          style="color: var(--danger); margin: -4px 0 10px"
        >
          数量超过当前库存，无法同步扣减；可取消勾选「同步扣减库存」仅记费用。
        </div>
        <label class="f">
          备注
          <input v-model="lossNote" type="text" placeholder="如：焊接烫坏 / 调试损坏" />
        </label>
      </template>
      <template v-else>
        <label class="f">
          损耗名称
          <input v-model="lossName" type="text" placeholder="如：烫坏 PCB / 飞线耗材" />
        </label>
        <div class="row2">
          <label class="f">
            数量
            <input v-model.number="lossQty" type="number" min="1" step="1" />
          </label>
          <label class="f">
            总费用(元)
            <input v-model.number="lossCost" type="number" min="0" step="0.01" />
          </label>
        </div>
        <label class="f">
          备注
          <input v-model="lossNote" type="text" placeholder="选填" />
        </label>
      </template>
    </AppModal>
  </div>
</template>
