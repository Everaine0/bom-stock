<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { api, errorMessage } from '../api'
import AppModal from '../components/AppModal.vue'
import ComponentModal from '../components/ComponentModal.vue'
import { useConfirm } from '../composables/useConfirm'
import { useIsMobile } from '../composables/useIsMobile'
import { useToast } from '../composables/useToast'
import type { Component, ComponentInput, Settings } from '../types'
import { fmtNum, fmtUnitPrice } from '../utils/format'
import { unitEqMatch } from '../utils/units'

type StockStatus = 'ok' | 'warn' | 'out'

const route = useRoute()
const router = useRouter()
const isMobile = useIsMobile()
const { toast } = useToast()
const { confirmDialog } = useConfirm()

const components = ref<Component[]>([])
const settings = ref<Settings | null>(null)
const loading = ref(true)
const error = ref('')

const searchInput = ref('')
const appliedQuery = ref('')
const category = ref('')
const stock = reactive({ ok: true, warn: true, out: true })
const sortBy = ref('name')

let searchTimer: number | undefined

function readRoute(): void {
  const query = route.query
  const q = typeof query.q === 'string' ? query.q : ''
  searchInput.value = q
  appliedQuery.value = q
  category.value = typeof query.cat === 'string' ? query.cat : ''
  const selected = typeof query.stock === 'string' ? query.stock : ''
  if (selected === 'ok' || selected === 'warn' || selected === 'out') {
    stock.ok = selected === 'ok'
    stock.warn = selected === 'warn'
    stock.out = selected === 'out'
  } else {
    stock.ok = true
    stock.warn = true
    stock.out = true
  }
}

watch(searchInput, (value) => {
  if (searchTimer) window.clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => {
    appliedQuery.value = value
  }, 150)
})

watch(
  () => route.query,
  () => readRoute(),
  { deep: true },
)

const categories = computed(() => {
  const base = settings.value?.categories ? [...settings.value.categories] : []
  for (const component of components.value) {
    if (!base.includes(component.category)) base.push(component.category)
  }
  return base
})

function effectiveThreshold(component: Component): number {
  if (component.threshold !== null && component.threshold !== undefined) return Number(component.threshold)
  return Number(settings.value?.low_stock_threshold ?? 0)
}

function statusOf(component: Component): StockStatus {
  if (component.qty <= 0) return 'out'
  if (component.qty <= effectiveThreshold(component)) return 'warn'
  return 'ok'
}

function statusColor(component: Component): string {
  const status = statusOf(component)
  return status === 'out' ? 'var(--danger)' : status === 'warn' ? 'var(--warn)' : 'var(--green)'
}

function statusLabel(component: Component): string {
  const status = statusOf(component)
  return status === 'out' ? '缺货' : status === 'warn' ? '低库存' : ''
}

function statusTag(component: Component): string {
  const status = statusOf(component)
  return status === 'out' ? 'red' : status === 'warn' ? 'org' : 'gray'
}

const filtered = computed(() => {
  const needle = appliedQuery.value.trim().toLowerCase()
  let list = components.value
  if (needle) {
    list = list.filter((component) => {
      const hay = [
        component.name,
        component.footprint,
        component.category,
        component.location,
        component.aliases,
        component.alias_list.join(' '),
      ]
        .join(' ')
        .toLowerCase()
      return hay.includes(needle) || unitEqMatch(needle, hay)
    })
  }
  if (category.value) {
    list = list.filter((component) => component.category === category.value)
  }
  if (!(stock.ok && stock.warn && stock.out)) {
    list = list.filter((component) => stock[statusOf(component)])
  }
  const sorted = [...list]
  switch (sortBy.value) {
    case 'qty-asc':
      sorted.sort((a, b) => a.qty - b.qty || a.name.localeCompare(b.name, 'zh-CN'))
      break
    case 'qty-desc':
      sorted.sort((a, b) => b.qty - a.qty || a.name.localeCompare(b.name, 'zh-CN'))
      break
    case 'location':
      sorted.sort(
        (a, b) =>
          (a.location || 'zzzz').localeCompare(b.location || 'zzzz', 'zh-CN') ||
          a.name.localeCompare(b.name, 'zh-CN'),
      )
      break
    case 'price-desc':
      sorted.sort((a, b) => b.unit_price - a.unit_price || a.name.localeCompare(b.name, 'zh-CN'))
      break
    default:
      sorted.sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'))
  }
  return sorted
})

