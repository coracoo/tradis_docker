<template>
  <section class="resource-panel">
    <div
      ref="bodyRef"
      class="resource-panel__body"
      :class="{ 'is-box-selecting': isBoxSelecting, 'is-selection-enabled': selectionItems !== null }"
      @pointerdown.capture="onPointerDown"
      @click.capture="onClickCapture"
      @dragstart="preventResourceDrag"
    >
      <slot />
    </div>
    <footer v-if="$slots.footer" class="resource-panel__footer" data-resource-pagination>
      <slot name="footer" />
    </footer>
    <SelectionMarquee :visible="isBoxSelecting" :style="selectionStyle" />
  </section>
</template>

<script setup>
import { computed, provide, ref } from 'vue'
import { resourceSelectionContextKey, useMarqueeSelection } from '@/composables/useMarqueeSelection.js'
import SelectionMarquee from './SelectionMarquee.vue'

const props = defineProps({
  selectionItems: { type: Array, default: null },
  checkedKeys: { type: Array, default: () => [] },
  selectionKey: { type: [String, Function], default: 'id' },
  selectionDisabled: Boolean
})
const emit = defineEmits(['update:checkedKeys'])
const bodyRef = ref(null)
const checked = computed({ get: () => props.checkedKeys, set: keys => emit('update:checkedKeys', keys) })
provide(resourceSelectionContextKey, checked)
const { isBoxSelecting, selectionStyle, onPointerDown, onClickCapture } = useMarqueeSelection(
  computed(() => props.selectionItems || []), bodyRef, {
    selectedKeys: checked,
    keyField: item => typeof props.selectionKey === 'function' ? props.selectionKey(item) : item[props.selectionKey],
    disabled: computed(() => props.selectionItems === null || props.selectionDisabled),
    // Page-owned filters and pagination retain their original selection policy.
    pruneSelection: false,
    previewOnClick: true
  }
)
function preventResourceDrag(event) {
  if (props.selectionItems !== null && event.target.closest('[data-selection-key]')) event.preventDefault()
}
</script>

<style scoped>
.resource-panel {
  box-sizing: border-box;
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  width: 100%;
  height: 100%;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  border: 1px solid var(--resource-line, var(--border-subtle));
  border-radius: var(--panel-radius);
  background: var(--resource-panel, var(--bg-secondary));
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
}

.resource-panel__body {
  flex: 1 1 auto;
  min-width: 0;
  min-height: 0;
  overflow: auto;
  scrollbar-gutter: stable;
}

/* Tables own both axes so their sticky header and scroll events share one
   viewport. Reserve a gutter only on that viewport, at the panel's edge. */
.resource-panel__body:has(.resource-table-frame) {
  overflow: hidden;
  scrollbar-gutter: auto;
}

.resource-panel__body.is-box-selecting { user-select: none; cursor: crosshair; }
.resource-panel__body :deep([data-selection-key].is-checked) {
  background: var(--detail-surface);
  box-shadow: inset 3px 0 0 var(--focus-ring), var(--surface-shadow);
}
.resource-panel__body :deep(.card-grid [data-selection-key]:has(.resource-selection-check) .card-header) {
  padding-inline-end: 30px;
}

@media (hover: hover) and (pointer: fine) {
  .resource-panel__body :deep([data-selection-key] .resource-selection-check),
  .resource-panel__body :deep(.resource-table__head input[type="checkbox"]),
  .resource-panel__body :deep(.resource-table__row .cell-check input[type="checkbox"]) {
    opacity: 0;
    transition: opacity var(--motion-duration-quick) var(--motion-ease-out);
  }

  .resource-panel__body :deep([data-selection-key]:is(:hover, :focus-within, .is-checked) .resource-selection-check),
  .resource-panel__body:is(:hover, :focus-within, :has(input:checked)) :deep(.resource-table__head input[type="checkbox"]),
  .resource-panel__body :deep(.resource-selection-check:has(input:checked)),
  .resource-panel__body :deep(.resource-table__row:is(:hover, :focus-within, .is-checked) .cell-check input[type="checkbox"]),
  .resource-panel__body :deep(.resource-table__row .cell-check input:checked),
  .resource-panel__body.is-box-selecting :deep(.resource-selection-check),
  .resource-panel__body.is-box-selecting :deep(.resource-table__head input[type="checkbox"]),
  .resource-panel__body.is-box-selecting :deep(.cell-check input[type="checkbox"]) {
    opacity: 1;
  }
}

.resource-panel__body :deep(.card-grid-wrapper) {
  box-sizing: border-box;
  width: 100%;
  min-height: 100%;
  padding: 16px;
}

.resource-panel__body :deep(.card-grid) {
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  align-content: start;
  align-items: stretch;
  gap: 16px;
  padding: 0;
}

.resource-panel__body :deep(.card-grid > *) {
  min-height: 236px;
}

.resource-panel__body :deep(.card-grid > [data-selection-key]) {
  border-radius: var(--panel-radius);
}

.resource-panel__body :deep(.card-grid > *:hover) {
  transform: none;
}

.resource-panel__body :deep(.card-grid > .is-selected) {
  border-color: var(--resource-accent, var(--color-primary-500));
  background: var(--bg-selected);
  box-shadow: inset 3px 0 0 var(--resource-accent, var(--color-primary-500)), inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
}

.resource-panel__footer {
  flex: 0 0 auto;
  padding: 10px 14px;
  border-top: 1px solid var(--resource-line, var(--border-subtle));
  background: var(--resource-surface, var(--bg-elevated));
}

@media (prefers-reduced-motion: reduce) {
  .resource-panel__body :deep(.card-grid > *),
  .resource-panel__body :deep(.card-grid > .is-selected) {
    animation: none;
    transition: none;
  }
}

@media (max-width: 1500px) {
  .resource-panel {
    min-height: 560px;
  }
}

@media (max-width: 720px) {
  .resource-panel__body :deep(.card-grid) {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
