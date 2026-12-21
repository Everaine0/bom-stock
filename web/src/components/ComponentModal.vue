<script lang="ts">
import type { LossMode } from '../types'

export interface ComponentPrefill {
  name: string
  footprint: string
  category: string
  note?: string
  no_loss?: boolean
  loss_mode?: LossMode
}
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { api } from '../api'
import type { Component, ComponentInput, Settings } from '../types'
import AppModal from './AppModal.vue'
import FootprintCombo from './FootprintCombo.vue'

interface Props {
  modelValue: boolean
  settings: Settings | null
  categories: string[]
  component?: Component | null
  prefill?: ComponentPrefill | null
  autoFillLocation?: boolean
  title?: string
  okText?: string
  onSubmit: (payload: ComponentInput) => Promise<boolean | void> | boolean | void
}

interface ComponentForm {
  name: string
  footprint: string
  category: string
  unit_price: number | ''
  threshold: number | ''
  note: string
  location: string
  loss_mode: Component['loss_mode']
}

const props = withDefaults(defineProps<Props>(), {
  component: null,
  prefill: null,
  autoFillLocation: true,
  title: '',
  okText: '确定',
})

const emit = defineEmits<{ (event: 'update:modelValue', value: boolean): void }>()

const form = reactive<ComponentForm>({
  name: '',
  footprint: '',
  category: '电阻',
  unit_price: '',
  threshold: '',
  note: '',
  location: '',
  loss_mode: 'default',
})
const aliasText = ref('')
const aliasHint = ref<string[]>([])
const aliasesEdited = ref(false)
const locationEdited = ref(false)
let aliasTimer: number | undefined
let aliasSeq = 0
let locationSeq = 0

const catPresets = computed(() => {
  const presets = props.settings?.footprint_presets ?? {}
  return presets[form.category] ?? []
})

const isNew = computed(() => !props.component)
const modalTitle = computed(
  () => props.title || (props.component ? '编辑元件' : '新增元件'),
)
const categoryLossEnabled = computed(
  () => props.settings?.loss_categories?.includes(form.category) ?? false,
)

function onAliasInput(): void {
  aliasesEdited.value = true
}

function onLocationInput(): void {
  locationEdited.value = true
}

function onCategoryChange(): void {
  if (props.autoFillLocation && !locationEdited.value) void autoLocation(false)
  scheduleAliasSuggest()
}

async function autoLocation(force = false): Promise<void> {
  if (!force && (!props.autoFillLocation || locationEdited.value)) return
  const seq = ++locationSeq
  try {
    const result = await api.get<{ location: string }>(
      `/components/next-location?category=${encodeURIComponent(form.category)}`,
    )
    if (seq === locationSeq && (force || !locationEdited.value)) {
      form.location = result.location
      if (force && props.autoFillLocation) locationEdited.value = false
    }
  } catch {
    /* silent: user can type a location manually */
  }
}

function scheduleAliasSuggest(): void {
  if (aliasTimer) window.clearTimeout(aliasTimer)
  aliasTimer = window.setTimeout(() => {
    void fetchAliases()
  }, 200)
}

async function fetchAliases(): Promise<void> {
  if (!props.modelValue || !form.name.trim()) {
    aliasHint.value = []
    return
  }
  const seq = ++aliasSeq
  try {
    const result = await api.get<{ aliases: string[] }>(
      `/components/suggest-aliases?name=${encodeURIComponent(form.name)}&category=${encodeURIComponent(form.category)}`,
    )
    if (seq !== aliasSeq) return
    aliasHint.value = result.aliases
    if (isNew.value && !aliasesEdited.value) aliasText.value = result.aliases.join(', ')
  } catch {
    /* silent: aliases are optional */
  }
}

function resetForm(): void {
  form.name = ''
  form.footprint = ''
  form.category = props.categories[0] ?? '电阻'
  form.unit_price = ''
  form.threshold = ''
  form.note = ''
  form.location = ''
  form.loss_mode = 'default'
  aliasText.value = ''
  aliasHint.value = []
  aliasesEdited.value = false
  locationEdited.value = !props.autoFillLocation
  if (props.autoFillLocation) void autoLocation(true)
  scheduleAliasSuggest()
}

