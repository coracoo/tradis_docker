// Community shared: pointer selection only; page-owned keys and actions stay authoritative.
import { computed, onBeforeUnmount, onMounted, ref, unref, watch } from 'vue'

const INTERACTIVE = 'button, a, input, label, select, textarea, [contenteditable], [role="button"], [role="dialog"], [role="menu"], .category-header, .resource-table__head, [role="columnheader"], [role="separator"], .workbench-toolbar, .toolbar, .preset-panel'
const DRAG_THRESHOLD = 5
const KEEP_SELECTION = `${INTERACTIVE}, [role="link"], [role="listbox"], [data-resource-pagination], .pagination-wrapper, .modal-overlay, .drawer-overlay, .drawer-panel, .search-overlay, .quick-actions-overlay, .quick-actions-menu, .notification-overlay, .notification-panel, .resource-column-menu, .dropdown-menu, .category-dropdown, .anchored-menu`

export const resourceSelectionContextKey = Symbol('resource-selection-checked-keys')

export function useMarqueeSelection(items, content, {
  selectedKeys = ref([]), keyField = 'id', disabled = false,
  itemSelector = '[data-selection-key]', keyAttribute = 'data-selection-key',
  pruneSelection = true, onClear = null, previewOnClick = false
} = {}) {
  const getKey = item => typeof keyField === 'function' ? keyField(item) : item[keyField]
  const readKeys = () => new Set(selectedKeys.value)
  const writeKeys = keys => { selectedKeys.value = [...keys] }
  const isBoxSelecting = ref(false)
  const rectangle = ref({ left: 0, top: 0, right: 0, bottom: 0 })
  let gesture = null
  let frame = null
  let suppressClick = false
  const mounted = ref(false)
  let outsidePress = null
  let outsideMoved = false

  const selectionStyle = computed(() => ({
    position: 'fixed',
    left: `${rectangle.value.left}px`,
    top: `${rectangle.value.top}px`,
    width: `${Math.max(0, rectangle.value.right - rectangle.value.left)}px`,
    height: `${Math.max(0, rectangle.value.bottom - rectangle.value.top)}px`
  }))

  function viewport() {
    const rect = gesture.element.getBoundingClientRect()
    return {
      left: Math.max(0, rect.left), top: Math.max(0, rect.top),
      right: Math.min(window.innerWidth, rect.right),
      bottom: Math.min(window.innerHeight, rect.bottom)
    }
  }

  function updateSelection() {
    if (!gesture || !isBoxSelecting.value) return
    const { element, point, anchor, base } = gesture
    const bounds = element.getBoundingClientRect()
    const clip = viewport()
    const end = {
      x: Math.max(clip.left, Math.min(clip.right, point.x)),
      y: Math.max(clip.top, Math.min(clip.bottom, point.y))
    }
    const start = {
      x: bounds.left + anchor.x - element.scrollLeft,
      y: bounds.top + anchor.y - element.scrollTop
    }
    const rect = {
      left: Math.min(start.x, end.x), right: Math.max(start.x, end.x),
      top: Math.min(start.y, end.y), bottom: Math.max(start.y, end.y)
    }
    rectangle.value = {
      left: Math.max(clip.left, rect.left), right: Math.min(clip.right, rect.right),
      top: Math.max(clip.top, rect.top), bottom: Math.min(clip.bottom, rect.bottom)
    }
    const available = new Map(items.value.map(item => [String(getKey(item)), getKey(item)]))
    const next = new Set(base)
    for (const card of element.querySelectorAll(itemSelector)) {
      const id = available.get(card.getAttribute(keyAttribute))
      if (id === undefined) continue
      const box = card.getBoundingClientRect()
      if (box.width > 0 && box.height > 0 && box.left < rect.right && box.right > rect.left && box.top < rect.bottom && box.bottom > rect.top) {
        next.add(id)
      }
    }
    writeKeys(next)
  }

  function scrollAtEdge() {
    frame = null
    if (!gesture || !isBoxSelecting.value) return
    const clip = viewport()
    const { element, point } = gesture
    if (point.x < clip.left || point.x > clip.right) return
    const edge = 32
    const speed = point.y < clip.top + edge
      ? -Math.min(18, Math.ceil((clip.top + edge - point.y) / edge * 14))
      : point.y > clip.bottom - edge
        ? Math.min(18, Math.ceil((point.y - clip.bottom + edge) / edge * 14))
        : 0
    if (!speed) return
    const previous = element.scrollTop
    element.scrollTop = Math.max(0, Math.min(element.scrollHeight - element.clientHeight, previous + speed))
    if (element.scrollTop !== previous) {
      updateSelection()
      frame = requestAnimationFrame(scrollAtEdge)
    }
  }

  function queueScroll() {
    if (frame === null) frame = requestAnimationFrame(scrollAtEdge)
  }

  function cleanup() {
    window.removeEventListener('pointermove', onPointerMove)
    window.removeEventListener('pointerup', onPointerUp)
    window.removeEventListener('pointercancel', onPointerCancel)
    window.removeEventListener('blur', onPointerCancel)
    window.removeEventListener('keydown', onKeyDown)
    window.removeEventListener('scroll', onScroll, true)
    window.removeEventListener('resize', onScroll)
    if (frame !== null) cancelAnimationFrame(frame)
    frame = null
    gesture = null
    isBoxSelecting.value = false
  }

  function endCancelledGesture(restorePrevious) {
    const dragged = isBoxSelecting.value
    if (restorePrevious && gesture && dragged) writeKeys(gesture.previous)
    cleanup()
    suppressClick ||= dragged
  }

  function cancelBoxSelection() { endCancelledGesture(true) }
  function stopBoxSelection() { endCancelledGesture(false) }

  function matchesPointer(event) {
    return gesture && (event.pointerId === undefined || gesture.pointerId === undefined || event.pointerId === gesture.pointerId)
  }

  function onPointerMove(event) {
    if (!matchesPointer(event)) return
    gesture.point = { x: event.clientX, y: event.clientY }
    if (!isBoxSelecting.value) {
      if (Math.hypot(event.clientX - gesture.start.x, event.clientY - gesture.start.y) < DRAG_THRESHOLD) return
      isBoxSelecting.value = true
      window.getSelection()?.removeAllRanges()
    }
    event.preventDefault()
    updateSelection()
    queueScroll()
  }

  function onPointerUp(event) {
    if (!matchesPointer(event)) return
    if (isBoxSelecting.value) {
      gesture.point = { x: event.clientX, y: event.clientY }
      updateSelection()
      suppressClick = true
    }
    cleanup()
  }

  function onPointerCancel(event) {
    if (event.type === 'blur' || matchesPointer(event)) cancelBoxSelection()
  }

  function onKeyDown(event) {
    if (event.key === 'Escape') {
      event.preventDefault()
      cancelBoxSelection()
    }
  }

  function onScroll() {
    updateSelection()
    if (isBoxSelecting.value) queueScroll()
  }

  function onPointerDown(event) {
    suppressClick = false
    if (unref(disabled) || event.button !== 0 || event.pointerType === 'touch' || event.isPrimary === false) return
    const element = content.value
    const target = event.target?.closest ? event.target : event.target?.parentElement
    if (!element?.contains(target)) return
    const interactive = target.closest(INTERACTIVE)
    // Resource names are also preview controls; a drag from their text selects
    // rows, while a click keeps its original preview action.
    if (interactive && !(previewOnClick && interactive.matches('.resource-name-button') && interactive.closest(itemSelector))) return
    cancelBoxSelection()
    suppressClick = false
    const bounds = element.getBoundingClientRect()
    const previous = readKeys()
    gesture = {
      element, pointerId: event.pointerId, previous,
      base: event.ctrlKey || event.metaKey || event.shiftKey ? previous : new Set(),
      start: { x: event.clientX, y: event.clientY },
      point: { x: event.clientX, y: event.clientY },
      anchor: { x: event.clientX - bounds.left + element.scrollLeft, y: event.clientY - bounds.top + element.scrollTop }
    }
    window.addEventListener('pointermove', onPointerMove, { passive: false })
    window.addEventListener('pointerup', onPointerUp)
    window.addEventListener('pointercancel', onPointerCancel)
    window.addEventListener('blur', onPointerCancel)
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', onScroll)
  }

  function onClickCapture(event) {
    if (!suppressClick) return
    suppressClick = false
    if (event.detail === 0) return
    event.preventDefault()
    event.stopPropagation()
  }

  function onDocumentPointerDown(event) {
    if (event.button !== 0 || event.isPrimary === false) return
    suppressClick = false
    outsideMoved = false
    outsidePress = { x: event.clientX, y: event.clientY, id: event.pointerId }
  }

  function onDocumentPointerMove(event) {
    if (!outsidePress || (outsidePress.id !== undefined && event.pointerId !== undefined && outsidePress.id !== event.pointerId)) return
    if (Math.hypot(event.clientX - outsidePress.x, event.clientY - outsidePress.y) >= DRAG_THRESHOLD) outsideMoved = true
  }

  function onDocumentPointerCancel() { outsideMoved = true; outsidePress = null }
  function onDocumentScroll() { if (outsidePress) outsideMoved = true }

  function isScrollbarClick(target, event) {
    const element = content.value
    if (target === element && element.clientWidth > 0 && element.clientHeight > 0) {
      const bounds = element.getBoundingClientRect()
      if (element.offsetWidth > element.clientWidth && event.clientX >= bounds.left + element.clientLeft + element.clientWidth) return true
      if (element.offsetHeight > element.clientHeight && event.clientY >= bounds.top + element.clientTop + element.clientHeight) return true
    }
    return target === document.documentElement && document.documentElement.clientWidth > 0 && event.clientX >= document.documentElement.clientWidth
  }

  function onDocumentClick(event) {
    const moved = outsideMoved
    outsidePress = null
    outsideMoved = false
    if (unref(disabled) || !selectedKeys.value.length || isBoxSelecting.value) return
    // The click generated by releasing a marquee is never an outside dismissal.
    if (suppressClick) { onClickCapture(event); return }
    if (moved || event.defaultPrevented || event.detail === 0 || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
    const target = event.target?.closest ? event.target : event.target?.parentElement
    const element = content.value
    if (!target || !element || target.closest(KEEP_SELECTION) || isScrollbarClick(target, event)) return
    const item = target.closest(itemSelector)
    const itemInContent = item && element.contains(item)
    if (itemInContent && selectedKeys.value.some(key => String(key) === item.getAttribute(keyAttribute))) return
    if (onClear) onClear()
    else writeKeys([])
    if (itemInContent && !previewOnClick) {
      // First click leaves selection mode; it must not launch an app or open details.
      event.preventDefault()
      event.stopPropagation()
    }
  }

  function attachOutsideListeners() {
    document.addEventListener('pointerdown', onDocumentPointerDown, true)
    document.addEventListener('pointermove', onDocumentPointerMove, true)
    document.addEventListener('pointercancel', onDocumentPointerCancel, true)
    document.addEventListener('scroll', onDocumentScroll, true)
    document.addEventListener('click', onDocumentClick, true)
  }

  function detachOutsideListeners() {
    document.removeEventListener('pointerdown', onDocumentPointerDown, true)
    document.removeEventListener('pointermove', onDocumentPointerMove, true)
    document.removeEventListener('pointercancel', onDocumentPointerCancel, true)
    document.removeEventListener('scroll', onDocumentScroll, true)
    document.removeEventListener('click', onDocumentClick, true)
    outsidePress = null
    outsideMoved = false
  }

  watch(() => mounted.value && !unref(disabled) && selectedKeys.value.length > 0, active => {
    if (active) attachOutsideListeners()
    else detachOutsideListeners()
  }, { flush: 'sync' })
  onMounted(() => { mounted.value = true })

  watch(() => items.value.map(getKey), ids => {
    // Page-owned clears (environment, filtering, reload) must never be undone.
    stopBoxSelection()
    if (pruneSelection) {
      const available = new Set(ids)
      writeKeys([...readKeys()].filter(id => available.has(id)))
    }
  }, { flush: 'sync' })
  watch(() => unref(disabled), value => {
    if (value) stopBoxSelection()
  }, { flush: 'sync' })
  onBeforeUnmount(() => { mounted.value = false; detachOutsideListeners(); stopBoxSelection() })

  return {
    isBoxSelecting, selectionStyle, onPointerDown, onClickCapture, cancelBoxSelection
  }
}
