<template>
  <button
    :type="htmlType"
    class="action-button"
    :class="[
      `type-${type}`,
      `variant-${variant}`,
      `size-${size}`,
      { 
        'is-loading': loading,
        'is-iconless': !icon,
        'is-disabled': disabled || loading,
        'is-block': block
      }
    ]"
    :disabled="disabled || loading"
    :aria-label="text || null"
    :aria-busy="loading"
    @click="handleClick"
    @keydown.enter="handleKeydown"
    @keydown.space="handleKeydown"
  >
    <span v-if="icon || loading" class="btn-state-icon" :class="{ 'btn-state-overlay': !icon }" aria-hidden="true">
      <Transition name="action-state">
        <span v-if="loading" key="loading" class="btn-spinner">
          <svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <line x1="12" y1="2" x2="12" y2="6"/>
            <line x1="12" y1="18" x2="12" y2="22"/>
            <line x1="4.93" y1="4.93" x2="7.76" y2="7.76"/>
            <line x1="16.24" y1="16.24" x2="19.07" y2="19.07"/>
            <line x1="2" y1="12" x2="6" y2="12"/>
            <line x1="18" y1="12" x2="22" y2="12"/>
            <line x1="4.93" y1="19.07" x2="7.76" y2="16.24"/>
            <line x1="16.24" y1="7.76" x2="19.07" y2="4.93"/>
          </svg>
        </span>
        <span v-else-if="icon" :key="icon" class="btn-icon">
          <DynamicIcon :name="icon" :size="iconSize" :width="iconSize" :height="iconSize" />
        </span>
      </Transition>
    </span>
    <span class="btn-text" role="none">
      <slot>{{ text }}</slot>
    </span>
  </button>
</template>

<script setup>
import { computed } from 'vue'
import { useUiStore } from '@/stores/ui.js'
import DynamicIcon from './DynamicIcon.vue'

const uiStore = useUiStore()

const props = defineProps({
  htmlType: {
    type: String,
    default: 'button',
    validator: (v) => ['button', 'submit', 'reset'].includes(v)
  },
  type: {
    type: String,
    default: 'default',
    validator: (v) => ['default', 'primary', 'success', 'info', 'warning', 'danger', 'ghost'].includes(v)
  },
  variant: {
    type: String,
    default: 'soft',
    validator: (v) => ['soft', 'solid'].includes(v)
  },
  size: {
    type: String,
    default: 'md',
    validator: (v) => ['sm', 'md', 'lg'].includes(v)
  },
  text: {
    type: String,
    default: ''
  },
  icon: {
    type: String,
    default: ''
  },
  loading: {
    type: Boolean,
    default: false
  },
  disabled: {
    type: Boolean,
    default: false
  },
  block: {
    type: Boolean,
    default: false
  },
  confirm: {
    type: [Boolean, String],
    default: false
  }
})

const emit = defineEmits(['click'])

const iconSize = computed(() => {
  const sizes = { sm: 14, md: 16, lg: 18 }
  return sizes[props.size] || 16
})


let confirming = false
let approvedNativeClick = false

function handleKeydown(event) {
  // 表单按钮交给浏览器生成 click，保留 Enter/Space 的默认提交与校验时机。
  if (props.htmlType !== 'button') return
  event.preventDefault()
  handleClick(event)
}

async function handleClick(event) {
  const alreadyConfirmed = approvedNativeClick
  approvedNativeClick = false
  if (props.loading || props.disabled || confirming) {
    event.preventDefault()
    return
  }
  
  if (props.confirm && !alreadyConfirmed) {
    const button = event.currentTarget
    const htmlType = props.htmlType
    // 异步确认前同步阻止提交或重置；currentTarget 在 await 后会被浏览器清空。
    if (htmlType !== 'button') event.preventDefault()
    const message = typeof props.confirm === 'string' ? props.confirm : '确定执行此操作？'
    let confirmed
    confirming = true
    try {
      confirmed = await uiStore.confirm({
        type: props.type === 'danger' ? 'danger' : 'warning',
        title: '确认操作',
        message,
        confirmText: '确定'
      })
    } finally {
      confirming = false
    }
    if (!confirmed || props.loading || props.disabled) return

    if (htmlType !== 'button') {
      if (!button?.isConnected || button.type !== htmlType) return
      // 重走一次原生激活，让 click.prevent、校验和 submitter 都由浏览器处理。
      // 此次激活只绕过已完成的确认，组件 click 仍只向消费者发送一次。
      approvedNativeClick = true
      try {
        button.click()
      } finally {
        approvedNativeClick = false
      }
      return
    }
  }
  
  emit('click', event)
}
</script>

<style scoped>
.action-button {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  flex: 0 0 auto;
  max-width: 100%;
  border: 1px solid transparent;
  border-radius: var(--control-radius);
  font-family: inherit;
  font-weight: 600;
  line-height: 1.4;
  cursor: pointer;
  transition: background-color var(--motion-duration-quick) var(--motion-ease-out), color var(--motion-duration-quick) var(--motion-ease-out), border-color var(--motion-duration-quick) var(--motion-ease-out);
  white-space: normal;
  /* P2: 按钮微交互 - 防止文字被选中 */
  user-select: none;
  -webkit-user-select: none;
}

.action-button:focus {
  outline: none;
  box-shadow: 0 0 0 3px var(--color-primary-500-20);
}

