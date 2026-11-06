<template>
  <div class="view-toggle" role="group" aria-label="视图切换">
    <SlidingSelectionIndicator class="view-toggle-indicator" active-selector=".view-toggle-button[aria-pressed='true']" />
    <button
      type="button"
      class="view-toggle-button"
      :class="{ active: modelValue === 'grid' }"
      data-view-option="grid"
      title="卡片网格"
      aria-label="切换到卡片网格视图"
      :aria-pressed="modelValue === 'grid'"
      @click="$emit('update:modelValue', 'grid')"
    >
      <DynamicIcon name="grid" :size="16" />
    </button>
    <button
      type="button"
      class="view-toggle-button"
      :class="{ active: modelValue === 'table' }"
      data-view-option="table"
      title="表格列表"
      aria-label="切换到表格列表视图"
      :aria-pressed="modelValue === 'table'"
      @click="$emit('update:modelValue', 'table')"
    >
      <DynamicIcon name="table" :size="16" />
    </button>
  </div>
</template>

<script setup>
import DynamicIcon from './DynamicIcon.vue'
import SlidingSelectionIndicator from './SlidingSelectionIndicator.vue'

defineProps({
  modelValue: {
    type: String,
    default: 'grid',
    validator: (value) => ['grid', 'table'].includes(value)
  }
})

defineEmits(['update:modelValue'])
</script>

<style scoped>
.view-toggle {
  --selection-indicator-bg: var(--bg-selected);
  position: relative;
  display: grid;
  grid-template-columns: repeat(2, 32px);
  gap: 2px;
  flex: 0 0 auto;
  padding: 3px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--control-radius);
  background: var(--bg-primary);
}

.view-toggle-button {
  position: relative;
  z-index: 1;
  width: 32px;
  height: 32px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 0;
  border-radius: var(--control-radius);
  background: transparent;
  color: var(--text-tertiary);
  cursor: pointer;
  transition: color var(--motion-duration-quick) var(--motion-ease-out);
}

.view-toggle-button:hover {
  color: var(--text-secondary);
}

.view-toggle-button:hover:not(.active) {
  background: var(--bg-hover);
}

.view-toggle-button.active {
  color: var(--text-primary);
}

.view-toggle-button:focus-visible {
  outline: 2px solid var(--focus-ring);
  outline-offset: 1px;
}
</style>
