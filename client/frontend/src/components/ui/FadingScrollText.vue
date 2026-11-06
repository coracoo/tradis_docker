<template>
  <component :is="as" ref="element" class="fading-scroll-text" :class="{ 'has-more': hasMore, 'is-single-line': axis === 'x' }" @pointerdown.stop>
    <slot />
  </component>
</template>

<script setup>
// Public / Community shared: accessible text overflow, no service dependency.
import { nextTick, onBeforeUnmount, onMounted, onUpdated, ref } from 'vue'
import { createFadingTextController } from '@/utils/fadingOverflow.js'
import '@/assets/css/fadingOverflow.css'
const props = defineProps({
  as: { type: String, default: 'div' },
  axis: { type: String, default: 'y', validator: value => ['x', 'y'].includes(value) }
})
const element = ref(null)
const hasMore = ref(false)
let controller
function measure() { controller?.scheduleMeasure() }
function bind() {
  controller?.dispose()
  controller = createFadingTextController(element.value, {
    axis: props.axis,
    initialMeasure: false,
    onMeasure: state => { hasMore.value = state.hasEnd }
  })
}
onMounted(() => {
  bind()
  nextTick(measure)
})
onUpdated(() => {
  if (controller?.element !== element.value || element.value?.dataset.fadingScrollAxis !== props.axis) bind()
  measure()
})
onBeforeUnmount(() => controller?.dispose())
</script>

<style scoped>
.fading-scroll-text {
  min-width: 0;
  margin: 0;
  max-height: var(--fading-text-height, 4.5em);
  overflow: auto;
  overflow-wrap: anywhere;
  white-space: normal;
  scrollbar-width: none;
  overscroll-behavior: auto;
}
.fading-scroll-text::-webkit-scrollbar { display: none; }
.fading-scroll-text.is-single-line { white-space: nowrap; }
.fading-scroll-text:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; border-radius: 3px; }
</style>
