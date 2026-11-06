<template>
  <span
    class="status-badge"
    :class="[`status-${type}`, `status-tone-${tone}`, { 'status-pulse': pulse, 'status-minimal': variant === 'minimal' }]"
    role="status"
    aria-live="polite"
    :aria-label="`${label}状态`"
  >
    <StatusIndicator v-if="showDot || variant === 'minimal'" class="status-dot" :class="[`dot-${status}`]" :status="status" :tone="tone" />
    <span v-if="icon" class="status-icon">
      <svg xmlns="http://www.w3.org/2000/svg" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" v-html="iconSvg"></svg>
    </span>
    <span class="status-label">{{ label }}</span>
  </span>
</template>

<script setup>
import { computed } from 'vue'
import StatusIndicator from './StatusIndicator.vue'
import { statusTone } from '@/utils/statusTone.js'

const props = defineProps({
  status: {
    type: String,
    default: 'default'
  },
  label: {
    type: String,
    default: ''
  },
  type: {
    type: String,
    default: ''
  },
  showDot: {
    type: Boolean,
    default: true
  },
  variant: {
    type: String,
    default: 'filled',
    validator: (value) => ['filled', 'minimal'].includes(value)
  },
  icon: {
    type: String,
    default: ''
  },
  pulse: {
    type: Boolean,
    default: false
  }
})

// Display labels and legacy type classes stay compatible; canonical tones come from statusTone.
const statusConfig = {
  running: { label: '运行中', type: 'success', icon: 'play' },
  healthy: { label: '健康', type: 'success', icon: 'check' },
  unhealthy: { label: '不健康', type: 'danger', icon: 'alert' },
  'health-starting': { label: '检测中', type: 'info', icon: 'refresh' },
  stopped: { label: '已停止', type: 'default', icon: 'square' },
  paused: { label: '已暂停', type: 'warning', icon: 'pause' },
  restarting: { label: '重启中', type: 'warning', icon: 'refresh' },
  removing: { label: '移除中', type: 'warning', icon: 'refresh' },
  created: { label: '已创建', type: 'info', icon: 'circle' },
  partial: { label: '部分运行', type: 'warning', icon: 'circle' },
  unused: { label: '未使用', type: 'default', icon: 'circle' },
  used: { label: '使用中', type: 'success', icon: 'check' },
  system: { label: '系统', type: 'warning', icon: 'home' },
  custom: { label: '自定义', type: 'primary', icon: 'settings' },
  update: { label: '更新', type: 'info', icon: 'arrow-up' },
  error: { label: '错误', type: 'danger', icon: 'x' },
  warning: { label: '警告', type: 'warning', icon: 'alert' },
  success: { label: '成功', type: 'success', icon: 'check' },
  default: { label: '默认', type: 'default', icon: 'circle' },
  unknown: { label: '未知', type: 'default', icon: 'circle' }
}

// 图标 SVG
const iconSvgs = {
  play: '<polygon points="5 3 19 12 5 21 5 3"/>',
  square: '<rect x="4" y="4" width="16" height="16" rx="2"/>',
  pause: '<rect x="6" y="4" width="4" height="16"/><rect x="14" y="4" width="4" height="16"/>',
  refresh: '<polyline points="23 4 23 10 17 10"/><path d="M20.49 15a9 9 0 1 1-2.12-9.36L23 10"/>',
  circle: '<circle cx="12" cy="12" r="10"/>',
  check: '<polyline points="20 6 9 17 4 12"/>',
  home: '<path d="M3 9l9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><polyline points="9 22 9 12 15 12 15 22"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z"/>',
  'arrow-up': '<line x1="12" y1="19" x2="12" y2="5"/><polyline points="5 12 12 5 19 12"/>',
  x: '<line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/>',
  alert: '<path d="M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z"/><line x1="12" y1="9" x2="12" y2="13"/><line x1="12" y1="17" x2="12.01" y2="17"/>'
}

const config = computed(() => statusConfig[props.status] || statusConfig.default)
const type = computed(() => props.type || config.value.type)
const tone = computed(() => props.type ? statusTone(props.type) : statusTone(props.status))
const label = computed(() => props.label || config.value.label)
const iconSvg = computed(() => iconSvgs[props.icon || config.value.icon] || iconSvgs.circle)
</script>

<style scoped>
.status-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: 9999px;
  font-size: var(--text-meta-size);
  font-weight: 600;
  line-height: 1;
  white-space: nowrap;
  background-color: var(--badge-bg);
  color: var(--badge-fg);
}
.status-tone-success {
  --badge-bg: var(--status-success-bg);
  --badge-fg: var(--status-success-fg);
}

.status-tone-info {
  --badge-bg: var(--status-info-bg);
  --badge-fg: var(--status-info-fg);
}

.status-tone-warning {
  --badge-bg: var(--status-warning-bg);
  --badge-fg: var(--status-warning-fg);
}

.status-tone-danger {
  --badge-bg: var(--status-danger-bg);
  --badge-fg: var(--status-danger-fg);
}

.status-tone-neutral {
  --badge-bg: var(--status-neutral-bg);
  --badge-fg: var(--status-neutral-fg);
}

.status-icon {
  display: flex;
  align-items: center;
  justify-content: center;
}

.status-icon svg {
  stroke: currentColor;
  fill: none;
  stroke-width: 2.5;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.status-minimal {
  background: transparent;
  padding: 3px;
  border-radius: 0;
  font-weight: 400;
  color: var(--text-secondary);
}

/* Existing pulse API remains explicitly opt-in. */
.status-pulse .status-dot {
  animation: pulse-dot 2s ease-in-out infinite;
}

@keyframes pulse-dot {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.6; }
}

@media (prefers-reduced-motion: reduce) {
  .status-pulse .status-dot { animation: none; }
}
</style>
