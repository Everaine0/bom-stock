<script setup lang="ts">
import { onBeforeUnmount, onMounted } from 'vue'
import { useConfirm } from '../composables/useConfirm'

const { open, message, title, resolveConfirm } = useConfirm()

function onKey(event: KeyboardEvent) {
  if (event.key === 'Escape' && open.value) {
    event.stopPropagation()
    resolveConfirm(false)
  }
}

onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="ov" @click.self="resolveConfirm(false)">
      <div class="box modal-sm" role="dialog" aria-modal="true">
        <div class="mh">
          <span>{{ title }}</span>
          <button type="button" aria-label="关闭" @click="resolveConfirm(false)">×</button>
        </div>
        <div class="mb"><p class="confirm-text">{{ message }}</p></div>
        <div class="mf">
          <button class="btn" type="button" @click="resolveConfirm(false)">取消</button>
          <button class="btn primary" type="button" @click="resolveConfirm(true)">确认</button>
        </div>
      </div>
    </div>
  </Teleport>
</template>