async function load(showLoading = true): Promise<void> {
  if (showLoading) loading.value = true
  error.value = ''
  try {
    const [list, loadedSettings] = await Promise.all([
      api.get<Component[]>('/components'),
      api.get<Settings>('/settings'),
    ])
    components.value = list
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

/* ------------------------------------------------------------ component modal */
const modalOpen = ref(false)
const editing = ref<Component | null>(null)

function openCreate(): void {
  editing.value = null
  modalOpen.value = true
}

function openEdit(component: Component): void {
  editing.value = component
  modalOpen.value = true
}

async function saveComponent(payload: ComponentInput): Promise<void> {
  if (editing.value) {
    await api.put<{ ok: boolean }>(`/components/${editing.value.id}`, payload)
    toast('元件已更新')
  } else {
    await api.post<{ id: number }>('/components', payload)
    toast('元件已创建')
  }
  void refreshPreservingScroll()
}

/* ------------------------------------------------------------ adjust modal */
const adjustOpen = ref(false)
const adjustTarget = ref<Component | null>(null)
const adjustMode = ref<'in' | 'out'>('in')
const adjustQty = ref(1)
const adjustNote = ref('')

function openAdjust(component: Component, mode: 'in' | 'out'): void {
  adjustTarget.value = component
  adjustMode.value = mode
  adjustQty.value = 1
  adjustNote.value = ''
  adjustOpen.value = true
}

async function saveAdjust(): Promise<void> {
  if (!adjustTarget.value) return
  const qty = Math.floor(Number(adjustQty.value || 0))
  if (qty <= 0) throw new Error('数量需要为正数')
  const delta = adjustMode.value === 'in' ? qty : -qty
  await api.post(`/components/${adjustTarget.value.id}/adjust`, {
    delta,
    note: adjustNote.value.trim(),
  })
  toast(adjustMode.value === 'in' ? `已入库 ${qty}` : `已出库 ${qty}`)
  void refreshPreservingScroll()
}

/* ------------------------------------------------------------ row actions */
function openLogs(component: Component): void {
  void router.push({ path: '/logs', query: { component_id: String(component.id) } })
}

async function removeComponent(component: Component): Promise<void> {
  const ok = await confirmDialog(
    `确定删除元件「${component.name}」？\n若被项目引用，将自动解除这些项目里的绑定。`,
    '删除元件',
  )
  if (!ok) return
  try {
    const result = await api.del<{ ok: boolean; unbound: number }>(`/components/${component.id}`)
    toast(result.unbound ? `已删除并解除 ${result.unbound} 处绑定` : '已删除')
    await refreshPreservingScroll()
  } catch (err) {
    toast(errorMessage(err), 'err')
  }
}

onMounted(async () => {
  readRoute()
  await load()
})

onBeforeUnmount(() => {
  if (searchTimer) window.clearTimeout(searchTimer)
})
</script>

<template>
  <div>
    <div class="page-head">
      <h1>元件库</h1>
      <span class="muted small">
        筛选后 {{ fmtNum(filtered.length) }} / 共 {{ fmtNum(components.length) }} 种
      </span>
      <span class="spacer"></span>
      <button class="btn primary" type="button" @click="openCreate">＋ 新增元件</button>
    </div>

    <div v-if="loading" class="loading">加载中…</div>
    <div v-else-if="error" class="danger-box">{{ error }}</div>
    <template v-else>
      <div class="card">
        <div class="bar" style="margin-bottom: 14px">
          <input
            v-model="searchInput"
            class="search"
            type="text"
            placeholder="搜索名称/封装/别名/位置（支持 1k=1000、0.1uF=100nF=104）"
          />
          <select v-model="category" style="max-width: 150px">
            <option value="">全部类别</option>
            <option v-for="item in categories" :key="item" :value="item">{{ item }}</option>
          </select>
          <span class="bar" style="gap: 8px">
            <label class="flt"><input v-model="stock.ok" type="checkbox" /><span class="dot ok"></span>正常</label>
            <label class="flt"><input v-model="stock.warn" type="checkbox" /><span class="dot warn"></span>预警</label>
            <label class="flt"><input v-model="stock.out" type="checkbox" /><span class="dot out"></span>缺货</label>
          </span>
          <select v-model="sortBy" style="max-width: 150px">
            <option value="name">按名称</option>
            <option value="qty-asc">库存低→高</option>
            <option value="qty-desc">库存高→低</option>
            <option value="location">按位置</option>
            <option value="price-desc">单价高→低</option>
          </select>
        </div>

        <div v-if="!filtered.length" class="empty">无匹配元件</div>

        <div v-else-if="!isMobile" class="desktop-only table-wrap">
          <table>
            <thead>
              <tr>
                <th>名称</th>
                <th>封装</th>
                <th>类别</th>
                <th>位置</th>
                <th class="num">单价</th>
                <th class="num">库存</th>
                <th>别名</th>
                <th style="width: 290px">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="component in filtered" :key="component.id">
                <td>
                  <b :style="{ color: statusColor(component) }">{{ component.name }}</b>
                  <span v-if="statusLabel(component)" class="tag" :class="statusTag(component)" style="margin-left: 6px">
                    {{ statusLabel(component) }}
                  </span>
                  <span v-if="component.loss_mode === 'enabled'" class="tag org" style="margin-left: 6px">计损耗</span>
                  <span v-else-if="component.loss_mode === 'disabled'" class="tag blue" style="margin-left: 6px">免损耗</span>
                </td>
                <td>{{ component.footprint || '—' }}</td>
                <td><span class="tag">{{ component.category }}</span></td>
                <td>
                  <span v-if="component.location" class="pill">{{ component.location }}</span>
                  <span v-else class="muted small">—</span>
                </td>
                <td class="num">{{ fmtUnitPrice(component.unit_price) }}</td>
                <td class="num">
                  <b :style="{ color: statusColor(component) }">{{ fmtNum(component.qty) }}</b>
                  <span v-if="component.threshold !== null" class="sub">阈 {{ fmtNum(component.threshold) }}</span>
                </td>
                <td>
                  <template v-if="component.alias_list.length">
                    <span v-for="alias in component.alias_list" :key="alias" class="pill">{{ alias }}</span>
                  </template>
                  <span v-else class="muted small">—</span>
                </td>
                <td>
                  <div class="bar">
                    <button class="btn sm" type="button" @click="openAdjust(component, 'in')">入库</button>
                    <button class="btn sm" type="button" @click="openAdjust(component, 'out')">出库</button>
                    <button class="btn sm" type="button" @click="openLogs(component)">流水</button>
                    <button class="btn sm" type="button" @click="openEdit(component)">编辑</button>
                    <button class="btn sm danger" type="button" @click="removeComponent(component)">删</button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-else class="mobile-only m-list">
          <div v-for="component in filtered" :key="component.id" class="m-card">
            <div class="m-card-head">
              <div>
                <div class="m-title" :style="{ color: statusColor(component) }">{{ component.name }}</div>
                <div class="m-sub">{{ component.footprint || '无封装' }} · {{ component.category }}</div>
              </div>
              <div
                v-if="component.loss_mode !== 'default' || statusLabel(component)"
                class="bar"
                style="gap: 6px; justify-content: flex-end"
              >
                <span v-if="component.loss_mode === 'enabled'" class="tag org">计损耗</span>
                <span v-else-if="component.loss_mode === 'disabled'" class="tag blue">免损耗</span>
                <span v-if="statusLabel(component)" class="tag" :class="statusTag(component)">
                  {{ statusLabel(component) }}
                </span>
              </div>
            </div>
            <div class="m-row"><span class="m-label">位置</span><span class="m-value">{{ component.location || '—' }}</span></div>
            <div class="m-row"><span class="m-label">单价</span><span class="m-value">{{ fmtUnitPrice(component.unit_price) }}</span></div>
            <div class="m-row">
              <span class="m-label">库存</span>
              <span class="m-value" :style="{ color: statusColor(component) }">
                {{ fmtNum(component.qty) }}
                <span v-if="component.threshold !== null" class="small muted">（阈 {{ fmtNum(component.threshold) }}）</span>
              </span>
            </div>
            <div v-if="component.alias_list.length" class="mt8">
              <span v-for="alias in component.alias_list" :key="alias" class="pill">{{ alias }}</span>
            </div>
            <div class="m-actions">
              <button class="btn sm" type="button" @click="openAdjust(component, 'in')">入库</button>
              <button class="btn sm" type="button" @click="openAdjust(component, 'out')">出库</button>
              <button class="btn sm" type="button" @click="openLogs(component)">流水</button>
              <button class="btn sm" type="button" @click="openEdit(component)">编辑</button>
              <button class="btn sm danger" type="button" @click="removeComponent(component)">删</button>
            </div>
          </div>
        </div>
      </div>
    </template>

    <ComponentModal
      v-model="modalOpen"
      :settings="settings"
      :categories="categories"
      :component="editing"
      :on-submit="saveComponent"
    />

    <AppModal
      v-model="adjustOpen"
      :title="adjustMode === 'in' ? '入库' : '出库'"
      :ok-text="adjustMode === 'in' ? '入库' : '出库'"
      :on-ok="saveAdjust"
    >
      <p style="margin-bottom: 12px">
        元件：<b>{{ adjustTarget?.name }}</b>
        <span class="muted small">（当前库存 {{ fmtNum(adjustTarget?.qty) }}）</span>
      </p>
      <label class="f">
        数量
        <input v-model.number="adjustQty" type="number" min="1" step="1" />
      </label>
      <label class="f">
        备注
        <input v-model="adjustNote" type="text" placeholder="选填" />
      </label>
    </AppModal>
  </div>
</template>
