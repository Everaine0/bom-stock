<script setup lang="ts">
import type { ECharts, EChartsCoreOption, init } from 'echarts/core'
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api, errorMessage } from '../api'
import { useTheme } from '../composables/useTheme'
import type { StatsOverview } from '../types'
import { fmtMoney, fmtNum, projectStatusName, projectStatusTag } from '../utils/format'

const router = useRouter()
const { theme } = useTheme()

const stats = ref<StatsOverview | null>(null)
const loading = ref(true)
const error = ref('')
const range = ref(30)

const trendEl = ref<HTMLDivElement | null>(null)
const categoryEl = ref<HTMLDivElement | null>(null)
const categoryQtyEl = ref<HTMLDivElement | null>(null)
const profitEl = ref<HTMLDivElement | null>(null)

const initChart = shallowRef<typeof init | null>(null)
const charts: Record<string, ECharts> = {}
let resizeObserver: ResizeObserver | null = null

const hasCategory = computed(() => (stats.value?.by_category.length ?? 0) > 0)
const hasMonthly = computed(() => (stats.value?.trend.length ?? 0) > 0)
const showAllWarnings = ref(false)
const WARNING_PREVIEW_LIMIT = 8
const visibleWarnings = computed(() => {
  const list = stats.value?.warning_components ?? []
  return showAllWarnings.value ? list : list.slice(0, WARNING_PREVIEW_LIMIT)
})

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    stats.value = await api.get<StatsOverview>(`/stats/overview?range=${range.value}`)
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function cssVar(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim()
}

function ensureChart(key: string, el: HTMLDivElement | null): ECharts | null {
  if (!el || !initChart.value) return null
  const existing = charts[key]
  if (existing && existing.getDom() === el) return existing
  if (existing) disposeChart(key)
  const chart = initChart.value(el)
  charts[key] = chart
  resizeObserver?.observe(el)
  return chart
}

function disposeChart(key: string): void {
  const existing = charts[key]
  if (existing) {
    const el = existing.getDom()
    if (el) resizeObserver?.unobserve(el)
    existing.dispose()
    delete charts[key]
  }
}

function baseOption(): EChartsCoreOption {
  return {
    backgroundColor: 'transparent',
    textStyle: { color: cssVar('--text'), fontFamily: cssVar('--font') },
    tooltip: {
      backgroundColor: cssVar('--panel'),
      borderColor: cssVar('--line'),
      textStyle: { color: cssVar('--text') },
    },
  }
}

function renderTrend(): void {
  const chart = ensureChart('trend', trendEl.value)
  if (!chart || !stats.value) return
  const data = stats.value.stock_trend
  chart.setOption(
    {
      ...baseOption(),
      tooltip: { ...(baseOption().tooltip as object), trigger: 'axis' },
      legend: {
        data: ['入库', '出库'],
        bottom: 0,
        icon: 'roundRect',
        itemWidth: 12,
        itemHeight: 8,
        textStyle: { color: cssVar('--muted'), fontSize: 11 },
      },
      grid: { left: 8, right: 8, top: 24, bottom: 34, containLabel: true },
      xAxis: {
        type: 'category',
        data: data.map((point) => point.date),
        axisLabel: {
          color: cssVar('--muted'),
          fontSize: 10,
          rotate: data.length > 30 ? 45 : 0,
        },
        axisLine: { lineStyle: { color: cssVar('--line') } },
      },
      yAxis: {
        type: 'value',
        axisLabel: { color: cssVar('--muted') },
        splitLine: { lineStyle: { color: cssVar('--line') } },
      },
      series: [
        {
          name: '入库',
          type: 'bar',
          data: data.map((point) => point.in),
          barMaxWidth: 13,
          itemStyle: { color: cssVar('--green'), borderRadius: [4, 4, 0, 0] },
        },
        {
          name: '出库',
          type: 'bar',
          data: data.map((point) => point.out),
          barMaxWidth: 13,
          itemStyle: { color: cssVar('--accent'), borderRadius: [4, 4, 0, 0] },
        },
      ],
    },
    true,
  )
}

