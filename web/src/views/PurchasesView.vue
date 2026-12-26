<script setup lang="ts">
import { nextTick, onMounted, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { api, errorMessage } from '../api'
import AppModal from '../components/AppModal.vue'
import { useIsMobile } from '../composables/useIsMobile'
import { useToast } from '../composables/useToast'
import type {
  PendingPurchaseRow,
  PurchaseRow,
  ShortageRow,
} from '../types'
import { fmtMoney, fmtNum } from '../utils/format'

const kindName: Record<string, string> = { pcb: 'PCB打板', stencil: '钢网' }

const isMobile = useIsMobile()
const { toast } = useToast()

const shortages = ref<ShortageRow[]>([])
const pending = ref<PendingPurchaseRow[]>([])
const purchases = ref<PurchaseRow[]>([])
const loading = ref(true)
const error = ref('')

const buyOpen = ref(false)
const buyTarget = ref<ShortageRow | null>(null)
const buyQty = ref(1)
const buyPrice = ref<number | ''>('')

const pendingOpen = ref(false)
const pendingTarget = ref<PendingPurchaseRow | null>(null)
const pendingQty = ref(1)
const pendingCost = ref<number | ''>('')
const pendingNote = ref('')

async function load(showLoading = true): Promise<void> {
  if (showLoading) loading.value = true
  error.value = ''
  try {
    const [s, p, all] = await Promise.all([
      api.get<ShortageRow[]>('/purchases/shortages'),
      api.get<PendingPurchaseRow[]>('/purchases/pending'),
      api.get<PurchaseRow[]>('/purchases'),
    ])
    shortages.value = s
    pending.value = p
    purchases.value = all
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    if (showLoading) loading.value = false
  }
}

async function refresh(): Promise<void> {
  const main = document.getElementById('main')
  const top = main?.scrollTop ?? 0
  await load(false)
  await nextTick()
  if (main) main.scrollTop = top
}

function openBuy(target: ShortageRow): void {
  buyTarget.value = target
  buyQty.value = Math.max(1, target.shortage)
  buyPrice.value = target.component_unit_price > 0 ? target.component_unit_price : ''
  buyOpen.value = true
}

async function saveBuy(): Promise<void> {
  const target = buyTarget.value
  if (!target) return
  const qty = Math.floor(Number(buyQty.value || 0))
  if (qty <= 0) throw new Error('购买数量需要为正数')
  const price = Number(buyPrice.value || 0)
  if (price < 0) throw new Error('单价不能为负数')
  await api.post(`/projects/${target.project_id}/purchase`, {
    items: [{ item_id: target.item_id, qty, unit_price: price }],
  })
  toast(`已入库 ${qty} 件`)
  void refresh()
}

function openPending(target: PendingPurchaseRow): void {
  pendingTarget.value = target
  pendingQty.value = Math.max(1, target.qty)
  pendingCost.value = ''
  pendingNote.value = ''
  pendingOpen.value = true
}

async function savePending(): Promise<void> {
  const target = pendingTarget.value
  if (!target) return
  const qty = Math.floor(Number(pendingQty.value || 0))
  if (qty <= 0) throw new Error('数量需要为正数')
  const cost = Number(pendingCost.value || 0)
  if (cost < 0) throw new Error('成本不能为负数')
  await api.post(`/projects/${target.project_id}/purchases`, {
    kind: target.kind,
    qty,
    cost,
    note: pendingNote.value.trim(),
  })
  toast('已记录采购成本')
  void refresh()
}

onMounted(() => load())
</script>

<template>
  <div>
    <div class="page-head">
      <h1>采购</h1>
      <span class="muted small">元件缺件 · PCB / 钢网 · 采购记录</span>
      <span class="spacer"></span>
      <button class="btn sm ghost" type="button" @click="load(false)">刷新</button>
    </div>

    <div v-if="loading" class="loading">加载中…</div>
    <div v-else-if="error" class="danger-box">{{ error }}</div>
    <template v-else>
      <div class="card">
        <h2>待采购元件缺件 <span class="sub">{{ shortages.length }} 条</span></h2>
        <div v-if="!shortages.length" class="empty">当前没有缺件的元件 ✓</div>
        <template v-else>
          <div v-if="!isMobile" class="desktop-only table-wrap">
            <table>
              <thead>
                <tr>
                  <th>项目</th>
                  <th>元件 / 封装</th>
                  <th>位号</th>
                  <th class="num">缺件</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="item in shortages" :key="`${item.project_id}-${item.item_id}`">
                  <td>
                    <RouterLink class="link" :to="`/projects/${item.project_id}`">
                      {{ item.project_name }}
                    </RouterLink>
                  </td>
                  <td>
                    <b>{{ item.name }}</b>
                    <span class="sub">{{ item.footprint || '无封装' }}</span>
                  </td>
                  <td class="small">{{ item.designator || '—' }}</td>
                  <td class="num">
                    <b class="warn-text">{{ fmtNum(item.shortage) }}</b>
                    <span class="sub">需 {{ fmtNum(item.needed) }} / 已占 {{ fmtNum(item.occupied) }}</span>
                  </td>
                  <td><button class="btn sm" type="button" @click="openBuy(item)">采购</button></td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="mobile-only m-list">
            <div v-for="item in shortages" :key="`${item.project_id}-${item.item_id}`" class="m-card">
              <div class="m-card-head">
                <div>
                  <div class="m-title">{{ item.name }}</div>
                  <div class="m-sub">{{ item.footprint || '无封装' }} · {{ item.designator || '—' }}</div>
                </div>
                <span class="tag red">缺 {{ fmtNum(item.shortage) }}</span>
              </div>
              <div class="m-row">
                <span class="m-label">项目</span>
                <span class="m-value">
                  <RouterLink class="link" :to="`/projects/${item.project_id}`">{{ item.project_name }}</RouterLink>
                </span>
              </div>
              <div class="m-row">
                <span class="m-label">需求 / 已占</span>
                <span class="m-value">{{ fmtNum(item.needed) }} / {{ fmtNum(item.occupied) }}</span>
              </div>
              <div class="m-actions">
                <button class="btn sm" type="button" @click="openBuy(item)">采购</button>
              </div>
            </div>
          </div>
        </template>
      </div>

      <div class="card">
        <h2>待采购 PCB / 钢网 <span class="sub">{{ pending.length }} 条</span></h2>
        <div v-if="!pending.length" class="empty">暂无待采购的 PCB / 钢网</div>
        <template v-else>
          <div v-if="!isMobile" class="desktop-only table-wrap">
            <table>
              <thead>
                <tr><th>项目</th><th>类型</th><th class="num">数量</th><th></th></tr>
              </thead>
              <tbody>
                <tr v-for="item in pending" :key="`${item.project_id}-${item.kind}`">
                  <td>
                    <RouterLink class="link" :to="`/projects/${item.project_id}`">
                      {{ item.project_name }}
                    </RouterLink>
                  </td>
                  <td><span class="tag org">{{ kindName[item.kind] || item.kind }}</span></td>
                  <td class="num">×{{ fmtNum(item.qty) }}</td>
                  <td><button class="btn sm" type="button" @click="openPending(item)">记录成本</button></td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="mobile-only m-list">
            <div v-for="item in pending" :key="`${item.project_id}-${item.kind}`" class="m-card">
              <div class="m-card-head">
                <div>
                  <div class="m-title">{{ item.project_name }}</div>
                  <div class="m-sub">{{ kindName[item.kind] || item.kind }}</div>
                </div>
                <span class="tag org">×{{ fmtNum(item.qty) }}</span>
              </div>
              <div class="m-actions">
                <button class="btn sm" type="button" @click="openPending(item)">记录成本</button>
              </div>
            </div>
          </div>
        </template>
      </div>

      <div class="card">
        <h2>采购记录 <span class="sub">{{ purchases.length }} 条</span></h2>
        <div v-if="!purchases.length" class="empty">还没有采购记录</div>
        <template v-else>
          <div v-if="!isMobile" class="desktop-only table-wrap">
            <table>
              <thead>
                <tr>
                  <th>项目</th><th>类型</th><th class="num">数量</th><th class="num">成本</th><th>时间 / 备注</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="item in purchases" :key="item.id">
                  <td>
                    <RouterLink class="link" :to="`/projects/${item.project_id}`">{{ item.pname }}</RouterLink>
                  </td>
                  <td>{{ kindName[item.kind] || item.kind }}</td>
                  <td class="num">{{ fmtNum(item.qty) }}</td>
                  <td class="num">{{ fmtMoney(item.cost) }}</td>
                  <td class="small muted">
                    {{ item.created_at }}
                    <span v-if="item.note"> · {{ item.note }}</span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="mobile-only m-list">
            <div v-for="item in purchases" :key="item.id" class="m-card">
              <div class="m-card-head">
                <div>
                  <div class="m-title">{{ item.pname }}</div>
                  <div class="m-sub">{{ kindName[item.kind] || item.kind }} · {{ item.created_at }}</div>
                </div>
                <span class="tag">{{ fmtMoney(item.cost) }}</span>
              </div>
              <div class="m-row"><span class="m-label">数量</span><span class="m-value">{{ fmtNum(item.qty) }}</span></div>
              <div v-if="item.note" class="m-row"><span class="m-label">备注</span><span class="m-value">{{ item.note }}</span></div>
            </div>
          </div>
        </template>
      </div>
    </template>

    <AppModal v-model="buyOpen" title="采购入库" :on-ok="saveBuy">
      <p style="margin-bottom: 10px">
        项目：<b>{{ buyTarget?.project_name }}</b>
      </p>
      <p style="margin-bottom: 12px">
        元件：<b>{{ buyTarget?.name }}</b>
        <span class="muted small"> · 缺件 {{ fmtNum(buyTarget?.shortage) }} 件</span>
      </p>
      <label class="f">
        购买数量
        <input v-model.number="buyQty" type="number" min="1" step="1" />
      </label>
      <label class="f">
        单价(元/个)
        <input v-model.number="buyPrice" type="number" min="0" step="0.001" />
      </label>
      <div class="hint">仅补缺部分计入本项目成本，超出缺件的数量自动转入库存并更新加权均价。</div>
    </AppModal>

    <AppModal v-model="pendingOpen" title="记录 PCB / 钢网采购" :on-ok="savePending">
      <p style="margin-bottom: 12px">
        项目：<b>{{ pendingTarget?.project_name }}</b>
        <span class="muted small"> · {{ kindName[pendingTarget?.kind || ''] || pendingTarget?.kind }}</span>
      </p>
      <label class="f">
        数量
        <input v-model.number="pendingQty" type="number" min="1" step="1" />
      </label>
      <label class="f">
        实际成本(元)
        <input v-model.number="pendingCost" type="number" min="0" step="0.01" />
      </label>
      <label class="f">
        备注
        <input v-model="pendingNote" type="text" />
      </label>
    </AppModal>
  </div>
</template>