function loadComponent(component: Component): void {
  form.name = component.name
  form.footprint = component.footprint
  form.category = component.category
  form.unit_price = component.unit_price
  form.threshold = component.threshold ?? ''
  form.note = component.note
  form.location = component.location
  form.loss_mode = component.loss_mode ?? (component.no_loss ? 'disabled' : 'default')
  aliasText.value = component.alias_list.join(', ')
  aliasHint.value = []
  aliasesEdited.value = true
  locationEdited.value = true
}

function loadPrefill(prefill: ComponentPrefill): void {
  form.name = prefill.name
  form.footprint = prefill.footprint
  form.category = props.categories.includes(prefill.category)
    ? prefill.category
    : prefill.category || props.categories[0] || '其他'
  form.unit_price = ''
  form.threshold = ''
  form.note = prefill.note ?? ''
  form.location = ''
  form.loss_mode = prefill.loss_mode ?? (prefill.no_loss ? 'disabled' : 'default')
  aliasText.value = ''
  aliasHint.value = []
  aliasesEdited.value = false
  locationEdited.value = !props.autoFillLocation
  if (props.autoFillLocation) void autoLocation(true)
  void fetchAliases()
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    if (aliasTimer) window.clearTimeout(aliasTimer)
    if (props.component) loadComponent(props.component)
    else if (props.prefill) loadPrefill(props.prefill)
    else resetForm()
  },
)

watch(
  () => [form.name, form.category],
  () => {
    if (props.modelValue) scheduleAliasSuggest()
  },
)

async function submit(): Promise<boolean | void> {
  const payload: ComponentInput = {
    name: form.name.trim(),
    footprint: form.footprint.trim(),
    category: form.category,
    aliases: aliasText.value
      .split(/[,，;；]/)
      .map((value) => value.trim())
      .filter(Boolean),
    unit_price: Number(form.unit_price || 0),
    note: form.note.trim(),
    location: form.location.trim(),
    threshold: form.threshold === '' ? null : Number(form.threshold),
    loss_mode: form.loss_mode,
    no_loss: form.loss_mode === 'disabled',
  }
  return props.onSubmit(payload)
}

onBeforeUnmount(() => {
  if (aliasTimer) window.clearTimeout(aliasTimer)
})
</script>

<template>
  <AppModal
    :model-value="modelValue"
    :title="modalTitle"
    :ok-text="okText"
    :on-ok="submit"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <label class="f">
      名称
      <input v-model="form.name" type="text" placeholder="如 10kΩ / 0.1uF / 1N4007" />
    </label>
    <label class="f">
      封装
      <FootprintCombo v-model="form.footprint" :options="catPresets" />
      <small class="muted">点击右侧箭头选择类别预设，也可直接输入</small>
    </label>
    <div class="row2">
      <label class="f">
        类别
        <select v-model="form.category" @change="onCategoryChange">
          <option v-for="item in categories" :key="item" :value="item">{{ item }}</option>
        </select>
      </label>
      <label class="f">
        单价(元/个)
        <input v-model.number="form.unit_price" type="number" min="0" step="0.001" />
      </label>
    </div>
    <div class="row2">
      <label class="f">
        预警阈值(件)
        <input
          v-model.number="form.threshold"
          type="number"
          min="0"
          :placeholder="`留空用全局(${settings?.low_stock_threshold ?? 0})`"
        />
      </label>
      <label class="f">
        存放位置
        <span class="form-inline">
          <input
            v-model="form.location"
            type="text"
            placeholder="如 R1-01"
            @input="onLocationInput"
          />
          <button class="btn sm" type="button" @click="autoLocation(true)">自动分配</button>
        </span>
      </label>
    </div>
    <label class="f">
      同类型别名
      <small class="muted">（逗号分隔；按名称+类别自动生成等价写法）</small>
      <input v-model="aliasText" type="text" placeholder="如 100nf, 104" @input="onAliasInput" />
    </label>
    <div v-if="aliasHint.length" class="hint" style="margin: -6px 0 12px">
      自动生成：{{ aliasHint.join(' / ') }}
    </div>
    <label class="f">
      损耗策略
      <select v-model="form.loss_mode">
        <option value="default">跟随类别默认（当前：{{ categoryLossEnabled ? '计入损耗' : '免损耗' }}）</option>
        <option value="enabled">强制计入损耗</option>
        <option value="disabled">强制免损耗</option>
      </select>
    </label>
    <label class="f">
      备注
      <input v-model="form.note" type="text" />
    </label>
  </AppModal>
</template>