function renderCategory(): void {
  if (!hasCategory.value) {
    disposeChart('category')
    return
  }
  const chart = ensureChart('category', categoryEl.value)
  if (!chart || !stats.value) return
  const palette = [
    cssVar('--accent'),
    cssVar('--green'),
    cssVar('--warn'),
    cssVar('--danger'),
    '#9b7bff',
    '#4ec9d9',
    '#f08fc0',
  ]
  chart.setOption(
    {
      ...baseOption(),
      tooltip: { ...(baseOption().tooltip as object), trigger: 'item' },
      legend: {
        bottom: 0,
        icon: 'circle',
        itemWidth: 9,
        itemHeight: 9,
        textStyle: { color: cssVar('--muted'), fontSize: 11 },
      },
      series: [
        {
          type: 'pie',
          radius: ['46%', '68%'],
          center: ['50%', '44%'],
          itemStyle: {
            borderRadius: 6,
            borderColor: cssVar('--panel'),
            borderWidth: 2,
          },
          label: { color: cssVar('--text'), fontSize: 11, formatter: '{b}\n{c}' },
          data: stats.value.by_category.map((item) => ({
            name: item.category,
            value: item.count,
          })),
          color: palette,
        },
      ],
    },
    true,
  )
}

function renderCategoryQty(): void {
  if (!hasCategory.value) {
    disposeChart('categoryQty')
    return
  }
  const chart = ensureChart('categoryQty', categoryQtyEl.value)
  if (!chart || !stats.value) return
  const items = [...stats.value.by_category].reverse()
  chart.setOption(
    {
      ...baseOption(),
      tooltip: {
        ...(baseOption().tooltip as object),
        trigger: 'axis',
        axisPointer: { type: 'shadow' },
      },
      grid: { left: 8, right: 70, top: 8, bottom: 6, containLabel: true },
      xAxis: {
        type: 'value',
        axisLabel: { color: cssVar('--muted') },
        splitLine: { lineStyle: { color: cssVar('--line') } },
      },
      yAxis: {
        type: 'category',
        data: items.map((item) => item.category),
        axisLabel: { color: cssVar('--text'), fontSize: 11 },
        axisLine: { lineStyle: { color: cssVar('--line') } },
      },
      series: [
        {
          type: 'bar',
          data: items.map((item) => item.qty),
          barMaxWidth: 16,
          itemStyle: { color: cssVar('--accent'), borderRadius: [0, 5, 5, 0] },
        },
      ],
    },
    true,
  )
}

function renderProfit(): void {
  if (!hasMonthly.value) {
    disposeChart('profit')
    return
  }
  const chart = ensureChart('profit', profitEl.value)
  if (!chart || !stats.value) return
  const items = stats.value.trend
  chart.setOption(
    {
      ...baseOption(),
      tooltip: { ...(baseOption().tooltip as object), trigger: 'axis' },
      legend: {
        data: ['成本', '收益', '毛利'],
        bottom: 0,
        icon: 'roundRect',
        itemWidth: 12,
        itemHeight: 8,
        textStyle: { color: cssVar('--muted'), fontSize: 11 },
      },
      grid: { left: 8, right: 8, top: 26, bottom: 34, containLabel: true },
      xAxis: {
        type: 'category',
        data: items.map((item) => item.month),
        axisLabel: { color: cssVar('--muted'), fontSize: 10 },
        axisLine: { lineStyle: { color: cssVar('--line') } },
      },
      yAxis: {
        type: 'value',
        axisLabel: { color: cssVar('--muted') },
        splitLine: { lineStyle: { color: cssVar('--line') } },
      },
      series: [
        {
          name: '成本',
          type: 'line',
          smooth: true,
          data: items.map((item) => item.cost),
          itemStyle: { color: cssVar('--warn') },
          areaStyle: { opacity: 0.08 },
        },
        {
          name: '收益',
          type: 'line',
          smooth: true,
          data: items.map((item) => item.revenue),
          itemStyle: { color: cssVar('--accent') },
        },
        {
          name: '毛利',
          type: 'line',
          smooth: true,
          data: items.map((item) => item.profit),
          itemStyle: { color: cssVar('--green') },
        },
      ],
    },
    true,
  )
}

function renderCharts(): void {
  if (!stats.value || !initChart.value || loading.value || error.value) return
  renderTrend()
  renderCategory()
  renderCategoryQty()
  renderProfit()
}

function setRange(value: number): void {
  if (range.value === value) return
  range.value = value
  void load()
}

function go(path: string): void {
  void router.push(path)
}

