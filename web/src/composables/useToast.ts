import { ref } from 'vue'

export type ToastType = 'ok' | 'warn' | 'err'

export interface ToastItem {
  id: number
  message: string
  type: ToastType
}

const toasts = ref<ToastItem[]>([])
let nextId = 0

function dismiss(id: number): void {
  toasts.value = toasts.value.filter((item) => item.id !== id)
}

function toast(message: string, type: ToastType = 'ok', timeout = 3200): void {
  const id = ++nextId
  toasts.value = [...toasts.value, { id, message, type }]
  window.setTimeout(() => dismiss(id), type === 'err' ? 5000 : timeout)
}

export function useToast() {
  return { toasts, toast, dismiss }
}
