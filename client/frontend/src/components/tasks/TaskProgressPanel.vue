<template>
  <section class="task-progress-panel" :class="[{ 'is-compact': compact }, `is-${kind}`]" :aria-label="title || '任务进度'">
    <header class="task-progress-heading">
      <span class="task-progress-symbol" aria-hidden="true">
        <DynamicIcon :name="icon" :size="compact ? 16 : 20" :class="{ 'is-spinning': kind === 'running' }" />
      </span>
      <div class="task-progress-identity">
        <strong>{{ title || '后台任务' }}</strong>
        <span v-if="action" class="task-progress-action">{{ taskActionLabel(action) }}</span>
      </div>
      <StatusBadge :status="tone" :label="taskStatusLabel(status)" variant="minimal" />
      <div v-if="$slots.actions" class="task-progress-actions"><slot name="actions" /></div>
    </header>
    <p v-if="phase" class="task-progress-phase" role="status">{{ phase }}</p>
    <ol v-if="steps.length && !compact" class="task-progress-steps" aria-label="任务阶段">
      <li v-for="step in steps" :key="step.key" :class="`step-${step.status || 'pending'}`" :aria-current="step.status === 'running' ? 'step' : null">
        <span class="task-progress-step-mark" aria-hidden="true">
          <DynamicIcon v-if="step.status === 'completed'" name="check" :size="12" />
          <DynamicIcon v-else-if="step.status === 'error'" name="x" :size="12" />
          <span v-else />
        </span>
        <span>{{ step.label }}</span>
      </li>
    </ol>
    <div v-if="measuredProgress !== null" class="task-progress-meter">
      <progress :value="measuredProgress" max="100" :aria-label="progressLabel" />
      <span>{{ progressLabel }} {{ measuredProgress }}%</span>
    </div>
    <slot />
  </section>
</template>

<script setup>
// Public / Community shared. The caller supplies actual stages/measurements;
// this presentation component performs no requests or deployment operations.
import { computed } from 'vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import StatusBadge from '@/components/ui/StatusBadge.vue'
import { taskActionLabel, taskStatusKind, taskStatusLabel } from './taskProgress.js'

const props = defineProps({
  title: { type: String, default: '' },
  status: { type: String, default: 'running' },
  action: { type: String, default: '' },
  phase: { type: String, default: '' },
  steps: { type: Array, default: () => [] },
  progress: { type: Number, default: null },
  progressLabel: { type: String, default: '进度' },
  compact: Boolean
})
const kind = computed(() => taskStatusKind(props.status))
const tone = computed(() => ({ success: 'success', error: 'danger', cancelled: 'neutral', pending: 'info', running: 'info' })[kind.value])
const icon = computed(() => ({ success: 'check-circle', error: 'alert-circle', cancelled: 'x', pending: 'clock', running: 'loader-2' })[kind.value])
const measuredProgress = computed(() => props.progress !== null && Number.isFinite(props.progress) ? Math.round(Math.max(0, Math.min(100, props.progress))) : null)
</script>

<style scoped>
.task-progress-panel { min-width: 0; display: flex; flex-direction: column; gap: 16px; padding: 20px; border: 1px solid var(--border-subtle); border-radius: var(--panel-radius); background: var(--bg-secondary); color: var(--text-primary); }
.task-progress-heading { display: flex; align-items: center; gap: 12px; min-width: 0; }
.task-progress-symbol { display: grid; place-items: center; width: var(--control-height); height: var(--control-height); flex: none; color: var(--status-primary-fg); background: var(--action-soft-bg); border-radius: var(--control-radius); }
.task-progress-identity { display: flex; flex: 1; min-width: 0; flex-direction: column; gap: 3px; }
.task-progress-identity strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: var(--text-body-size); font-weight: 600; }
.task-progress-action, .task-progress-phase { color: var(--text-secondary); font-size: var(--text-meta-size); line-height: 1.5; }
.task-progress-phase { margin: 0; overflow-wrap: anywhere; }
.task-progress-actions { flex: none; display: flex; align-items: center; gap: 4px; }
.task-progress-steps { display: flex; align-items: flex-start; padding: 0; margin: 0; list-style: none; }
.task-progress-steps li { display: flex; flex: 1; align-items: center; gap: 8px; min-width: 0; color: var(--text-tertiary); font-size: var(--text-meta-size); line-height: 1.5; }
.task-progress-steps li:not(:last-child)::after { content: ''; height: 1px; background: var(--border-default); flex: 1; margin-inline: 8px; }
.task-progress-step-mark { width: 18px; height: 18px; flex: none; display: grid; place-items: center; border: 1px solid var(--border-default); border-radius: var(--radius-full); }
.task-progress-step-mark > span { width: 4px; height: 4px; border-radius: var(--radius-full); background: currentColor; }
.task-progress-steps .step-running { color: var(--status-primary-fg); font-weight: 600; }
.step-running .task-progress-step-mark { background: var(--action-soft-bg); border-color: var(--action-soft-border); }
.task-progress-steps .step-completed { color: var(--status-success-fg); }
.task-progress-steps .step-error { color: var(--status-danger-fg); }
.task-progress-meter { display: flex; align-items: center; gap: 12px; font-size: var(--text-meta-size); color: var(--text-secondary); }
.task-progress-meter progress { display: block; flex: 1; min-width: 0; height: 6px; border: 0; border-radius: var(--radius-full); overflow: hidden; background: var(--bg-hover); accent-color: var(--color-primary-500); }
.task-progress-meter progress::-webkit-progress-bar { background: var(--bg-hover); }
.task-progress-meter progress::-webkit-progress-value { background: var(--color-primary-500); }
.task-progress-meter progress::-moz-progress-bar { background: var(--color-primary-500); }
.is-success .task-progress-symbol { color: var(--status-success-fg); background: var(--status-success-bg); }
.is-error .task-progress-symbol { color: var(--status-danger-fg); background: var(--status-danger-bg); }
.is-cancelled .task-progress-symbol { color: var(--text-secondary); background: var(--bg-hover); }
.is-compact { gap: 8px; padding: 12px 16px; border: 0; border-radius: 0; background: transparent; }
.is-compact .task-progress-heading { gap: 8px; }
.is-compact .task-progress-symbol { width: var(--control-height-sm); height: var(--control-height-sm); }
.is-spinning { animation: task-progress-spin 1s linear infinite; }
@keyframes task-progress-spin { to { transform: rotate(360deg); } }
@media (max-width: 540px) { .task-progress-panel:not(.is-compact) { padding: 16px; } .task-progress-steps { flex-wrap: wrap; gap: 12px; } .task-progress-steps li { flex: 0 1 calc(50% - 6px); } .task-progress-steps li::after { display: none; } }
@media (prefers-reduced-motion: reduce) { .is-spinning { animation: none; } }
</style>
