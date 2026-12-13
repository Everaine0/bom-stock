import { ref } from 'vue'

const open = ref(false)
const message = ref('')
const title = ref('确认')
let resolver: ((value: boolean) => void) | null = null

export function confirmDialog(text: string, heading = '确认'): Promise<boolean> {
  if (resolver) {
    const previous = resolver
    resolver = null
    previous(false)
  }
  message.value = text
  title.value = heading
  open.value = true
  return new Promise<boolean>((resolve) => {
    resolver = resolve
  })
}

export function resolveConfirm(value: boolean): void {
  const current = resolver
  resolver = null
  open.value = false
  if (current) current(value)
}

export function useConfirm() {
  return { open, message, title, confirmDialog, resolveConfirm }
}
