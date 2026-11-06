<script>
// Shared Full / Community presentation. Only card keys and positions are stored.
import { defineComponent, h, ref, computed, onMounted, onBeforeUnmount, Fragment } from 'vue'
import { getKVSetting, setKVSetting } from '@/api/settings.js'
const storageKey = `tradis-settings-layout-${__TRADIS_EDITION__}-v1`
const databaseKey = `settings_card_layout_${__TRADIS_EDITION__}_v1`
export default defineComponent({
  props: { sections: { type: Array, required: true } },
  setup(props, { slots, expose }) {
    const layout = ref({}), heights = ref({}), width = ref(1000), root = ref(null), dragging = ref(''), destination = ref(null), notice = ref('')
    const ready = ref(false), saveFailed = ref(false), dragAllowed = ref(true)
    let disposed = false, writes = Promise.resolve(), saveVersion = 0
    const interactive = 'input, textarea, select, button, a, label, summary, [contenteditable], [role="button"], [role="textbox"], [role="slider"], [role="combobox"], [role="switch"]'
    function parseLayout(value) {
      const parsed = typeof value === 'string' ? JSON.parse(value) : value
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error('布局数据无效')
      return Object.fromEntries(Object.entries(parsed).filter(([key, item]) => /^[A-Za-z][A-Za-z0-9]{0,63}$/.test(key) && [0, 1].includes(item?.column) && Number.isInteger(item?.order) && item.order >= 0 && item.order <= 1000))
    }
    async function load() {
      notice.value = '正在读取布局…'
      try {
        const stored = await getKVSetting(databaseKey)
        let value = stored.value
        if (!value) {
          let legacy = {}
          try { legacy = parseLayout(localStorage.getItem(storageKey)) } catch { /* no usable browser layout */ }
          if (Object.keys(legacy).length) {
            const initialized = await setKVSetting(databaseKey, JSON.stringify(legacy), { initialize: true })
            value = initialized.value
          }
        }
        if (disposed) return
        layout.value = value ? parseLayout(value) : {}
        ready.value = true; saveFailed.value = false; notice.value = ''
        try { localStorage.removeItem(storageKey) } catch { /* database is authoritative */ }
      } catch { if (!disposed) { ready.value = false; saveFailed.value = true; notice.value = '布局读取失败，请重试；暂不能调整位置。' } }
    }
    onMounted(load)
    const elements = new Map()
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(entries => {
      for (const entry of entries) {
        if (entry.target === root.value) width.value = entry.contentRect.width
        else { const key = entry.target.dataset.cardMeasure; const height = Math.ceil(entry.target.getBoundingClientRect().height); if (heights.value[key] !== height) heights.value = { ...heights.value, [key]: height } }
      }
    })
    const columns = computed(() => {
      const result = [[], []]
      props.sections.forEach((section, index) => {
        const item = layout.value[section.key]
        const column = item?.column === 0 || item?.column === 1 ? item.column : section.column === 'right' ? 1 : 0
        result[column].push({ key: section.key, order: Number.isFinite(item?.order) ? item.order : index })
      })
      return result.map(items => items.sort((a, b) => a.order - b.order).map(item => item.key))
    })
    function persist() {
      const snapshot = JSON.stringify(layout.value), version = ++saveVersion
      notice.value = '正在保存布局…'; saveFailed.value = false
      writes = writes.catch(() => {}).then(() => setKVSetting(databaseKey, snapshot)).then(() => {
        if (!disposed && version === saveVersion) { notice.value = '卡片位置已保存'; saveFailed.value = false }
      }).catch(() => {
        if (!disposed && version === saveVersion) { saveFailed.value = true; notice.value = '布局未保存，请重试；刷新后仍使用上次保存的位置。' }
      })
      return writes
    }
    function move(key, column, before) {
      if (!ready.value) return
      const next = columns.value.map(items => items.filter(item => item !== key))
      const index = before ? next[column].indexOf(before) : -1
      next[column].splice(index < 0 ? next[column].length : index, 0, key)
      layout.value = Object.fromEntries(next.flatMap((items, col) => items.map((item, order) => [item, { column: col, order }])))
      persist()
    }
    function keyboard(event, key, visible) {
      if (event.target !== event.currentTarget) return
      if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(event.key)) return
      event.preventDefault()
      const column = columns.value[0].includes(key) ? 0 : 1
      const items = columns.value[column].filter(item => visible.has(item)), index = items.indexOf(key)
      if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') move(key, event.key === 'ArrowLeft' ? 0 : 1)
      else if (event.key === 'ArrowUp' && index > 0) move(key, column, items[index - 1])
      else if (event.key === 'ArrowDown' && index < items.length - 1) move(key, column, items[index + 2])
    }
    function dragOver(event) {
      if (!dragging.value) return
      event.preventDefault()
      const bounds = root.value.getBoundingClientRect(), column = width.value < 760 ? 0 : event.clientX < bounds.left + bounds.width / 2 ? 0 : 1
      const candidates = [...root.value.querySelectorAll('[data-layout-key]')].filter(el => el.dataset.layoutKey !== dragging.value && (width.value < 760 || columns.value[column].includes(el.dataset.layoutKey)))
      const before = candidates.find(el => { const rect = el.getBoundingClientRect(); return event.clientY < rect.top + rect.height / 2 })?.dataset.layoutKey
      destination.value = { column, before }
      const scroll = root.value.closest('.settings-page')
      if (scroll) { const rect = scroll.getBoundingClientRect(); if (event.clientY < rect.top + 60) scroll.scrollTop -= 12; else if (event.clientY > rect.bottom - 60) scroll.scrollTop += 12 }
    }
    function drop(event) { event.preventDefault(); if (dragging.value && destination.value) move(dragging.value, destination.value.column, destination.value.before); dragging.value = ''; destination.value = null }
    function flatten(nodes) { return nodes.flatMap(node => node.type === Fragment ? flatten(node.children || []) : node.props?.['data-setting-key'] ? [node] : []) }
    function reset() { if (!ready.value) return; layout.value = {}; return persist() }
    expose({ reset, ready })
    onBeforeUnmount(() => { disposed = true; observer?.disconnect() })
    return () => {
      const nodes = flatten(slots.default?.() || []), visible = new Set(nodes.map(node => node.props['data-setting-key']))
      const ordered = columns.value.map(items => items.filter(key => visible.has(key)))
      const readingOrder = ordered.flat()
      nodes.sort((a, b) => readingOrder.indexOf(a.props['data-setting-key']) - readingOrder.indexOf(b.props['data-setting-key']))
      const positions = {}, offsets = [saveFailed.value ? 61 : 1, saveFailed.value ? 61 : 1]
      ordered.forEach((items, col) => items.forEach(key => { const column = width.value < 760 ? 0 : col; const height = (heights.value[key] || 200) + 16; positions[key] = { gridColumn: column + 1, gridRow: `${offsets[column]} / span ${height}` }; offsets[column] += height }))
      return h('div', { class: 'settings-card-layout', style: { gridTemplateColumns: width.value < 760 ? 'minmax(0, 1fr)' : 'repeat(2, minmax(0, 1fr))' }, ref: el => { if (root.value === el) return; if (root.value) observer?.unobserve(root.value); root.value = el; if (el) observer?.observe(el) }, onDragover: dragOver, onDrop: drop }, [
        ...nodes.map(node => {
          const key = node.props['data-setting-key'], label = props.sections.find(section => section.key === key)?.label || key
          return h('div', { key, class: ['settings-layout-item', { 'is-dragging': dragging.value === key, 'is-drop-target': destination.value?.before === key }], 'data-layout-key': key, style: positions[key], tabindex: 0, role: 'group', 'aria-label': `${label}：聚焦卡片后用方向键调整位置`, draggable: ready.value && dragAllowed.value,
            onPointerdown: event => { dragAllowed.value = !event.target.closest(interactive) },
            onPointerup: () => { dragAllowed.value = true },
            onKeydown: event => keyboard(event, key, visible),
            onDragstart: event => { if (!ready.value || !dragAllowed.value || event.target.closest(interactive)) { event.preventDefault(); return }; dragging.value = key; event.dataTransfer.effectAllowed = 'move'; event.dataTransfer.setData('text/plain', key) },
            onDragend: () => { dragging.value = ''; destination.value = null; dragAllowed.value = true }
          }, [
            h('div', { 'data-card-measure': key, ref: el => { const previous = elements.get(key); if (previous === el) return; if (previous) observer?.unobserve(previous); if (el) { elements.set(key, el); observer?.observe(el) } else elements.delete(key) } }, [node])
          ])
        }),
        h('span', { class: saveFailed.value ? 'layout-error' : 'layout-announcement', role: 'status' }, [notice.value, saveFailed.value ? h('button', { type: 'button', onClick: () => ready.value ? persist() : load() }, '重试') : null])
      ])
    }
  }
})
</script>
<style scoped>
.settings-card-layout { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); grid-auto-rows: 1px; column-gap: 16px; align-items: start; }
.settings-layout-item { position: relative; min-width: 0; }
.settings-layout-item :deep(.settings-card) { margin-bottom: 0; break-before: auto; }
.settings-layout-item[draggable='true'] { cursor: grab; }
.settings-layout-item:focus-visible { outline: 2px solid var(--color-primary-500); outline-offset: 2px; border-radius: var(--panel-radius); }
.layout-error { grid-column: 1 / -1; grid-row: 1 / span 60; padding: 8px 12px; background: var(--bg-elevated); color: var(--status-danger-fg); font-size: var(--text-body-size); }
.layout-error button { margin-left: 8px; color: inherit; text-decoration: underline; }
.is-dragging { opacity: .5; }
.is-drop-target { box-shadow: 0 -3px var(--color-primary-500); }
.layout-announcement { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
@media (max-width: 759px) { .settings-card-layout { grid-template-columns: minmax(0, 1fr); } }
</style>
