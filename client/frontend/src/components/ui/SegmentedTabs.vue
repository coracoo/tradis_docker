<template>
  <div
    class="segmented-tabs"
    :class="{ 'is-compact': compact }"
    role="tablist"
    :aria-label="ariaLabel"
  >
    <SlidingSelectionIndicator class="segmented-tabs__pill" active-selector=".segmented-tabs__tab[aria-selected='true']" />
    <button
      v-for="option in options"
      :key="option.value"
      ref="tabRefs"
      type="button"
      class="segmented-tabs__tab"
      role="tab"
      :aria-selected="modelValue === option.value"
      :aria-controls="panelId || undefined"
      :tabindex="modelValue === option.value ? 0 : -1"
      :disabled="option.disabled"
      @click="select(option.value)"
      @keydown="handleKeydown(option.value, $event)"
    >
      <span>{{ option.label }}</span>
      <small v-if="option.count !== undefined">{{ option.count }}</small>
    </button>
  </div>
</template>

<script setup>
import { ref } from 'vue'
import SlidingSelectionIndicator from './SlidingSelectionIndicator.vue'

const props = defineProps({
  modelValue: { type: [String, Number], required: true },
  options: { type: Array, default: () => [] },
  ariaLabel: { type: String, default: '选项切换' },
  panelId: { type: String, default: '' },
  compact: { type: Boolean, default: false }
})

const emit = defineEmits(['update:modelValue', 'change'])
const tabRefs = ref([])

function select(value) {
  const option = props.options.find(item => item.value === value)
  if (!option || option.disabled || value === props.modelValue) return
  emit('update:modelValue', value)
  emit('change', value)
}

function handleKeydown(value, event) {
  const enabled = props.options.filter(option => !option.disabled)
  const index = enabled.findIndex(option => option.value === value)
  if (index < 0) return
  let nextIndex = index
  if (event.key === 'ArrowRight' || event.key === 'ArrowDown') nextIndex = (index + 1) % enabled.length
  else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') nextIndex = (index - 1 + enabled.length) % enabled.length
  else if (event.key === 'Home') nextIndex = 0
  else if (event.key === 'End') nextIndex = enabled.length - 1
  else return
  event.preventDefault()
  select(enabled[nextIndex].value)
  tabRefs.value[props.options.findIndex(option => option.value === enabled[nextIndex].value)]?.focus()
}

</script>

<style scoped>
.segmented-tabs {
  --selection-indicator-radius: var(--control-radius);
  --selection-indicator-bg: var(--bg-selected);
  position: relative;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
  padding: 3px;
  overflow-x: auto;
  border: 1px solid var(--border-subtle);
  border-radius: var(--control-radius);
  background: var(--bg-secondary);
  scrollbar-width: none;
}

.segmented-tabs::-webkit-scrollbar { display: none; }

.segmented-tabs__tab {
  position: relative;
  z-index: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 32px;
  padding: 0 12px;
  border: 0;
  border-radius: var(--control-radius);
  background: transparent;
  color: var(--text-secondary);
  font: inherit;
  font-size: 0.8125rem;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition: color var(--motion-duration-fast) var(--motion-ease-out);
}

.segmented-tabs__tab:hover,
.segmented-tabs__tab[aria-selected='true'] { color: var(--text-primary); }
.segmented-tabs__tab:hover:not(:disabled):not([aria-selected='true']) { background: var(--bg-hover); }
.segmented-tabs__tab[aria-selected='true'] { font-weight: 600; color: var(--status-primary-fg); }
.segmented-tabs__tab:disabled { opacity: 0.45; cursor: not-allowed; }
.segmented-tabs__tab:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: -2px; }
.segmented-tabs__tab small { color: var(--text-tertiary); font-size: var(--text-meta-size); }
.segmented-tabs__tab[aria-selected='true'] small { color: inherit; }

/* Compact is a layout hint only: every segmented control uses the Settings geometry. */
.segmented-tabs.is-compact { flex-shrink: 0; }

@media (prefers-reduced-motion: reduce) {
  .segmented-tabs__pill,
  .segmented-tabs__tab { transition: none !important; }
}
</style>
