<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'

withDefaults(
  defineProps<{
    modelValue: string
    options: string[]
    placeholder?: string
  }>(),
  { placeholder: '如 0805 / C0402' },
)

const emit = defineEmits<{ (event: 'update:modelValue', value: string): void }>()

const open = ref(false)
const root = ref<HTMLElement | null>(null)
const coarsePointer =
  typeof window !== 'undefined' && window.matchMedia('(pointer: coarse)').matches

function toggle(): void {
  open.value = !open.value
}

function choose(value: string): void {
  emit('update:modelValue', value)
  open.value = false
}

function onInput(event: Event): void {
  emit('update:modelValue', (event.target as HTMLInputElement).value)
}

function onInputClick(): void {
  if (coarsePointer) open.value = true
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'ArrowDown') {
    event.preventDefault()
    open.value = true
  } else if (event.key === 'Escape') {
    open.value = false
  }
}

function onDocumentPointer(event: PointerEvent): void {
  if (!open.value) return
  if (root.value && !root.value.contains(event.target as Node)) open.value = false
}

onMounted(() => document.addEventListener('pointerdown', onDocumentPointer))
onBeforeUnmount(() => document.removeEventListener('pointerdown', onDocumentPointer))
</script>

<template>
  <span class="combo" ref="root">
    <input
      type="text"
      autocomplete="off"
      :value="modelValue"
      :placeholder="placeholder"
      @input="onInput"
      @click="onInputClick"
      @keydown="onKeydown"
    />
    <button
      type="button"
      class="combo-btn"
      aria-label="选择封装预设"
      aria-haspopup="listbox"
      :aria-expanded="open"
      @click="toggle"
    >
      <svg viewBox="0 0 24 24"><path d="m6 9 6 6 6-6" /></svg>
    </button>
    <div v-if="open" class="combo-list" role="listbox">
      <button
        v-for="option in options"
        :key="option"
        type="button"
        class="combo-item"
        :class="{ current: option === modelValue }"
        role="option"
        :aria-selected="option === modelValue"
        @click="choose(option)"
      >
        {{ option }}
      </button>
      <div v-if="!options.length" class="combo-empty">该类别暂无预设</div>
    </div>
  </span>
</template>