.action-button:focus-visible {
  outline: 2px solid var(--focus-ring);
  outline-offset: 2px;
}

/* 尺寸 */
.size-sm {
  min-height: var(--control-height-sm);
  padding: 5px 12px;
  font-size: 0.8125rem;
}

.size-md {
  min-height: var(--control-height);
  padding: 9px 16px;
  font-size: 0.875rem;
}

.size-lg {
  min-height: var(--control-height-lg);
  padding: 11px 24px;
  font-size: 1rem;
}

.size-sm.is-iconless,
.size-md.is-iconless {
  padding-inline: 20px;
}

/* Icon actions use the same control height and square shape in every view. */
.action-button:has(> .btn-state-icon):has(> .btn-text:empty) {
  width: var(--control-height);
  min-width: var(--control-height);
  padding: 0;
  gap: 0;
  flex-shrink: 0;
}
.action-button.size-sm:has(> .btn-state-icon):has(> .btn-text:empty) {
  width: var(--control-height-sm);
  min-width: var(--control-height-sm);
}
.action-button.size-lg:has(> .btn-state-icon):has(> .btn-text:empty) {
  width: var(--control-height-lg);
  min-width: var(--control-height-lg);
}
.btn-text:empty { display: none; }

/* 类型 */
.type-default {
  box-shadow: var(--control-shadow);
  background: var(--action-secondary-bg);
  color: var(--text-primary);
  border-color: var(--action-secondary-border);
}

.type-default:hover:not(.is-disabled) {
  box-shadow: var(--control-hover-shadow);
  background: var(--action-secondary-hover);
}

.type-default:active:not(.is-disabled) {
  box-shadow: var(--control-pressed-shadow);
  background: var(--action-secondary-bg);
}

.type-primary {
  background: var(--action-primary-bg);
  color: var(--action-primary-fg);
  box-shadow: var(--button-shadow);
}

.type-primary:hover:not(.is-disabled) {
  background: var(--action-primary-hover);
  box-shadow: var(--control-hover-shadow);
}

.type-primary:active:not(.is-disabled) {
  background: var(--action-primary-active);
  box-shadow: var(--control-pressed-shadow);
}

.type-success {
  --semantic-fg: var(--status-success-fg);
  --semantic-bg: var(--status-success-bg);
  --semantic-solid: var(--color-success-600);
  --semantic-solid-hover: var(--color-success-700);
}
.type-info {
  --semantic-fg: var(--status-info-fg);
  --semantic-bg: var(--status-info-bg);
  --semantic-solid: var(--color-info-600);
  --semantic-solid-hover: var(--color-info-700);
}
.type-warning {
  --semantic-fg: var(--status-warning-fg);
  --semantic-bg: var(--status-warning-bg);
  --semantic-solid: var(--color-warning-600);
  --semantic-solid-hover: var(--color-warning-700);
}
.type-danger {
  --semantic-fg: var(--status-danger-fg);
  --semantic-bg: var(--status-danger-bg);
  --semantic-solid: var(--color-danger-600);
  --semantic-solid-hover: var(--color-danger-700);
}
.type-success, .type-info, .type-warning, .type-danger {
  background: var(--semantic-bg);
  border-color: color-mix(in srgb, var(--semantic-fg) 25%, transparent);
  box-shadow: var(--control-shadow);
  color: var(--semantic-fg);
}
.type-success:hover:not(.is-disabled), .type-info:hover:not(.is-disabled),
.type-warning:hover:not(.is-disabled), .type-danger:hover:not(.is-disabled) {
  box-shadow: var(--control-hover-shadow);
  background: var(--semantic-bg);
}
.variant-solid:is(.type-success, .type-info, .type-warning, .type-danger) {
  background: var(--semantic-solid);
  color: var(--action-semantic-fg);
}
.variant-solid:is(.type-success, .type-info, .type-warning, .type-danger):hover:not(.is-disabled) {
  background: var(--semantic-solid-hover);
}

.type-ghost {
  background: transparent;
  color: var(--text-secondary);
}

.type-ghost:hover:not(.is-disabled) {
  background: var(--bg-tertiary);
  color: var(--text-primary);
}

.type-ghost:active:not(.is-disabled) {
  background: var(--border-subtle);
}

/* 状态 */
.is-disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.is-loading .btn-spinner {
  animation: spin 1s linear infinite;
}

.is-block {
  width: 100%;
}

/* 图标 */
.btn-state-icon {
  display: inline-grid;
  flex: 0 0 18px;
  width: 18px;
  height: 18px;
  place-items: center;
}

.btn-text { min-width: 0; overflow-wrap: anywhere; }

.btn-state-overlay {
  position: absolute;
  inset: 0 auto 0 4px;
  width: 12px;
  height: auto;
  pointer-events: none;
}

.btn-state-overlay .btn-spinner svg {
  width: 12px;
  height: 12px;
}

.btn-state-icon > * {
  grid-area: 1 / 1;
  display: inline-flex;
}

.btn-icon svg,
.btn-spinner svg {
  stroke: currentColor;
  fill: none;
  stroke-width: 2;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.action-state-enter-active,
.action-state-leave-active {
  transition:
    opacity var(--motion-duration-quick) var(--motion-ease-out);
}

.action-state-enter-from,
.action-state-leave-to {
  opacity: 0;
}

@media (prefers-reduced-motion: reduce) {
  .is-loading .btn-spinner {
    animation: none;
  }
}
</style>
