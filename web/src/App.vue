<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import ConfirmHost from './components/ConfirmHost.vue'
import ToastHost from './components/ToastHost.vue'
import { useTheme } from './composables/useTheme'

const route = useRoute()
const { theme, toggleTheme } = useTheme()
const navOpen = ref(false)

interface NavItem {
  label: string
  to: string
  paths: string[]
}

const navItems: NavItem[] = [
  {
    label: '总览',
    to: '/overview',
    paths: ['M4 4h6v6H4z', 'M14 4h6v6h-6z', 'M4 14h6v6H4z', 'M14 14h6v6h-6z'],
  },
  {
    label: '元件库',
    to: '/components',
    paths: ['M12 3.2 19.4 7.2 12 11.2 4.6 7.2 12 3.2z', 'M4.6 12.2 12 16.2l7.4-4', 'M4.6 16.4 12 20.4l7.4-4'],
  },
  {
    label: '流水',
    to: '/logs',
    paths: ['M12 20V4', 'm7.5 8 4.5-4.5L16.5 8', 'm7.5 16 4.5 4.5L16.5 16'],
  },
  {
    label: '采购',
    to: '/purchases',
    paths: ['M3 4h2l2.3 11.2h9.6L19 8H5.9', 'M9 20h.01', 'M17 20h.01'],
  },
  {
    label: '项目',
    to: '/projects',
    paths: ['M3 5h18v14H3z', 'M3 9.5h18M9 5v14'],
  },
  {
    label: '设置',
    to: '/settings',
    paths: ['M4 7h8.5M17 7h3M4 12h3M11.5 12H20M4 17h8.5M17 17h3', 'M15 7h.01', 'M9.5 12h.01', 'M15 17h.01'],
  },
  {
    label: '备份',
    to: '/backup',
    paths: ['M12 9v7', 'm8.8 13.2 3.2 3.2 3.2-3.2', 'M4.5 17.5v1.8h15v-1.8', 'M8 8.5 12 4.5l4 4'],
  },
]

const themeLabel = computed(() => (theme.value === 'light' ? '浅色模式' : '深色模式'))

function isActive(path: string): boolean {
  if (path === '/overview') return route.path === '/overview' || route.path === '/'
  return route.path === path || route.path.startsWith(path + '/')
}

watch(
  () => route.fullPath,
  () => {
    navOpen.value = false
    const main = document.getElementById('main')
    if (main) main.scrollTop = 0
  },
)
</script>

<template>
  <div class="app-shell" :class="{ 'nav-open': navOpen }">
    <header id="topbar">
      <button class="icon-btn" aria-label="菜单" @click="navOpen = !navOpen">
        <svg viewBox="0 0 24 24"><path d="M4 6h16M4 12h16M4 18h16" /></svg>
      </button>
      <div class="logo">元件<b>仓</b></div>
      <button class="icon-btn theme-toggle" aria-label="切换主题" @click="toggleTheme">
        <svg class="i-sun" viewBox="0 0 24 24">
          <circle cx="12" cy="12" r="4.2" />
          <path d="M12 2.5v2.4M12 19.1v2.4M2.5 12h2.4M19.1 12h2.4M4.9 4.9l1.7 1.7M17.4 17.4l1.7 1.7M4.9 19.1l1.7-1.7M17.4 6.6l1.7-1.7" />
        </svg>
        <svg class="i-moon" viewBox="0 0 24 24">
          <path d="M20.6 14.2A8.5 8.5 0 0 1 9.8 3.4a8.5 8.5 0 1 0 10.8 10.8z" />
        </svg>
      </button>
    </header>

    <aside id="sidebar">
      <div class="sidebar-head">
        <div class="logo">元件<b>仓</b></div>
        <div class="logo-sub">元器件库存 · BOM · 项目</div>
      </div>
      <nav id="nav">
        <RouterLink
          v-for="item in navItems"
          :key="item.to"
          :to="item.to"
          class="nav-link"
          :class="{ active: isActive(item.to) }"
        >
          <svg viewBox="0 0 24 24">
            <path v-for="(d, index) in item.paths" :key="index" :d="d" />
          </svg>
          <span>{{ item.label }}</span>
        </RouterLink>
      </nav>
      <div class="sidebar-foot">
        <button class="theme-btn theme-toggle" @click="toggleTheme">
          <svg class="i-sun" viewBox="0 0 24 24">
            <circle cx="12" cy="12" r="4.2" />
            <path d="M12 2.5v2.4M12 19.1v2.4M2.5 12h2.4M19.1 12h2.4M4.9 4.9l1.7 1.7M17.4 17.4l1.7 1.7M4.9 19.1l1.7-1.7M17.4 6.6l1.7-1.7" />
          </svg>
          <svg class="i-moon" viewBox="0 0 24 24">
            <path d="M20.6 14.2A8.5 8.5 0 0 1 9.8 3.4a8.5 8.5 0 1 0 10.8 10.8z" />
          </svg>
          <span class="theme-label">{{ themeLabel }}</span>
        </button>
      </div>
    </aside>

    <div id="scrim" :class="{ show: navOpen }" @click="navOpen = false"></div>
    <main id="main">
      <RouterView />
    </main>

    <ToastHost />
    <ConfirmHost />
  </div>
</template>
