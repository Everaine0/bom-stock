<script setup lang="ts">
import { useToast } from '../composables/useToast'

const { toasts } = useToast()
</script>

<template>
  <div id="toast-root" aria-live="polite">
    <div
      v-for="item in toasts"
      :key="item.id"
      class="toast"
      :class="item.type === 'err' ? 'err' : item.type === 'warn' ? 'warn' : ''"
    >
      {{ item.message }}
    </div>
  </div>
</template>
