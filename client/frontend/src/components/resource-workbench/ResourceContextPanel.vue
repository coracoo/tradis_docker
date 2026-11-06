<template>
  <section class="resource-context-panel-shell">
    <Transition name="resource-context-content" mode="out-in">
      <div
        :key="String(motionKey)"
        class="resource-context-panel-content"
        :data-motion-key="String(motionKey)"
      >
        <slot />
      </div>
    </Transition>
  </section>
</template>

<script setup>
defineProps({
  motionKey: {
    type: [String, Number],
    default: 'overview'
  }
})
</script>

<style scoped>
.resource-context-panel-shell {
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  flex: 1 1 auto;
  width: 100%;
  min-width: 0;
  min-height: 0;
  padding: 16px;
  overflow: auto;
  scrollbar-gutter: stable;
  border: 1px solid var(--resource-line, var(--border-subtle));
  border-radius: var(--panel-radius);
  background: var(--resource-panel, var(--bg-secondary));
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
}

.resource-context-panel-content {
  display: flex;
  flex: 1 1 auto;
  flex-direction: column;
  gap: 16px;
  width: 100%;
  min-width: 0;
  min-height: 0;
}

.resource-context-content-enter-active {
  transition:
    opacity var(--motion-duration-fast) var(--motion-ease-out),
    transform var(--motion-duration-fast) var(--motion-ease-out);
}

.resource-context-content-leave-active {
  transition:
    opacity var(--motion-duration-micro) var(--motion-ease-out),
    transform var(--motion-duration-micro) var(--motion-ease-out);
}

.resource-context-content-enter-from {
  opacity: 0;
  transform: translateY(var(--motion-distance-medium));
}

.resource-context-content-leave-to {
  opacity: 0;
  transform: translateY(calc(var(--motion-distance-micro) * -1));
}

.resource-context-panel-shell :deep(.context-header) {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.resource-context-panel-shell :deep(.context-header > div) {
  display: grid;
  gap: 4px;
  min-width: 0;
}

.resource-context-panel-shell :deep(.context-header-copy) {
  flex: 1 1 auto;
}

.resource-context-panel-shell :deep(.context-header > .context-header-remark) {
  flex: 0 1 38%;
  width: 38%;
  min-width: 84px;
  margin-inline-start: auto;
}

.resource-context-panel-shell :deep(.context-header strong),
.resource-context-panel-shell :deep(.context-header span) {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.resource-context-panel-shell :deep(.context-header strong) {
  color: var(--resource-ink);
  font-size: var(--text-section-size);
  font-weight: 700;
}

.resource-context-panel-shell :deep(.context-header span) {
  color: var(--resource-muted);
  font-size: 0.75rem;
}

.resource-context-panel-shell :deep(.resource-kind) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 auto;
  width: 34px;
  height: 34px;
  border-radius: var(--control-radius);
  color: var(--text-secondary);
  background: var(--bg-tertiary);
}

.resource-context-panel-shell :deep(.context-actions) {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(96px, 1fr));
  gap: 8px;
}

