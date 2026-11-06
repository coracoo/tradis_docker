<template>
  <div class="resource-workbench" :class="{ 'has-page-scroll': pageScroll }" :data-remote-readonly="showRemoteContext ? 'true' : 'false'">
    <section v-if="$slots.rail" class="resource-workbench__rail">
      <slot name="rail" />
    </section>
    <section v-if="$slots.toolbar" class="resource-workbench__toolbar">
      <slot name="toolbar" />
    </section>
    <div
      v-if="showRemoteContext"
      class="resource-workbench__remote-context"
      :class="remoteContextClass"
      :data-tone="remoteIndicatorTone"
      data-test="remote-context"
      role="status"
    >
      <StatusIndicator :tone="remoteIndicatorTone" />
      <strong>{{ environment.name }}</strong>
      <span>{{ remoteContextLabel }}</span>
    </div>
    <div class="resource-workbench__body">
      <slot />
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { useEditionResourceWorkbenchContext } from '@edition/resource-workbench-context'
import StatusIndicator from '@/components/ui/StatusIndicator.vue'
import { statusTone } from '@/utils/statusTone.js'

const props = defineProps({
  pageScroll: { type: Boolean, default: false },
  remoteContext: { type: Boolean, default: false },
  readState: { type: Object, default: null }
})

const {
  environment,
  showRemoteContext,
  isRemoteReadOnly,
  remoteContextClass,
  remoteContextLabel
} = useEditionResourceWorkbenchContext(() => props.remoteContext)

const remoteIndicatorTone = computed(() => {
  const tone = statusTone(environment.value?.status)
  if (tone === 'danger') return tone
  return remoteContextClass.value?.['is-stale'] ? 'warning' : tone
})
</script>

<style scoped>
.resource-workbench {
  --ops-bg: var(--bg-secondary);
  --ops-surface: var(--bg-elevated);
  --ops-panel: var(--bg-primary);
  --ops-ink: var(--text-primary);
  --ops-muted: var(--text-secondary);
  --ops-line: var(--border-subtle);
  --ops-strong-line: var(--border-default);
  --ops-green: var(--status-success-indicator);
  --ops-green-strong: var(--status-success-fg);
  --ops-cyan: var(--status-info-fg);
  --ops-blue: var(--status-primary-fg);
  --ops-amber: var(--status-warning-fg);
  --ops-red: var(--status-danger-fg);
  --ops-green-soft: var(--color-success-100);
  --ops-green-chip: var(--color-success-200);
  --ops-blue-soft: var(--color-primary-100);
  --ops-cyan-soft: var(--color-info-100);
  --ops-amber-soft: var(--color-warning-100);
  --ops-muted-soft: var(--bg-tertiary);
  --ops-row-hover: var(--bg-hover);
  --ops-row-active: var(--bg-selected);
  --ops-row-focus: var(--ops-row-hover);
  --resource-surface: var(--bg-elevated);
  --resource-panel: var(--bg-secondary);
  --resource-line: var(--border-subtle);
  --resource-line-strong: var(--border-default);
  --resource-ink: var(--text-primary);
  --resource-muted: var(--text-secondary);
  --resource-accent: var(--color-primary-500);
  --resource-accent-strong: var(--status-primary-fg);
  --resource-accent-soft: var(--color-primary-100);
  --resource-row-hover: var(--ops-row-hover);
  --resource-toolbar-search-width: 300px;
  --resource-toolbar-sort-width: 170px;
  --resource-rail-height: 68px;
  --resource-toolbar-height: 68px;
  --resource-table-head-height: 60px;
  --resource-table-row-height: 65px;
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: 16px;
  width: 100%;
  height: 100%;
  min-height: 0;
  padding: 24px 24px 0;
  overflow: hidden;
  color: var(--resource-ink);
  background: transparent;
  font-family: var(--font-sans, Inter, ui-sans-serif, system-ui, sans-serif);
  font-size: var(--text-body-size);
}

.resource-workbench__rail,
.resource-workbench__toolbar,
.resource-workbench__remote-context,
.resource-workbench__body {
  box-sizing: border-box;
  width: 100%;
  min-width: 0;
}

