<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, errorMessage } from '../api'
import { useConfirm } from '../composables/useConfirm'
import { useToast } from '../composables/useToast'

const router = useRouter()
const { toast } = useToast()
const { confirmDialog } = useConfirm()

const fileInput = ref<HTMLInputElement | null>(null)
const dragging = ref(false)
const importing = ref(false)
const fileName = ref('')

function pickFile(): void {
  fileInput.value?.click()
}

function onInputChange(event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) void importFile(file)
  input.value = ''
}

function onDrop(event: DragEvent): void {
  dragging.value = false
  const file = event.dataTransfer?.files?.[0]
  if (file) void importFile(file)
}

async function importFile(file: File): Promise<void> {
  if (!file.name.toLowerCase().endsWith('.json')) {
    toast('请选择 .json 备份文件', 'warn')
    return
  }
  const ok = await confirmDialog(`将用备份「${file.name}」整体替换当前数据，确定继续？`, '恢复备份')
  if (!ok) return
  fileName.value = file.name
  importing.value = true
  try {
    const form = new FormData()
    form.append('file', file)
    const result = await api.post<{ ok: boolean; restored_components: number }>('/backup/import', form)
    toast(`恢复成功，元件 ${result.restored_components} 种`)
    void router.push('/overview')
  } catch (err) {
    toast(errorMessage(err), 'err')
  } finally {
    importing.value = false
  }
}
</script>

<template>
  <div>
    <div class="page-head">
      <h1>数据备份 / 恢复</h1>
    </div>

    <div class="card" style="max-width: 600px">
      <h2>导出</h2>
      <p class="muted small" style="margin-bottom: 12px">下载包含全部元件、流水、项目与采购记录的 JSON 备份。</p>
      <a class="btn primary" href="/api/backup">⬇ 导出备份</a>
    </div>

    <div class="card" style="max-width: 600px">
      <h2>恢复</h2>
      <p class="muted small" style="margin-bottom: 12px">
        选择或拖入备份 JSON 文件。恢复会整体替换当前数据，导入前系统会自动保存一份 pre-import 快照。
      </p>
      <div
        class="dropzone"
        :class="{ drag: dragging }"
        role="button"
        tabindex="0"
        @click="pickFile"
        @keydown.enter.prevent="pickFile"
        @dragover.prevent="dragging = true"
        @dragenter.prevent="dragging = true"
        @dragleave.prevent="dragging = false"
        @drop.prevent="onDrop"
      >
        <svg class="dz-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">
          <path d="M12 9v7" /><path d="m8.8 13.2 3.2 3.2 3.2-3.2" />
          <path d="M12 3v6" /><path d="M5 9h2l2-3 2 4h2l1.5-2h4.5" />
          <path d="M4.5 15.5v1.8a1.7 1.7 0 0 0 1.7 1.7h11.6a1.7 1.7 0 0 0 1.7-1.7v-1.8" />
        </svg>
        <div class="dz-name">
          {{ importing ? '恢复中…' : fileName || '点击选择或拖入备份 JSON 文件' }}
        </div>
      </div>
      <input ref="fileInput" type="file" accept=".json,application/json" style="display: none" @change="onInputChange" />
    </div>
  </div>
</template>
