// Public Full/Community: menu visibility only. Routes keep their own permissions.
import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { getKVSetting, setKVSetting } from '@/api/settings.js'
import { sidebarCatalog } from '@edition/sidebar-catalog'

export const SIDEBAR_VISIBILITY_KEY = `sidebar_visibility_${__TRADIS_EDITION__}_v1`
const knownPaths = new Set(sidebarCatalog.flatMap(section => section.items.map(item => item.path)))

export const useSidebarPreferencesStore = defineStore('sidebarPreferences', () => {
  const hiddenPaths = ref([])
  const loaded = ref(false)
  const loading = ref(false)
  const saving = ref(false)
  const error = ref('')
  let pending
  const visibleCatalog = computed(() => sidebarCatalog
    .map(section => ({ ...section, items: section.items.filter(item => isVisible(item.path)) }))
    .filter(section => section.items.length))

  function isVisible(path) { return !hiddenPaths.value.includes(path) }

  function load() {
    if (pending) return pending
    if (loaded.value) return Promise.resolve(true)
    loading.value = true
    error.value = ''
    pending = (async () => {
      try {
        const result = await getKVSetting(SIDEBAR_VISIBILITY_KEY)
        const paths = result?.value ? JSON.parse(result.value) : []
        if (!Array.isArray(paths) || paths.length > 100 || paths.some(path => typeof path !== 'string')) throw new Error('invalid preference')
        hiddenPaths.value = [...new Set(paths.filter(path => knownPaths.has(path)))]
        loaded.value = true
        return true
      } catch {
        error.value = '侧边栏配置读取失败'
        return false
      } finally {
        pending = null
        loading.value = false
      }
    })()
    return pending
  }

  async function setVisible(path, visible) {
    if (!loaded.value || saving.value || !knownPaths.has(path)) return false
    const next = new Set(hiddenPaths.value)
    if (visible) next.delete(path)
    else next.add(path)
    saving.value = true
    error.value = ''
    try {
      await setKVSetting(SIDEBAR_VISIBILITY_KEY, JSON.stringify([...next]))
      hiddenPaths.value = [...next]
      return true
    } catch {
      error.value = '侧边栏配置保存失败'
      return false
    } finally {
      saving.value = false
    }
  }

  return { hiddenPaths, loaded, loading, saving, error, visibleCatalog, isVisible, load, setVisible }
})