.resource-workbench__remote-context {
  display: flex;
  align-items: center;
  gap: 7px;
  flex: 0 0 auto;
  min-height: 30px;
  padding: 6px 10px;
  border: 1px solid color-mix(in srgb, var(--ops-cyan) 24%, var(--resource-line));
  border-radius: 8px;
  background: color-mix(in srgb, var(--ops-cyan-soft) 58%, var(--resource-surface));
  color: var(--resource-muted);
  font-size: var(--text-meta-size);
}

.resource-workbench__remote-context strong {
  color: var(--resource-ink);
  font-size: var(--text-meta-size);
  font-weight: 700;
}

.resource-workbench__remote-context[data-tone='warning'] {
  border-color: color-mix(in srgb, var(--ops-amber) 30%, var(--resource-line));
  background: color-mix(in srgb, var(--ops-amber-soft) 56%, var(--resource-surface));
}

.resource-workbench__remote-context[data-tone='danger'] {
  border-color: color-mix(in srgb, var(--status-danger-fg) 30%, var(--resource-line));
  background: var(--status-danger-bg);
}

.resource-workbench__remote-context[data-tone='neutral'] {
  border-color: var(--resource-line);
  background: var(--bg-secondary);
}

.resource-workbench[data-remote-readonly='true'] :deep([data-remote-write]) {
  display: none !important;
}

.resource-workbench__toolbar {
  container-type: inline-size;
}

.resource-workbench__rail,
.resource-workbench__toolbar {
  flex: 0 0 auto;
}

.resource-workbench__body {
  flex: 1 1 auto;
  min-height: 0;
  overflow: auto;
  scrollbar-gutter: stable;
}

/* Outer resource panes reserve their own edge track; text/card fades keep their
   separate hidden-scrollbar behavior. */
.resource-workbench__body,
.resource-workbench :deep(:is(.resource-panel__body, .resource-table-frame, .resource-context-panel-shell)) {
  scrollbar-gutter: stable;
}

.resource-workbench :deep(.resource-panel__body:has(.resource-table-frame)) {
  overflow: hidden;
  scrollbar-gutter: auto;
}

/* Whole-page content uses the same scrollbar at the workspace edge. */
.resource-workbench.has-page-scroll > .resource-workbench__body {
  flex: 0 0 auto;
  overflow: visible;
  scrollbar-gutter: auto;
}

@media (min-width: 769px) {
  .resource-workbench.has-page-scroll {
    height: 100%;
    min-height: 0;
    overflow: auto;
    scrollbar-gutter: stable;
  }
}

.resource-workbench__rail :deep(.resource-rail),
.resource-workbench__rail :deep(.compose-rail) {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: 8px;
  width: 100%;
  max-width: none;
  margin: 0;
}

.resource-workbench__rail :deep(.rail-card) {
  box-sizing: border-box;
  display: grid;
  grid-template-columns: 34px minmax(0, 1fr);
  grid-template-areas:
    "icon copy"
    "icon note";
  align-items: center;
  gap: 2px 10px;
  height: var(--resource-rail-height);
  min-height: var(--resource-rail-height);
  padding: 10px 12px;
  border: 1px solid var(--resource-line);
  border-radius: var(--panel-radius);
  background: var(--resource-surface);
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
  backdrop-filter: none;
}

.resource-workbench__rail :deep(.rail-icon) {
  grid-area: icon;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 34px;
  width: 34px;
  height: 34px;
  border-radius: var(--control-radius);
}

.resource-workbench__rail :deep(.rail-copy) {
  grid-area: copy;
  display: flex;
  flex-direction: row;
  align-items: baseline;
  gap: 8px;
  min-width: 0;
}

.resource-workbench__rail :deep(.rail-copy strong) {
  flex: 0 0 auto;
  font-size: var(--text-metric-size);
  line-height: 1;
  font-weight: 700;
}

.resource-workbench__rail :deep(.rail-copy span),
.resource-workbench__rail :deep(.rail-card small) {
  overflow: hidden;
  color: var(--resource-muted);
  font-size: var(--text-meta-size);
  text-overflow: ellipsis;
  white-space: nowrap;
}

.resource-workbench__rail :deep(.rail-card small) {
  grid-area: note;
}

