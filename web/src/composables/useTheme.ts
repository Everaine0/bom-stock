import { ref } from 'vue'

export type Theme = 'dark' | 'light'

function initialTheme(): Theme {
  const attr = document.documentElement.getAttribute('data-theme')
  return attr === 'light' ? 'light' : 'dark'
}

const theme = ref<Theme>(initialTheme())

function apply(value: Theme): void {
  theme.value = value
  document.documentElement.setAttribute('data-theme', value)
  try {
    localStorage.setItem('bom-theme', value)
  } catch {
    /* ignore storage failures */
  }
}

export function useTheme() {
  function setTheme(value: Theme): void {
    apply(value)
  }

  function toggleTheme(): void {
    apply(theme.value === 'light' ? 'dark' : 'light')
  }

  return { theme, setTheme, toggleTheme }
}
