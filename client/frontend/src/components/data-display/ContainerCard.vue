<template>
  <div class="container-card" :class="[statusClass]" @click="$emit('select')">
    <slot name="selection" />
    <!-- 名称 -->
    <div class="card-header">
      <div class="container-title-copy">
        <h3 class="container-name" :title="container.Names?.[0] || container.Id">{{ displayName }}</h3>
        <InlineRemarkInput v-if="!isRemoteEnvironment" :value="container.remark || ''" :label="`${displayName} 备注`" :save="value => saveRemark(container, value)" />
        <small v-else-if="container.remark" class="container-remark" :title="container.remark">{{ container.remark }}</small>
      </div>
    </div>

    <!-- 状态 -->
    <div class="status-row">
      <StatusBadge :status="containerState" :label="statusLabel" :class="containerState" :show-dot="false" />
      <span v-if="hasUpdate" class="update-badge" data-resource-badge="update">
        <DynamicIcon name="cloud-download" :size="12" />
        更新
      </span>
    </div>

    <!-- 信息列表 -->
    <div class="container-info">
      <div class="info-row">
        <span class="info-label">镜像</span>
        <span class="info-value" :title="container.Image">{{ shortImage }}</span>
      </div>
      <div class="info-row">
        <span class="info-label">端口</span>
        <span class="info-value">{{ portsText }}</span>
      </div>
      <div class="info-row">
        <span class="info-label">运行时间</span>
        <span class="info-value">{{ uptimeText }}</span>
      </div>
    </div>

    <!-- 操作按钮 -->
    <ResourceRowActions v-if="showActions" variant="card" class="card-actions">
      <button 
        v-if="canLifecycle && isRunning"
        class="action-btn warning"
        title="停止"
        data-resource-action="stop"
        :disabled="container.isSelf"
      @click.stop="$emit('stop')"
      >
        <DynamicIcon name="stop" :size="14" />
      </button>
      <button 
        v-if="canLifecycle && !isRunning"
        class="action-btn"
        title="启动"
        data-resource-action="start"
        :disabled="container.isSelf"
      @click.stop="$emit('start')"
      >
        <DynamicIcon name="play" :size="14" />
      </button>
      <button v-if="canLifecycle" :disabled="container.isSelf" class="action-btn warning" data-resource-action="restart" title="重启" @click.stop="$emit('restart')">
        <DynamicIcon name="restart" :size="14" />
      </button>
      <button v-if="canLogs" class="action-btn" data-resource-action="logs" title="日志" @click.stop="$emit('logs')">
        <DynamicIcon name="logs" :size="14" />
      </button>
      <button v-if="!isRemoteEnvironment" :disabled="container.isSelf" type="button" title="终端" data-resource-action="terminal" @click.stop="$emit('terminal')"><DynamicIcon name="terminal" :size="14" /></button>
      <button v-if="!isRemoteEnvironment" :disabled="container.isSelf" type="button" title="删除" data-resource-action="remove" @click.stop="$emit('remove')"><DynamicIcon name="delete" :size="14" /></button>
      <template #menu>
        <button v-if="!isRemoteEnvironment" :disabled="container.isSelf" type="button" title="强制停止" data-resource-action="stop" @click.stop="$emit('force-stop')"><DynamicIcon name="zap" :size="14" /></button>
      </template>
    </ResourceRowActions>
  </div>
</template>

<script setup>
import StatusBadge from '../ui/StatusBadge.vue'
import InlineRemarkInput from '@/components/resource-workbench/InlineRemarkInput.vue'
import { computed } from 'vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import ResourceRowActions from '@/components/resource-workbench/ResourceRowActions.vue'
import { formatDockerImageReference } from '@/utils/format.js'
import { containerDisplayStatus } from '@/utils/resourceStatus.js'
import { remoteCapabilityAllowed, useEnvironmentContext } from '@/composables/useEnvironmentContext.js'

const props = defineProps({
  saveRemark: { type: Function, default: () => false },
  container: {
    type: Object,
    required: true
  }
})

defineEmits(['select', 'start', 'stop', 'restart', 'logs', 'terminal', 'remove', 'force-stop', 'remark'])

const environmentContext = useEnvironmentContext()
const isRemoteEnvironment = computed(() => environmentContext.isRemoteEnvironment?.value === true)
const canLifecycle = computed(() => !isRemoteEnvironment.value || remoteCapabilityAllowed(environmentContext.environment?.value, 'container.manage'))
const canLogs = computed(() => !isRemoteEnvironment.value || remoteCapabilityAllowed(environmentContext.environment?.value, 'container.logs'))
const showActions = computed(() => canLifecycle.value || canLogs.value || !isRemoteEnvironment.value)

