<!-- Public / Community shared: follows committed selection, with no navigation or service effects. -->
<template>
  <span
    ref="indicatorRef"
    class="sliding-selection-indicator"
    :class="{ 'is-visible': visible, 'is-ready': ready, 'is-moving': moving }"
    :style="position"
    aria-hidden="true"
  />
</template>

<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps({ activeSelector: { type: String, required: true } })
const indicatorRef = ref(null)
const visible = ref(false)
const ready = ref(false)
const moving = ref(false)
const position = ref({ width: '0px', height: '0px', transform: 'translate3d(0, 0, 0)' })
let root
let activeItem = null
let frame = 0
let readyFrame = 0
let resizeObserver
let mutationObserver

function measure() {
  if (!root) return
  const item = root.querySelector(props.activeSelector)
  const rect = item?.getBoundingClientRect()
  if (!item || item.matches(':disabled,[aria-disabled="true"]') || !rect.width || !rect.height) {
    visible.value = false
    activeItem = null
    return
  }
  const bounds = root.getBoundingClientRect()
  const nextPosition = {
    width: `${rect.width}px`,
    height: `${rect.height}px`,
    transform: `translate3d(${rect.left - bounds.left + root.scrollLeft - root.clientLeft}px, ${rect.top - bounds.top + root.scrollTop - root.clientTop}px, 0)`
  }
  const changed = item !== activeItem
  const geometryChanged = Object.keys(nextPosition).some(key => nextPosition[key] !== position.value[key])
  if (changed || geometryChanged) {
    // Layout changes (including sidebar collapse) stay attached to the selected item;
    // only a new selection animates from the currently rendered position.
    moving.value = ready.value && changed
    position.value = nextPosition
  }
  if (changed) {
    activeItem = item
    resizeObserver?.disconnect()
    resizeObserver?.observe(root)
    resizeObserver?.observe(item)
  }
  visible.value = true
  if (!ready.value && !readyFrame) readyFrame = requestAnimationFrame(() => {
    ready.value = true
    readyFrame = 0
  })
}

function scheduleMeasure() {
  if (!frame) frame = requestAnimationFrame(() => { frame = 0; measure() })
}

watch(() => props.activeSelector, scheduleMeasure, { flush: 'post' })

onMounted(() => {
  root = indicatorRef.value.parentElement
  root.addEventListener('scroll', scheduleMeasure, { passive: true })
  window.addEventListener('resize', scheduleMeasure)
  document.fonts?.addEventListener?.('loadingdone', scheduleMeasure)
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(scheduleMeasure)
    resizeObserver.observe(root)
  }
  mutationObserver = new MutationObserver(records => {
    if (records.some(record => record.target !== indicatorRef.value)) scheduleMeasure()
  })
  mutationObserver.observe(root, {
    childList: true, subtree: true, characterData: true, attributes: true,
    attributeFilter: ['aria-selected', 'aria-current', 'aria-pressed', 'class', 'style', 'hidden', 'disabled', 'aria-disabled']
  })
  scheduleMeasure()
})

onBeforeUnmount(() => {
  cancelAnimationFrame(frame)
  cancelAnimationFrame(readyFrame)
  resizeObserver?.disconnect()
  mutationObserver?.disconnect()
  root?.removeEventListener('scroll', scheduleMeasure)
  window.removeEventListener('resize', scheduleMeasure)
  document.fonts?.removeEventListener?.('loadingdone', scheduleMeasure)
  root = null
})
</script>

<style scoped>
.sliding-selection-indicator {
  position: absolute;
  top: 0;
  left: 0;
  z-index: 0;
  pointer-events: none;
}

.sliding-selection-indicator::before {
  content: '';
  position: absolute;
  inset: 0;
  border-radius: var(--selection-indicator-radius, var(--control-radius));
  background: var(--selection-indicator-bg, var(--bg-selected));
  box-shadow: var(--selection-indicator-shadow, none);
  opacity: 0;
  transform: translateX(calc(-1 * var(--motion-distance-small, 8px)));
}

.sliding-selection-indicator.is-ready.is-moving {
  transition:
    transform var(--shell-transition-duration, 180ms) var(--motion-ease-out, ease-out),
    width var(--shell-transition-duration, 180ms) var(--motion-ease-out, ease-out),
    height var(--shell-transition-duration, 180ms) var(--motion-ease-out, ease-out);
}

.sliding-selection-indicator.is-ready::before {
  transition:
    opacity var(--motion-duration-quick, 120ms) ease,
    transform var(--motion-duration-quick, 120ms) var(--motion-ease-out, ease-out);
}

.sliding-selection-indicator.is-visible::before { opacity: 1; transform: translateX(0); }

@media (prefers-reduced-motion: reduce) {
  .sliding-selection-indicator.is-ready.is-moving,
  .sliding-selection-indicator.is-ready::before { transition: none; }
}
</style>
