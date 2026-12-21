<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { api, errorMessage } from '../api'
import { useToast } from '../composables/useToast'
import type { Settings, SettingsInput } from '../types'

const { toast } = useToast()

const settings = ref<Settings | null>(null)
const loading = ref(true)
const error = ref('')
const saving = ref(false)

const form = reactive({
  defaultLoss: 5,
  lowStock: 0,
  slots: 8,
  digits: 2,
})

const prefixes = ref<Record<string, string>>({})
const presetsText = ref<Record<string, string>>({})
const lossCategories = ref<string[]>([])

const categories = computed(() => settings.value?.categories ?? [])

function preview(category: string): string {
  const prefix = (prefixes.value[category] || 'X').trim() || 'X'
  const digits = Math.min(4, Math.max(1, Math.floor(Number(form.digits || 2))))
  return `${prefix}1-${'1'.padStart(digits, '0')}`
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const loaded = await api.get<Settings>('/settings')
    settings.value = loaded
    form.defaultLoss = loaded.default_loss_ratio
    form.lowStock = loaded.low_stock_threshold
    form.slots = loaded.slots_per_box
    form.digits = loaded.slot_digits
    const nextPrefixes: Record<string, string> = {}
    const nextPresets: Record<string, string> = {}
    for (const category of loaded.categories) {
      nextPrefixes[category] = loaded.location_prefix[category] ?? ''
      nextPresets[category] = (loaded.footprint_presets[category] ?? []).join(', ')
    }
    prefixes.value = nextPrefixes
    presetsText.value = nextPresets
    lossCategories.value = [...(loaded.loss_categories ?? [])]
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function save(): Promise<void> {
  saving.value = true
  try {
    const payload: SettingsInput = {
      default_loss_ratio: Number(form.defaultLoss || 0),
      low_stock_threshold: Number(form.lowStock || 0),
      slots_per_box: Math.floor(Number(form.slots || 8)),
      slot_digits: Math.floor(Number(form.digits || 2)),
      location_prefix: {},
      // Always send every category, including an explicit [] for cleared presets.
      footprint_presets: {},
      loss_categories: categories.value.filter((category) => lossCategories.value.includes(category)),
    }
    for (const category of categories.value) {
      const prefix = (prefixes.value[category] ?? '').trim()
      if (prefix) payload.location_prefix[category] = prefix
      payload.footprint_presets[category] = (presetsText.value[category] ?? '')
        .split(/[,，;；\n]/)
        .map((item) => item.trim())
        .filter(Boolean)
    }
    await api.put<{ ok: boolean }>('/settings', payload)
    toast('设置已保存')
    await load()
  } catch (err) {
    toast(errorMessage(err), 'err')
  } finally {
    saving.value = false
  }
}

onMounted(() => load())
</script>

<template>
  <div>
    <div class="page-head">
      <h1>设置</h1>
      <span class="muted small">损耗 · 库存阈值 · 存放位置 · 封装预设</span>
    </div>

    <div v-if="loading" class="loading">加载中…</div>
    <div v-else-if="error" class="danger-box">{{ error }}</div>
    <div v-else-if="settings" class="card" style="max-width: 980px">
      <div class="set-sec">
        <h3>基本</h3>
        <div class="row2">
          <label class="f">
            全局损耗比 %
            <small class="muted">（新建项目默认，可单独覆盖）</small>
            <input v-model.number="form.defaultLoss" type="number" min="0" step="0.1" />
          </label>
          <label class="f">
            全局低库存预警阈值(件)
            <small class="muted">（元件未单独设阈值时用此值：绿 &gt; 阈值 / 黄 ≤ 阈值 / 红 = 0）</small>
            <input v-model.number="form.lowStock" type="number" min="0" step="1" />
          </label>
        </div>
        <div class="loss-cat-field">
          默认启用损耗的类别
          <div class="cat-check-grid">
            <label
              v-for="category in categories"
              :key="`loss-${category}`"
              class="cat-check-item"
              :class="{ active: lossCategories.includes(category) }"
            >
              <input v-model="lossCategories" type="checkbox" :value="category" />
              <span>{{ category }}</span>
            </label>
          </div>
          <small class="muted">
            仅勾选类别的元件在项目中默认计入损耗，其余类别默认免损耗（可在元件库或项目 BOM 中单独切换）。
          </small>
        </div>
      </div>

      <div class="set-sec">
        <h3>存放位置</h3>
        <p class="muted small" style="margin-bottom: 10px">
          格式：类别前缀 + 盒子序号 + 槽位编号（如 R1-01）。新增元件/从 BOM 建元件时会自动分配最小空位置。
        </p>
        <div class="row2">
          <label class="f">
            每个盒子的槽位数量
            <input v-model.number="form.slots" type="number" min="1" max="999" step="1" />
          </label>
          <label class="f">
            槽位编号位数
            <small class="muted">（如 2 → 01）</small>
            <input v-model.number="form.digits" type="number" min="1" max="4" step="1" />
          </label>
        </div>
        <div class="pfx-grid">
          <div v-for="category in categories" :key="`prefix-${category}`" class="pfx-item">
            <span class="pref-k">{{ category }}</span>
            <input v-model="prefixes[category]" type="text" maxlength="4" placeholder="如 R" />
            <span class="pref-exp">{{ preview(category) }}</span>
          </div>
        </div>
      </div>

      <div class="set-sec">
        <h3>封装预设 <small class="muted">（新增/编辑元件时，封装框按类别给出下拉选项）</small></h3>
        <div class="fp-grid">
          <div v-for="category in categories" :key="`preset-${category}`" class="fp-item">
            <span class="pref-k">{{ category }}</span>
            <textarea v-model="presetsText[category]" rows="2" placeholder="如 C0402, C0603, C0805…"></textarea>
          </div>
        </div>
      </div>

      <div class="bar" style="margin-top: 6px">
        <button class="btn primary" type="button" :disabled="saving" @click="save">
          {{ saving ? '保存中…' : '保存设置' }}
        </button>
      </div>
    </div>
  </div>
</template>
