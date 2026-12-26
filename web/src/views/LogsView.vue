<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { api, errorMessage } from '../api'
import { useIsMobile } from '../composables/useIsMobile'
import { useToast } from '../composables/useToast'
import type { Component, LogPage, StockLog } from '../types'
import { fmtNum, logTypeName, logTypeTag } from '../utils/format'

const route = useRoute()
const isMobile = useIsMobile()
const { toast } = useToast()

const components = ref<Component[]>([])
const logs = ref<StockLog[]>([])
const total = ref(0)
const loading = ref(true)
const error = ref('')

const componentId = ref(0)
const type = ref('')
const page = ref(0)
const limit = 100

const totalPages = computed(() => Math.max(1, Math.ceil(total.value / limit)))

function readRoute(): void {
  const rawComponent = route.query.component_id
  const parsed = typeof rawComponent === 'string' ? Number(rawComponent) : 0
  componentId.value = Number.isFinite(parsed) && parsed > 0 ? parsed : 0
  type.value = typeof route.query.type === 'string' ? route.query.type : ''
}

async function loadLogs(showLoading = true): Promise<void> {
  if (showLoading) loading.value = true
  error.value = ''
  try {
    const params = new URLSearchParams()
    if (componentId.value > 0) params.set('component_id', String(componentId.value))
    if (type.value) params.set('type', type.value)
    params.set('limit', String(limit))
    params.set('offset', String(page.value * limit))
    const result = await api.get<LogPage>(`/stock/logs?${params.toString()}`)
    logs.value = result.items
    total.value = result.total
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    if (showLoading) loading.value = false
  }
}

async function loadComponents(): Promise<void> {
  try {
    components.value = await api.get<Component[]>('/components')
  } catch (err) {
    toast(errorMessage(err), 'err')
  }
}

function onFilterChange(): void {
  page.value = 0
  void loadLogs()
}

function prevPage(): void {
  if (page.value <= 0) return
  page.value -= 1
  void loadLogs()
}

function nextPage(): void {
  if (page.value + 1 >= totalPages.value) return
  page.value += 1
  void loadLogs()
}

watch(
  () => route.query,
  () => {
    readRoute()
    page.value = 0
    void loadLogs()
  },
  { deep: true },
)

onMounted(async () => {
  readRoute()
  await Promise.all([loadComponents(), loadLogs()])
})
</script>

<template>
  <div>
    <div class="page-head">
      <h1>出入库流水</h1>
      <span class="muted small">共 {{ fmtNum(total) }} 条</span>
    </div>

    <div class="card">
      <div class="bar" style="margin-bottom: 14px">
        <select v-model.number="componentId" style="max-width: 320px" @change="onFilterChange">
          <option :value="0">全部元件</option>
          <option v-for="component in components" :key="component.id" :value="component.id">
            {{ component.name }} · {{ component.footprint || '无封装' }}
          </option>
        </select>
        <select v-model="type" style="max-width: 160px" @change="onFilterChange">
          <option value="">全部类型</option>
          <option v-for="(label, value) in logTypeName" :key="value" :value="value">{{ label }}</option>
        </select>
        <span class="spacer"></span>
        <button class="btn sm ghost" type="button" @click="loadLogs()">刷新</button>
      </div>

      <div v-if="loading" class="loading">加载中…</div>
      <div v-else-if="error" class="danger-box">{{ error }}</div>
      <template v-else>
        <div v-if="!logs.length" class="empty">暂无流水记录</div>

        <div v-else-if="!isMobile" class="desktop-only table-wrap">
          <table>
            <thead>
              <tr>
                <th>时间</th>
                <th>元件</th>
                <th>类型</th>
                <th class="num">数量</th>
                <th>项目</th>
                <th>备注</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="log in logs" :key="log.id">
                <td class="small muted">{{ log.created_at }}</td>
                <td>
                  <b>{{ log.cname || `#已删除 ${log.component_id}` }}</b>
                  <span v-if="log.cfoot" class="small muted">{{ log.cfoot }}</span>
                </td>
                <td>
                  <span class="tag" :class="logTypeTag[log.type] || 'gray'">
                    {{ logTypeName[log.type] || log.type }}
                  </span>
                </td>
                <td class="num" :style="{ color: log.delta >= 0 ? 'var(--green)' : 'var(--danger)' }">
                  <b>{{ log.delta > 0 ? '+' : '' }}{{ fmtNum(log.delta) }}</b>
                </td>
                <td class="small">{{ log.pname || '—' }}</td>
                <td class="small muted">{{ log.note }}</td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-else class="mobile-only m-list">
          <div v-for="log in logs" :key="log.id" class="m-card">
            <div class="m-card-head">
              <div>
                <div class="m-title">{{ log.cname || `#已删除 ${log.component_id}` }}</div>
                <div class="m-sub">{{ log.cfoot || '无封装' }} · {{ log.created_at }}</div>
              </div>
              <span class="tag" :class="logTypeTag[log.type] || 'gray'">
                {{ logTypeName[log.type] || log.type }}
              </span>
            </div>
            <div class="m-row">
              <span class="m-label">数量</span>
              <span
                class="m-value"
                :style="{ color: log.delta >= 0 ? 'var(--green)' : 'var(--danger)', fontWeight: 700 }"
              >
                {{ log.delta > 0 ? '+' : '' }}{{ fmtNum(log.delta) }}
              </span>
            </div>
            <div class="m-row"><span class="m-label">项目</span><span class="m-value">{{ log.pname || '—' }}</span></div>
            <div v-if="log.note" class="m-row"><span class="m-label">备注</span><span class="m-value">{{ log.note }}</span></div>
          </div>
        </div>

        <div v-if="logs.length" class="bar" style="margin-top: 14px; justify-content: flex-end">
          <span class="muted small">第 {{ page + 1 }} / {{ totalPages }} 页</span>
          <button class="btn sm" type="button" :disabled="page <= 0" @click="prevPage">上一页</button>
          <button class="btn sm" type="button" :disabled="page + 1 >= totalPages" @click="nextPage">下一页</button>
        </div>
      </template>
    </div>
  </div>
</template>