.resource-workbench__toolbar :deep(.workbench-toolbar) {
  box-sizing: border-box;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
  min-height: var(--resource-toolbar-height);
  max-width: none;
  margin: 0;
  padding: 12px;
  border: 1px solid var(--resource-line);
  border-radius: var(--panel-radius);
  background: var(--resource-surface);
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
  backdrop-filter: none;
}

.resource-workbench__toolbar :deep(.workbench-toolbar-left) {
  display: flex;
  align-items: center;
  gap: 12px;
  flex: 1 1 auto;
  min-width: 0;
}

/* Batch controls must not move the rows under an active marquee. Keep the
   desktop toolbar on one line; narrow filter space remains horizontally usable. */
@media (min-width: 1281px) {
  .resource-workbench:has(.is-selection-enabled [data-selection-key].is-checked) .resource-workbench__toolbar :deep(.workbench-toolbar) {
    flex-wrap: nowrap;
  }
  .resource-workbench:has(.is-selection-enabled [data-selection-key].is-checked) .resource-workbench__toolbar :deep(.workbench-toolbar-left) {
    flex: 1 1 0%;
    flex-wrap: nowrap;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .resource-workbench:has(.is-selection-enabled [data-selection-key].is-checked) .resource-workbench__toolbar :deep(.workbench-toolbar-left::-webkit-scrollbar) {
    display: none;
  }
}

.resource-workbench__toolbar :deep(.workbench-toolbar-left > .search-input-wrapper) {
  box-sizing: border-box;
  flex: 0 0 var(--resource-toolbar-search-width);
  width: var(--resource-toolbar-search-width);
  min-width: var(--resource-toolbar-search-width);
  max-width: var(--resource-toolbar-search-width);
}

.resource-workbench__toolbar :deep(.workbench-toolbar-left > .sort-control) {
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex: 0 0 var(--resource-toolbar-sort-width);
  width: var(--resource-toolbar-sort-width);
  min-width: var(--resource-toolbar-sort-width);
  max-width: var(--resource-toolbar-sort-width);
  min-height: var(--control-height);
  padding: 0 8px 0 10px;
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  background: var(--bg-elevated);
  color: var(--text-secondary);
}

.resource-workbench__toolbar :deep(.workbench-toolbar-left > .sort-control select) {
  flex: 1;
  width: 0;
  min-width: 0;
  border: 0;
  outline: 0;
  background: transparent;
  color: var(--text-primary);
  font-family: var(--font-sans, Inter, ui-sans-serif, system-ui, sans-serif);
  font-size: var(--text-body-size);
  font-weight: 400;
  cursor: pointer;
}

.resource-workbench__toolbar :deep(.workbench-toolbar-left > .sort-control select option) {
  background: var(--bg-elevated);
  color: var(--text-primary);
}

.resource-workbench__toolbar :deep(.sort-control:focus-within) {
  outline: 2px solid var(--focus-ring);
  outline-offset: 2px;
}

.resource-workbench__toolbar :deep(.workbench-toolbar-left > .sort-control .sort-direction-btn) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 28px;
  width: 28px;
  height: 28px;
  padding: 0;
  border: 0;
  border-radius: 6px;
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  cursor: pointer;
}

