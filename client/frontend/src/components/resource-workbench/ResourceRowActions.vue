<script>
// Community shared: row actions preserve their handlers while adapting to column width.
import { Comment, Fragment, cloneVNode, defineComponent, h, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import AnchoredMenu from '@/components/ui/AnchoredMenu.vue'

function flatten(nodes) {
  return nodes.flatMap(node => {
    if (node.type === Comment) return []
    if (node.type === Fragment) return flatten(node.children || [])
    return [node]
  })
}

export default defineComponent({
  name: 'ResourceRowActions',
  props: {
    variant: { type: String, default: 'row' },
    collapse: { type: Boolean, default: true }
  },
  setup(props, { slots }) {
    const root = ref(null)
    const menuItems = ref(null)
    const width = ref(null)
    const open = ref(false)
    const anchor = ref(null)
    let observer
    function closeMenu(restoreFocus = false) {
      open.value = false
      if (restoreFocus) anchor.value?.focus()
    }
    function focusItem(last = false) {
      const items = menuItems.value?.querySelectorAll('[role="menuitem"]:not(:disabled):not([aria-disabled="true"])')
      items?.[last ? items.length - 1 : 0]?.focus()
    }
    async function toggleMenu(event, last = false) {
      event.stopPropagation()
      anchor.value = event.currentTarget
      open.value = !open.value
      if (open.value) {
        await nextTick()
        focusItem(last)
      }
    }
    function handleMenuKeydown(event) {
      if (event.key === 'Tab') {
        closeMenu(true)
        return
      }
      if (event.key === 'Escape') {
        event.preventDefault()
        closeMenu(true)
        return
      }
      if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
      event.preventDefault()
      const items = [...menuItems.value.querySelectorAll('[role="menuitem"]:not(:disabled):not([aria-disabled="true"])')]
      if (!items.length) return
      const current = items.indexOf(document.activeElement)
      const next = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1
        : (current + (event.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length
      items[next]?.focus()
    }
    onMounted(() => {
      // ResizeObserver supplies the first size after layout; synchronous reads in
      // each mounted row would repeatedly force layout while Vue builds the list.
      if (typeof ResizeObserver === 'undefined') return
      observer = new ResizeObserver(entries => {
        const nextWidth = entries[0].contentRect.width
        if (nextWidth !== width.value) closeMenu(menuItems.value?.contains(document.activeElement))
        width.value = nextWidth
      })
      observer.observe(root.value)
    })
    onBeforeUnmount(() => observer?.disconnect())
    return () => {
      const actions = flatten([...(slots.default?.() || []), ...(slots.secondary?.() || [])])
      const menuOnly = flatten(slots.menu?.() || [])
      const available = width.value ?? (props.variant === 'card' ? 344 : 146)
      const capacity = Math.max(1, Math.floor((available + 6) / 38))
      const needsMore = menuOnly.length > 0 || (props.collapse && actions.length > capacity)
      const visibleCount = needsMore ? Math.max(0, capacity - 1) : actions.length
      const visible = actions.slice(0, visibleCount)
      const overflow = [...actions.slice(visibleCount), ...menuOnly]
      return h('div', { ref: root, class: ['resource-row-actions', { 'is-card': props.variant === 'card' }] }, [
        ...visible,
        overflow.length ? h('button', {
          type: 'button', class: 'table-btn resource-row-actions__more', title: '更多',
          'aria-label': '更多操作', 'aria-haspopup': 'menu', 'aria-expanded': open.value,
          onClick: toggleMenu,
          onKeydown: event => {
            if (!['ArrowDown', 'ArrowUp'].includes(event.key)) return
            event.preventDefault()
            if (open.value) focusItem(event.key === 'ArrowUp')
            else toggleMenu(event, event.key === 'ArrowUp')
          }
        }, [h(DynamicIcon, { name: 'more-vertical', size: 14 })]) : null,
        h(AnchoredMenu, {
          open: open.value && overflow.length > 0, anchor: anchor.value,
          'onUpdate:open': value => { if (!value) closeMenu(menuItems.value?.contains(document.activeElement)) }
        }, { default: () => h('div', { ref: menuItems, class: 'resource-row-actions__menu', onKeydown: handleMenuKeydown }, overflow.map(node => {
          const copy = cloneVNode(node, { role: 'menuitem', tabindex: -1 })
          copy.props.class = 'resource-row-actions__menu-item'
          copy.props.onClick = event => {
            event.stopPropagation()
            if (node.props?.disabled || node.props?.['aria-disabled'] === 'true') return
            closeMenu(true)
            const handlers = [node.props?.onClick].flat().filter(Boolean)
            handlers.forEach(handler => handler(event))
          }
          const content = [...(Array.isArray(node.children) ? node.children : []), h('span', node.props?.title || node.props?.['aria-label'] || '操作')]
          // Re-normalize the children kind when a plain-text or empty button
          // becomes an icon/label menu item, while keeping the original vnode's directives.
          const normalized = h(node.type, null, content)
          copy.children = normalized.children
          copy.shapeFlag = normalized.shapeFlag
          return copy
        })) })
      ])
    }
  }
})
</script>

<style scoped>
.resource-row-actions {
  --row-action-size: 32px;
  display: flex;
  align-items: center;
  gap: 6px;
  width: 100%;
  min-width: 0;
  flex-wrap: nowrap;
}
.resource-row-actions.is-card {
  margin-top: auto;
  padding-top: 8px;
  padding-bottom: 2px;
  border-top: 1px solid var(--border-subtle);
  flex-shrink: 0;
}
.resource-row-actions__menu { display: grid; gap: 4px; }
.resource-row-actions :deep(> :is(button, a)) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 var(--row-action-size);
  width: var(--row-action-size);
  height: var(--row-action-size);
  padding: 0;
  border: 1px solid var(--action-secondary-border);
  border-radius: var(--control-radius);
  background: var(--action-secondary-bg);
  color: var(--text-secondary);
  box-shadow: var(--control-shadow);
  cursor: pointer;
}
.resource-row-actions :deep(> :is(button, a):hover:not(:disabled)) {
  background: var(--action-secondary-hover);
  box-shadow: var(--control-hover-shadow);
}
.resource-row-actions :deep(> button:disabled) { opacity: 0.5; cursor: not-allowed; }
.resource-row-actions :deep(> :is(button, a):focus-visible) { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
</style>
