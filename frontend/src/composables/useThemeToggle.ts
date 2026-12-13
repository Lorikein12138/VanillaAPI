import { ref } from 'vue'
import { detectTheme } from '@/utils/embedded-url'

const THEME_STORAGE_KEY = 'theme'

/**
 * Shared light/dark toggle. The theme class itself is applied before mount in main.ts;
 * this only flips it and persists the choice.
 */
export function useThemeToggle() {
  const isDark = ref(detectTheme() === 'dark')

  function setTheme(dark: boolean) {
    isDark.value = dark
    document.documentElement.classList.toggle('dark', dark)
    try {
      localStorage.setItem(THEME_STORAGE_KEY, dark ? 'dark' : 'light')
    } catch {
      // storage unavailable (private mode); the class change still applies
    }
  }

  function toggleTheme() {
    setTheme(detectTheme() !== 'dark')
  }

  return { isDark, setTheme, toggleTheme }
}