.resource-workbench__toolbar :deep(.workbench-toolbar-left > .sort-control .sort-direction-btn:hover:not(:disabled)) {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.resource-workbench__toolbar :deep(.toolbar-right) {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  flex: 0 0 auto;
  min-width: 0;
}

.resource-workbench :deep(.icon-btn:not(.danger):not(.warning):not(.success):not(.info):not(.primary)) {
  background: var(--action-secondary-bg);
}

.resource-workbench :deep(.icon-btn:hover:not(:disabled):not(.danger):not(.warning):not(.success):not(.info):not(.primary)) {
  background: var(--action-secondary-hover);
}

.resource-workbench__toolbar :deep(.secondary-btn) {
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  flex: 0 0 auto;
  min-height: var(--control-height);
  padding: 0 14px;
  border: 1px solid var(--action-secondary-border);
  border-radius: var(--control-radius);
  background: var(--action-secondary-bg);
  color: var(--text-primary);
  font-family: var(--font-sans, Inter, ui-sans-serif, system-ui, sans-serif);
  font-size: var(--text-body-size);
  font-weight: 500;
  line-height: 20px;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color var(--motion-duration-quick) var(--motion-ease-out), border-color var(--motion-duration-quick) var(--motion-ease-out), color var(--motion-duration-quick) var(--motion-ease-out);
}

.resource-workbench__toolbar :deep(.secondary-btn:hover:not(:disabled)) {
  border-color: var(--border-default);
  background: var(--action-secondary-hover);
  color: var(--text-primary);
}

.resource-workbench__toolbar :deep(.secondary-btn:focus-visible) {
  outline: 2px solid var(--focus-ring);
  outline-offset: 2px;
}

.resource-workbench__toolbar :deep(.secondary-btn:disabled) {
  cursor: not-allowed;
  opacity: 0.55;
}

.resource-workbench__toolbar :deep(.primary-btn) {
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  flex: 0 0 auto;
  min-height: var(--control-height);
  padding: 0 14px;
  border: 1px solid transparent;
  border-radius: var(--control-radius);
  background: var(--action-primary-bg);
  box-shadow: var(--button-shadow);
  color: var(--action-primary-fg);
  font-family: var(--font-sans, Inter, ui-sans-serif, system-ui, sans-serif);
  font-size: var(--text-body-size);
  font-weight: 600;
  line-height: 20px;
  white-space: nowrap;
  cursor: pointer;
  transition: border-color var(--motion-duration-quick) var(--motion-ease-out), background-color var(--motion-duration-quick) var(--motion-ease-out), box-shadow var(--motion-duration-quick) var(--motion-ease-out);
}

.resource-workbench__toolbar :deep(.primary-btn:hover:not(:disabled)) {
  transform: none;
  border-color: transparent;
  background: var(--action-primary-hover);
  box-shadow: var(--control-hover-shadow);
}

.resource-workbench__toolbar :deep(.primary-btn:active:not(:disabled)) {
  background: var(--action-primary-active);
  box-shadow: var(--control-pressed-shadow);
}

.resource-workbench__toolbar :deep(.secondary-btn.runtime-warning) {
  color: var(--status-warning-fg);
  background: var(--status-warning-bg);
}

.resource-workbench__toolbar :deep(.secondary-btn.runtime-warning:hover:not(:disabled)) {
  color: var(--status-warning-fg);
  background: var(--status-warning-bg);
}

.resource-workbench__toolbar :deep(.secondary-btn.batch-danger) {
  color: var(--status-danger-fg);
  background: var(--status-danger-bg);
}

.resource-workbench__toolbar :deep(.secondary-btn.batch-danger:hover:not(:disabled)) {
  color: var(--status-danger-fg);
  background: var(--status-danger-bg);
}

.resource-workbench__toolbar :deep(.primary-btn:focus-visible) {
  outline: 2px solid var(--focus-ring);
  outline-offset: 2px;
}

.resource-workbench__toolbar :deep(.primary-btn:disabled) {
  cursor: not-allowed;
  opacity: 0.55;
}

@media (max-width: 900px) {
  .resource-workbench {
    height: auto;
    min-height: 100%;
    padding: 16px 16px 0;
    overflow: visible;
  }

  .resource-workbench__rail :deep(.resource-rail),
  .resource-workbench__rail :deep(.compose-rail) {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .resource-workbench__toolbar :deep(.workbench-toolbar) {
    align-items: stretch;
    flex-direction: column;
  }

  .resource-workbench__toolbar :deep(.workbench-toolbar-left) {
    align-items: stretch;
    flex-wrap: wrap;
    width: 100%;
  }

  .resource-workbench__toolbar :deep(.workbench-toolbar-left > .search-input-wrapper) {
    flex: 1 1 260px;
    width: auto;
    min-width: 0;
    max-width: none;
  }
}

@media (max-width: 1280px) {
  .resource-workbench__toolbar :deep(.workbench-toolbar) {
    align-items: stretch;
    flex-direction: column;
  }

  .resource-workbench__toolbar :deep(.workbench-toolbar-left) {
    flex: 0 0 auto;
    width: 100%;
  }

  .resource-workbench__toolbar :deep(.toolbar-right) {
    justify-content: flex-end;
    width: 100%;
  }
}

</style>