.resource-context-panel-shell :deep(.context-actions:has(> :nth-child(4))) {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.resource-context-panel-shell :deep(.detail-action:not(.action-button)) {
  min-height: var(--control-height);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-width: 0;
  padding: 0 10px;
  border-width: 1px;
  border-style: solid;
  border-radius: var(--control-radius);
  font-size: var(--text-body-size);
  line-height: 20px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color var(--motion-duration-quick) var(--motion-ease-out), background-color var(--motion-duration-quick) var(--motion-ease-out), color var(--motion-duration-quick) var(--motion-ease-out);
}

.resource-context-panel-shell :deep(.detail-action:where(:not(.action-button):not([data-resource-action]))) {
  border-color: var(--action-secondary-border);
  background: var(--action-secondary-bg);
  color: var(--resource-ink);
}

.resource-context-panel-shell :deep(.detail-action.info:not(.action-button):not([data-resource-action])) {
  color: var(--text-secondary);
}

.resource-context-panel-shell :deep(.detail-action.success:not(.action-button):not([data-resource-action])) {
  border-color: transparent;
  color: var(--action-primary-fg);
  background: var(--action-primary-bg);
}

.resource-context-panel-shell :deep(.detail-action.warning:not(.action-button):not([data-resource-action])),
.resource-context-panel-shell :deep(.detail-action.stop:not(.action-button):not([data-resource-action])) {
  color: var(--status-warning-fg);
  background: var(--status-warning-bg);
}

.resource-context-panel-shell :deep(.detail-action.danger:not(.action-button):not([data-resource-action])) {
  color: var(--status-danger-fg);
  background: var(--status-danger-bg);
}

.resource-context-panel-shell :deep(.detail-action.terminal:not(.action-button):not([data-resource-action])) {
  color: var(--text-secondary);
}

.resource-context-panel-shell :deep(.detail-action:hover:where(:not(:disabled):not(.action-button):not([data-resource-action]))) {
  background: var(--action-secondary-hover);
  border-color: var(--border-default);
  color: var(--text-primary);
}

.resource-context-panel-shell :deep(.detail-action.success:hover:not(:disabled):not(.action-button):not([data-resource-action])) {
  background: var(--action-primary-hover);
  border-color: transparent;
  color: var(--action-primary-fg);
}

.resource-context-panel-shell :deep(.detail-action.success:active:not(:disabled):not(.action-button):not([data-resource-action])) {
  background: var(--action-primary-active);
}

.resource-context-panel-shell :deep(.detail-action.warning:hover:not(:disabled):not(.action-button):not([data-resource-action])),
.resource-context-panel-shell :deep(.detail-action.stop:hover:not(:disabled):not(.action-button):not([data-resource-action])) {
  background: var(--status-warning-bg);
  color: var(--status-warning-fg);
}

.resource-context-panel-shell :deep(.detail-action.danger:hover:not(:disabled):not(.action-button):not([data-resource-action])) {
  background: var(--status-danger-bg);
  color: var(--status-danger-fg);
}

.resource-context-panel-shell :deep(.detail-action:focus-visible:not(.action-button)) {
  outline: 2px solid var(--focus-ring);
  outline-offset: 2px;
}

.resource-context-panel-shell :deep(.detail-action:disabled:not(.action-button)) {
  cursor: not-allowed;
  opacity: 0.45;
}

.resource-context-panel-shell :deep(.context-grid) {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}

.resource-context-panel-shell :deep(.context-grid > div),
.resource-context-panel-shell :deep(.context-section) {
  box-sizing: border-box;
  min-width: 0;
  padding: 12px;
  border: 1px solid var(--resource-line, var(--border-subtle));
  border-radius: var(--panel-radius);
  background: var(--detail-surface, var(--bg-tertiary));
}

.resource-context-panel-shell :deep(.context-grid span),
.resource-context-panel-shell :deep(.section-label) {
  margin: 0;
  color: var(--resource-muted);
  font-size: var(--text-meta-size);
  font-weight: 600;
  letter-spacing: 0.04em;
  text-transform: uppercase;
}

.resource-context-panel-shell :deep(.context-grid strong) {
  display: block;
  overflow: hidden;
  margin-top: 4px;
  color: var(--resource-ink);
  font-size: var(--text-body-size);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.resource-context-panel-shell :deep(.detail-lines) {
  display: grid;
  gap: 8px;
  margin: 10px 0 0;
  padding: 0;
  list-style: none;
}

.resource-context-panel-shell :deep(.detail-lines > span) {
  display: flex;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
  color: var(--resource-ink);
  font-size: var(--text-body-size);
}

.resource-context-panel-shell :deep(.detail-lines > span) {
  overflow-wrap: anywhere;
  word-break: break-word;
}

.resource-context-panel-shell :deep(.detail-lines b) {
  flex: 0 0 auto;
  color: var(--resource-muted);
  font-family: var(--font-sans);
  font-size: var(--text-body-size);
  font-weight: 500;
}

.resource-context-panel-shell :deep(.selected-detail .detail-lines > span) {
  display: grid;
  grid-template-columns: minmax(72px, 1fr) minmax(0, 1fr);
  align-items: start;
  gap: 8px 12px;
  min-height: 28px;
  padding: 4px 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  font-family: var(--font-sans);
  font-size: var(--text-body-size);
  line-height: 1.5;
}

.resource-context-panel-shell :deep(.selected-detail .detail-lines > span > :last-child) {
  min-width: 0;
  font-size: var(--text-body-size);
}

.resource-context-panel-shell :deep(.live-log-preview.log-stream-preview) {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
}

@media (max-width: 1500px) {
  .resource-context-panel-shell {
    min-height: 360px;
  }
}
</style>