// 显示名称
const displayName = computed(() => {
  const name = props.container.Names?.[0] || ''
  return name.replace(/^\//, '') || props.container.Id?.substring(0, 12) || '未知'
})

// 镜像名
const shortImage = computed(() => {
  const image = formatDockerImageReference(props.container.Image)
  if (image.length > 30) {
    return image.substring(0, 27) + '...'
  }
  return image || '<none>'
})

const hasUpdate = computed(() => Boolean(
  props.container?.UpdateAvailable ?? props.container?.updateAvailable
))

// 状态判断
const isRunning = computed(() => {
  return props.container.State === 'running'
})

const containerState = computed(() => {
  return containerDisplayStatus(props.container)
})

const statusClass = computed(() => {
  return `container-${containerState.value}`
})

// 状态标签
const statusLabel = computed(() => {
  const labels = {
    'running': '运行中',
    'unhealthy': '不健康',
    'health-starting': '检测中',
    'stopped': '已停止',
    'paused': '已暂停',
    'restarting': '重启中',
    'removing': '移除中',
    'created': '已创建',
    'error': '故障',
    'unknown': '未知'
  }
  return labels[containerState.value] || containerState.value
})

// 端口信息
const portsText = computed(() => {
  const ports = props.container.Ports || []
  if (ports.length === 0) return '无映射'
  const publicPorts = dedupePublicPorts(ports)
  if (publicPorts.length === 0) return `${ports.length} 个端口`
  return `${publicPorts.length} 个公开端口`
})

function dedupePublicPorts(ports) {
  const seen = new Set()
  const result = []
  for (const port of ports) {
    if (!port.PublicPort) continue
    const key = `${port.PublicPort}:${port.PrivatePort}:${port.Type || 'tcp'}`
    if (seen.has(key)) continue
    seen.add(key)
    result.push(port)
  }
  return result
}

// 运行时间
const uptimeText = computed(() => {
  const status = props.container.Status || ''
  if (status.startsWith('Up ')) {
    return status.substring(3).replace(' ago', '')
  }
  if (status.startsWith('Exited')) {
    const match = status.match(/Exited \(\d+\) (.+)/)
    return match ? match[1] : '已停止'
  }
  return status || '-'
})

</script>

<style scoped>
.container-card {
  background: var(--bg-elevated);
  border: 1px solid var(--border-subtle);
  border-radius: var(--panel-radius);
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-shadow);
  padding: 16px;
  display: flex;
  flex-direction: column;
  transition: all 0.2s cubic-bezier(0.4, 0, 0.2, 1);
  cursor: pointer;
  position: relative;
  overflow: hidden;
  min-height: 236px;
  aspect-ratio: auto;
}

.container-card:hover {
  border-color: var(--border-default);
  transform: none;
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-hover-shadow);
}

.container-card:active {
  transition-duration: 0.1s;
}

.container-stopped .container-name {
  color: var(--text-secondary);
}

/* Running state is carried by the status label. */
.container-running {
  background: var(--bg-elevated);
}

.container-running:hover {
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-hover-shadow);
}

/* 头部 */
.card-header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 6px;
}

.container-title-copy {
  flex: 1;
  min-width: 0;
}

.container-remark {
  display: block;
  margin-top: 3px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-secondary);
  font-size: var(--text-meta-size);
}

.remark-edit-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 26px;
  flex-shrink: 0;
  border: 1px solid transparent;
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--text-tertiary);
  cursor: pointer;
}

.remark-edit-btn:hover,
.remark-edit-btn:focus-visible {
  background: var(--bg-hover);
  border-color: var(--border-default);
  color: var(--text-primary);
}

.container-name {
  font-size: var(--text-body-size);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

/* 状态行 */
.status-row {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 8px;
  flex-wrap: wrap;
}

.status-badge {
  display: inline-block;
  padding: 3px 8px;
  border-radius: 6px;
  font-size: var(--text-meta-size);
  font-weight: 500;
}

.update-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 3px 8px;
  border-radius: 6px;
  background: var(--status-info-bg);
  color: var(--status-info-fg);
  font-size: var(--text-meta-size);
  font-weight: 600;
}


/* 信息列表 */
.container-info {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-bottom: 8px;
  flex: 1;
}

.info-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.info-label {
  font-size: var(--text-meta-size);
  color: var(--text-tertiary);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}

.info-value {
  font-size: var(--text-body-size);
  color: var(--text-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 140px;
}

.info-value.mono {
  font-family: 'JetBrains Mono', monospace;
}

</style>
