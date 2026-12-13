<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { errorMessage } from '../api'
import { useToast } from '../composables/useToast'

interface Props {
  modelValue: boolean
  title?: string
  wide?: boolean
  okText?: string
  cancelText?: string
  hideFooter?: boolean
  onOk?: () => Promise<boolean | void> | boolean | void
}

const props = withDefaults(defineProps<Props>(), {
  title: '',
  wide: false,
  okText: '确定',
  cancelText: '取消',
  hideFooter: false,
})

const emit = defineEmits<{ (event: 'update:modelValue', value: boolean): void }>()
const { toast } = useToast()

const submitting = ref(false)
const formEl = ref<HTMLFormElement | null>(null)
const formId = `app-modal-form-${useId()}`

function close(): void {
  if (submitting.value) return
  emit('update:modelValue', false)
}

async function submit(): Promise<void> {
  if (submitting.value) return
  if (!props.onOk) {
    emit('update:modelValue', false)
    return
  }
  submitting.value = true
  try {
    const result = await props.onOk()
    if (result === false) return
    emit('update:modelValue', false)
  } catch (error) {
    toast(errorMessage(error), 'err')
  } finally {
    submitting.value = false
  }
}

function onKey(event: KeyboardEvent): void {
  if (!props.modelValue) return
  if (event.key === 'Escape') {
    event.stopPropagation()
    close()
  }
}

watch(
  () => props.modelValue,
  async (open) => {
    if (!open) return
    await nextTick()
    const target = formEl.value?.querySelector<HTMLElement>(
      'input:not([type=checkbox]):not([type=file]), textarea, select',
    )
    target?.focus()
  },
)

onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <Teleport to="body">
    <div v-if="modelValue" class="ov" @click.self="close">
      <div class="box" :class="{ wide: wide }" role="dialog" aria-modal="true">
        <div class="mh">
          <span>{{ title }}</span>
          <button type="button" aria-label="关闭" :disabled="submitting" @click="close">×</button>
        </div>
        <div class="mb">
          <form :id="formId" ref="formEl" @submit.prevent="submit">
            <slot />
          </form>
        </div>
        <div v-if="!hideFooter" class="mf">
          <button class="btn" type="button" :disabled="submitting" @click="close">
            {{ cancelText }}
          </button>
          <button class="btn primary" type="submit" :form="formId" :disabled="submitting">
            {{ submitting ? '保存中…' : okText }}
          </button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