function goComponents(name?: string, stock?: string): void {
  const query: Record<string, string> = {}
  if (name) query.q = name
  if (stock) query.stock = stock
  void router.push({ path: '/components', query })
}

function goLogs(componentId: number): void {
  void router.push({ path: '/logs', query: { component_id: String(componentId) } })
}

watch([stats, theme, initChart], renderCharts, { flush: 'post' })

onMounted(async () => {
  resizeObserver = new ResizeObserver((entries) => {
    for (const { target } of entries) {
      const chart = Object.values(charts).find((item) => item.getDom() === target)
      if (chart && (chart.getWidth() !== target.clientWidth || chart.getHeight() !== target.clientHeight)) {
        chart.resize()
      }
    }
  })
  void load()
  try {
    const { init } = await import('../utils/echarts')
    if (resizeObserver) initChart.value = init
  } catch (err) {
    if (resizeObserver) error.value = errorMessage(err)
  }
})

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  resizeObserver = null
  Object.keys(charts).forEach(disposeChart)
})
</script>

<template>
  <div>
    <div v-if="loading" class="loading">加载中…</div>
    <div v-else-if="error" class="danger-box">{{ error }}</div>
    <template v-else-if="stats">
      <div class="grid-stats">
        <div class="stat clickable" @click="go('/components')">
          <div class="k">库存总值</div>
          <div class="v acc">{{ fmtMoney(stats.inventory_value) }}</div>
        </div>
        <div class="stat clickable" @click="go('/components')">
          <div class="k">库存件数 / 种类</div>
          <div class="v">{{ fmtNum(stats.inventory_qty) }} / {{ fmtNum(stats.inventory_count) }}</div>
        </div>
        <div class="stat clickable" @click="goComponents(undefined, 'ok')">
          <div class="k"><span class="dot ok"></span> 正常</div>
          <div class="v grn">{{ fmtNum(stats.stock_state.ok || 0) }}</div>
        </div>
        <div class="stat clickable" @click="goComponents(undefined, 'warn')">
          <div class="k"><span class="dot warn"></span> 预警(≤{{ stats.low_stock_threshold }})</div>
          <div class="v org">{{ fmtNum(stats.stock_state.warn || 0) }}</div>
        </div>
        <div class="stat clickable" @click="goComponents(undefined, 'out')">
          <div class="k"><span class="dot out"></span> 缺货</div>
          <div class="v red">{{ fmtNum(stats.stock_state.out || 0) }}</div>
        </div>
        <div class="stat">
          <div class="k">占用中（进行中项目）</div>
          <div class="v org">{{ fmtNum(stats.occupied) }} 件</div>
        </div>
        <div class="stat">
          <div class="k">已消耗（已完成项目）</div>
          <div class="v">{{ fmtNum(stats.consumed) }} 件</div>
        </div>
        <div class="stat">
          <div class="k">项目成本</div>
          <div class="v org">{{ fmtMoney(stats.cost_active) }}</div>
        </div>
        <div class="stat">
          <div class="k">总收益</div>
          <div class="v grn">{{ fmtMoney(stats.revenue) }}</div>
        </div>
        <div class="stat">
          <div class="k">毛利</div>
          <div class="v" :class="stats.profit >= 0 ? 'grn' : 'red'">{{ fmtMoney(stats.profit) }}</div>
        </div>
        <div class="stat clickable" @click="go('/purchases')">
          <div class="k">待采购 PCB</div>
          <div class="v" :class="stats.pending_pcb > 0 ? 'org' : ''">{{ fmtNum(stats.pending_pcb) }}</div>
        </div>
        <div class="stat clickable" @click="go('/purchases')">
          <div class="k">待采购 钢网</div>
          <div class="v" :class="stats.pending_stencil > 0 ? 'org' : ''">{{ fmtNum(stats.pending_stencil) }}</div>
        </div>
      </div>

      <div class="card">
        <h2>
          预警 / 缺货元件清单
          <span class="sub">共 {{ stats.warning_components.length }} 种 · 按库存从低到高</span>
          <span class="spacer"></span>
          <button
            v-if="stats.warning_components.length > WARNING_PREVIEW_LIMIT"
            class="btn sm ghost"
            type="button"
            @click="showAllWarnings = !showAllWarnings"
          >
            {{ showAllWarnings ? '收起' : `展开全部 (${stats.warning_components.length})` }}
          </button>
        </h2>
        <div v-if="stats.warning_components.length" class="warning-list">
          <div v-for="item in visibleWarnings" :key="item.id" class="warning-row">
            <div class="warning-top">
              <span class="dot" :class="item.status === 'out' ? 'out' : 'warn'"></span>
              <span class="warning-name" :title="item.name">{{ item.name }}</span>
              <span class="warning-qty">
                <b :style="{ color: item.status === 'out' ? 'var(--danger)' : 'var(--warn)' }">{{ fmtNum(item.qty) }}</b>
                <span class="muted"> / {{ fmtNum(item.threshold) }}</span>
              </span>
            </div>
            <div class="warning-bot">
              <span
                class="warning-meta"
                :title="`${item.footprint || '无封装'} · ${item.category} · ${item.location || '未分配位置'}`"
              >
                {{ item.footprint || '无封装' }} · {{ item.location || item.category }}
              </span>
              <span class="warning-links">
                <a @click.prevent="goComponents(item.name)">元件</a>
                <a @click.prevent="goLogs(item.id)">流水</a>
              </span>
            </div>
          </div>
        </div>
        <div v-else class="empty">库存健康，暂无预警或缺货元件 ✓</div>
      </div>

      <div class="card">
        <h2>项目分布</h2>
        <div class="status-row">
          <span
            v-for="status in ['draft', 'in_progress', 'completed']"
            :key="status"
            class="tag clickable"
            :class="projectStatusTag[status]"
            @click="go('/projects')"
          >
            {{ projectStatusName[status] }}：{{ fmtNum(stats.project_counts[status] || 0) }}
          </span>
        </div>
      </div>

      <div class="card">
        <h2>出入库趋势 <span class="sub">按天 · 出入库流水</span></h2>
        <div class="bar" style="margin-bottom: 8px">
          <button
            v-for="value in [7, 30, 90, 365]"
            :key="value"
            class="btn sm"
            :class="{ primary: range === value }"
            type="button"
            @click="setRange(value)"
          >
            {{ value === 365 ? '一年' : value + '天' }}
          </button>
        </div>
        <div ref="trendEl" class="chart"></div>
      </div>

      <div class="grid-2">
        <div class="card">
          <h2>类别分布 <span class="sub">按种数</span></h2>
          <div v-if="hasCategory" ref="categoryEl" class="chart"></div>
          <div v-else class="chart-empty">暂无元件</div>
        </div>
        <div class="card">
          <h2>品类库存数量</h2>
          <div v-if="hasCategory" ref="categoryQtyEl" class="chart"></div>
          <div v-else class="chart-empty">暂无元件</div>
        </div>
      </div>

      <div class="card">
        <h2>成本与盈利曲线 <span class="sub">按完工月份</span></h2>
        <div v-if="hasMonthly" ref="profitEl" class="chart tall"></div>
        <div v-else class="chart-empty">暂无已完成项目</div>
      </div>

      <div class="grid-2">
        <div class="card">
          <h2>消耗量 TOP10 <span class="sub">已完成项目</span></h2>
          <div v-if="stats.top_consumed.length" class="table-wrap">
            <table>
              <thead><tr><th>元件</th><th class="num">数量</th></tr></thead>
              <tbody>
                <tr v-for="item in stats.top_consumed" :key="item.name + item.footprint">
                  <td><b>{{ item.name }}</b><span class="sub">{{ item.footprint || '无封装' }}</span></td>
                  <td class="num">{{ fmtNum(item.qty) }} 件</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="empty">暂无消耗数据</div>
        </div>
        <div class="card">
          <h2>元件成本 TOP10 <span class="sub">按归属成本</span></h2>
          <div v-if="stats.top_allocated_cost.length" class="table-wrap">
            <table>
              <thead><tr><th>元件</th><th class="num">成本</th></tr></thead>
              <tbody>
                <tr v-for="item in stats.top_allocated_cost" :key="item.name + item.footprint">
                  <td><b>{{ item.name }}</b><span class="sub">{{ item.footprint || '无封装' }}</span></td>
                  <td class="num">{{ fmtMoney(item.cost) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <div v-else class="empty">暂无成本数据</div>
        </div>
      </div>
    </template>
  </div>
</template>
