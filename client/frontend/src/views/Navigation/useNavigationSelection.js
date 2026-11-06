// Community shared: navigation selection uses the shared pointer engine.
import { computed, watch } from 'vue'
import { useSelection } from '@/composables/useSelection.js'
import { useMarqueeSelection } from '@/composables/useMarqueeSelection.js'

export function useNavigationSelection(items, content, { disabled = false } = {}) {
  const selection = useSelection(items)
  const selectedKeys = computed({
    get: () => [...selection.selected.value],
    set: keys => { selection.selected.value = new Set(keys) }
  })
  const marquee = useMarqueeSelection(items, content, {
    selectedKeys, disabled,
    onClear: selection.clearSelection,
    itemSelector: '[data-navigation-id]', keyAttribute: 'data-navigation-id'
  })
  // Filtering changes the range anchor as well as the visible selection.
  watch(() => items.value.map(item => item.id), () => {
    const retained = new Set(selection.selected.value)
    selection.clearSelection()
    selection.selected.value = retained
  }, { flush: 'sync' })
  return { ...selection, ...marquee }
}
