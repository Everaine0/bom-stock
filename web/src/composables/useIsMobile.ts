import { onBeforeUnmount, ref } from 'vue'

export function useIsMobile() {
  const media = window.matchMedia('(max-width: 720px)')
  const isMobile = ref(media.matches)
  function update() {
    isMobile.value = media.matches
  }

  if (media.addEventListener) {
    media.addEventListener('change', update)
    onBeforeUnmount(() => media.removeEventListener('change', update))
  } else {
    media.addListener(update)
    onBeforeUnmount(() => media.removeListener(update))
  }
  return isMobile
}
