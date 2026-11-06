<template>
  <div 
    class="compose-card"
    :class="[statusClass, { 'is-selected': selected, 'is-self': project.isSelf, 'is-standalone': isStandalone }]"
    @click="$emit('click', project)"
  >
    <slot name="selection" />
    <!-- 名称 -->
    <div class="card-header">
      <div class="name-wrapper">
        <!-- Compose 项目图标 -->
        <DynamicIcon v-if="!isStandalone" class="type-icon" name="folder" :size="16" />
        <!-- 独立容器图标 -->
        <DynamicIcon v-else class="type-icon" name="container" :size="16" />
        <span class="project-title-copy">
          <h3 class="project-name" :title="project.name">{{ project.name }}</h3>
          <InlineRemarkInput v-if="!isRemoteEnvironment" :value="project.remark || ''" :label="`${project.name} 备注`" :save="value => saveRemark(project, value)" />
          <small v-else-if="project.remark" class="project-remark" :title="project.remark">{{ project.remark }}</small>
        </span>
      </div>
      <span v-if="project.isSelf" class="self-badge">达呗</span>
    </div>

    <!-- 状态行 -->
    <div class="status-row">
      <StatusBadge :status="status" :label="statusLabel" :class="status" :show-dot="false" />
      <span v-if="project.updateAvailable && !project.isSelf && !isStandalone" class="update-badge" data-resource-badge="update">
        <DynamicIcon name="cloud-download" :size="14" />
        更新{{ project.updateCount > 0 ? ` ${project.updateCount}` : '' }}
      </span>
      <span
        v-if="project.gitSource && !isStandalone"
        class="git-badge"
        data-resource-badge="git"
        :title="`${project.gitSource.repoUrl}${project.gitSource.branch ? ` # ${project.gitSource.branch}` : ''}${project.gitSource.commitHash ? ` @ ${project.gitSource.commitHash.slice(0, 8)}` : ''}`"
      >
        Git
      </span>
      <span class="type-tag" :class="isStandalone ? 'standalone' : 'compose'" :data-resource-badge="isStandalone ? 'standalone' : undefined">{{ typeLabel }}</span>
      <span class="stats-text">{{ runningCount }}/{{ totalCount }} 运行</span>
    </div>

    <!-- 信息列表 -->
    <div class="compose-info">
      <div class="info-row">
        <span class="info-label">{{ isStandalone ? '镜像' : '路径' }}</span>
        <span class="info-value" :title="isStandalone ? containerImage : project.path">{{ isStandalone ? shortImage : shortPath }}</span>
      </div>
      <div class="info-row">
        <span class="info-label">资源</span>
        <span class="info-value">{{ resourceText }}</span>
      </div>
    </div>

    <!-- 操作按钮 -->
    <ResourceRowActions v-if="!project.isSelf && showActions" variant="card" class="card-actions" :class="{ 'is-processing': processing }">
      <button 
        v-if="canLifecycle && status === 'running'"
        v-ripple
        class="action-btn stop"
        data-resource-action="stop"
        title="停止"
        :disabled="processing"
        @click.stop="$emit('stop', project)"
      >
        <span v-if="isActionProcessing('stop')" class="btn-spinner"></span>
        <DynamicIcon v-else name="stop" :size="14" />
      </button>
      <button 
        v-if="canLifecycle && status !== 'running'"
        v-ripple
        class="action-btn success"
        data-resource-action="start"
        title="启动"
        :disabled="processing"
        @click.stop="$emit('start', project)"
      >
        <span v-if="isActionProcessing('start')" class="btn-spinner"></span>
        <DynamicIcon v-else name="play" :size="14" />
      </button>
      <button v-if="canLifecycle" v-ripple class="action-btn warning" data-resource-action="restart" title="重启" :disabled="processing" @click.stop="$emit('restart', project)">
        <span v-if="isActionProcessing('restart')" class="btn-spinner"></span>
        <DynamicIcon v-else name="restart" :size="14" />
      </button>
      <!-- 更新按钮 - 只在有可更新时显示 -->
      <button 
        v-if="!isRemoteEnvironment && !isStandalone && project.updateAvailable"
        v-ripple
        class="action-btn update" 
        data-resource-action="update"
        title="更新镜像"
        :disabled="processing"
        @click.stop="$emit('update', project)"
      >
        <span v-if="isActionProcessing('update')" class="btn-spinner"></span>
        <DynamicIcon v-else name="cloud-download" :size="14" />
      </button>
      <button
        v-if="!isRemoteEnvironment && !isStandalone && project.gitSource"
        v-ripple
        class="action-btn git-sync"
        data-resource-action="git"
        title="同步 Git 仓库（不自动部署）"
        :disabled="processing"
        @click.stop="$emit('sync-git', project)"
      >
        <span v-if="isActionProcessing('git-sync')" class="btn-spinner"></span>
        <DynamicIcon v-else name="git-branch" :size="14" />
      </button>
      <button v-if="canLogs" v-ripple class="action-btn info" data-resource-action="logs" :title="isStandalone ? '容器日志' : '项目日志'" :disabled="processing" @click.stop="$emit('logs', project)">
        <DynamicIcon name="logs" :size="14" />
      </button>
      <!-- 编辑按钮只对 Compose 项目显示 -->
      <button v-if="!isRemoteEnvironment && !isStandalone" v-ripple class="action-btn info" data-resource-action="edit" title="编辑" :disabled="processing" @click.stop="$emit('edit', project)">
        <span v-if="isActionProcessing('edit')" class="btn-spinner"></span>
        <DynamicIcon v-else name="edit" :size="14" />
      </button>
      <!-- 终端按钮只对独立容器显示 -->
      <button v-if="!isRemoteEnvironment && isStandalone" class="action-btn info" data-resource-action="edit" title="迁移为 Compose" :disabled="processing" @click.stop="$emit('migrate', project)">
        <DynamicIcon name="compose" :size="14" />
      </button>
      <button v-if="!isRemoteEnvironment && isStandalone" v-ripple class="action-btn terminal" data-resource-action="terminal" title="终端" :disabled="processing" @click.stop="$emit('terminal', project)">
        <span v-if="isActionProcessing('terminal')" class="btn-spinner"></span>
        <DynamicIcon v-else name="terminal" :size="14" />
      </button>
      <!-- 清除按钮只对 Compose 项目显示（保留文件，只清除容器） -->
      <button v-if="!isRemoteEnvironment && !isStandalone" v-ripple class="action-btn clear" data-resource-action="remove" title="清除容器（保留文件）" :disabled="processing" @click.stop="$emit('down', project)">
        <span v-if="isActionProcessing('down')" class="btn-spinner"></span>
        <DynamicIcon v-else name="eraser" :size="14" />
      </button>
      <!-- 销毁按钮只对 Compose 项目显示，独立容器显示删除 -->
      <button v-if="!isRemoteEnvironment && !isStandalone" v-ripple class="action-btn danger" data-resource-action="destroy-project" title="销毁" :disabled="processing" @click.stop="$emit('destroy', project)">
        <span v-if="isActionProcessing('destroy')" class="btn-spinner"></span>
        <DynamicIcon v-else name="destroy-project" :size="14" />
      </button>
      <button v-if="!isRemoteEnvironment && isStandalone" v-ripple class="action-btn danger" data-resource-action="remove" title="删除" :disabled="processing" @click.stop="$emit('remove', project)">
        <span v-if="isActionProcessing('remove')" class="btn-spinner"></span>
        <DynamicIcon v-else name="delete" :size="14" />
      </button>
      <template #menu>
        <button v-if="!isRemoteEnvironment" type="button" title="强制停止" data-resource-action="stop" :disabled="processing" @click.stop="$emit('force-stop', project)">
          <DynamicIcon name="zap" :size="14" />
        </button>
      </template>
    </ResourceRowActions>

    <!-- 自身项目提示 -->
    <div v-else class="self-message">
      当前运行项目，不可操作
    </div>

  </div>
</template>

<script setup>
import InlineRemarkInput from '@/components/resource-workbench/InlineRemarkInput.vue'
import StatusBadge from '../ui/StatusBadge.vue'
import { computed } from 'vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import ResourceRowActions from '@/components/resource-workbench/ResourceRowActions.vue'
import { formatBytesCompact } from '@/utils/format.js'
import { formatCPUPercent } from '@/utils/cpuDisplay.js'
import { composeProjectDisplayStatus, composeProjectStateLabel } from '@/utils/resourceStatus.js'
import { remoteCapabilityAllowed, useEnvironmentContext } from '@/composables/useEnvironmentContext.js'

const props = defineProps({
  saveRemark: { type: Function, default: () => false },
  project: {
    type: Object,
    required: true
  },
  selected: {
    type: Boolean,
    default: false
  },
  processingAction: {
    type: String,
    default: ''
  }
})

defineEmits(['click', 'start', 'stop', 'restart', 'edit', 'remark', 'view', 'logs', 'terminal', 'destroy', 'remove', 'down', 'update', 'sync-git', 'force-stop', 'migrate'])

const environmentContext = useEnvironmentContext()
const isRemoteEnvironment = computed(() => environmentContext.isRemoteEnvironment?.value === true)
const lifecycleCapability = computed(() => isStandalone.value ? 'container.manage' : 'compose.manage')
const logCapability = computed(() => isStandalone.value ? 'container.logs' : 'compose.logs')
const canLifecycle = computed(() => !isRemoteEnvironment.value || remoteCapabilityAllowed(environmentContext.environment?.value, lifecycleCapability.value))
const canLogs = computed(() => !isRemoteEnvironment.value || remoteCapabilityAllowed(environmentContext.environment?.value, logCapability.value))
const showActions = computed(() => canLifecycle.value || canLogs.value || !isRemoteEnvironment.value)

const processing = computed(() => Boolean(props.processingAction))

function isActionProcessing(action) {
  return props.processingAction === action
}

const status = computed(() => composeProjectDisplayStatus(props.project))

// 状态样式类
const statusClass = computed(() => {
  return `status-${status.value}`
})

// 状态标签
const statusLabel = computed(() => composeProjectStateLabel(props.project))

// 运行中的容器数
const runningCount = computed(() => {
  return props.project.containers?.filter(c => {
    const state = String(c.State || c.state || '').toLowerCase()
    return state === 'running'
  }).length || 0
})

// 总容器数
const totalCount = computed(() => {
  return props.project.containers?.length || 0
})

// 路径缩写
const shortPath = computed(() => {
  const path = props.project.path
  if (!path || path === '-') return '-'
  if (path.length > 30) {
    return '...' + path.slice(-27)
  }
  return path
})

// 是否为独立容器（非 Compose 项目）
const isStandalone = computed(() => {
  return props.project.type === 'container'
})

// 类型标签
const typeLabel = computed(() => {
  return isStandalone.value ? '独立容器' : 'Compose'
})

// 获取容器镜像名
const containerImage = computed(() => {
  const container = props.project.containers?.[0]
  return container?.Image || '-'
})

// 镜像名缩写
const shortImage = computed(() => {
  const image = containerImage.value
  if (!image || image === '-') return '-'
  // 去除 tag，只保留镜像名
  const nameWithoutTag = image.split(':')[0]
  if (nameWithoutTag.length > 25) {
    return '...' + nameWithoutTag.slice(-22)
  }
  return nameWithoutTag
})

const resourceText = computed(() => {
  const stats = props.project.ResourceStats
  if (!stats || status.value !== 'running') return '-'
  const memory = Number(stats.memory_usage || 0)
  return `CPU ${formatCPUPercent(stats)} · ${memory > 0 ? formatBytesCompact(memory) : 'MEM -'}`
})
</script>

<style scoped>
.compose-card {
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

.compose-card:hover {
  border-color: var(--border-default);
  transform: none;
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-hover-shadow);
}

.compose-card:active {
  transition-duration: 0.1s;
}

.compose-card.is-selected {
  border-color: var(--color-primary-500);
  box-shadow: inset 0 1px 0 var(--panel-highlight), 0 0 0 3px var(--ring-primary), var(--surface-shadow);
}

/* 头部 */
.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 6px;
}

.project-name {
  font-size: var(--text-body-size);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  flex: 1;
}

.project-title-copy {
  display: flex;
  flex: 1;
  min-width: 0;
  flex-direction: column;
  gap: 2px;
}

.project-remark {
  min-width: 0;
  overflow: hidden;
  color: var(--text-tertiary);
  font-size: var(--text-meta-size);
  font-weight: 400;
  line-height: 1.2;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.remark-edit-btn {
  width: 24px;
  height: 24px;
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 0;
  border-radius: 5px;
  color: var(--text-tertiary);
  background: transparent;
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.16s ease, color 0.16s ease, background-color 0.16s ease;
}

.compose-card:hover .remark-edit-btn,
.remark-edit-btn:focus-visible {
  opacity: 1;
}

.remark-edit-btn:hover {
  color: var(--status-primary-fg);
  background: var(--color-primary-100);
}

.self-badge {
  font-size: var(--text-meta-size);
  padding: 2px 6px;
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  border-radius: 4px;
  font-weight: 500;
  flex-shrink: 0;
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
  display: inline-block;
  padding: 3px 8px;
  border-radius: 6px;
  font-size: var(--text-meta-size);
  font-weight: 500;
  background: var(--status-info-bg);
  color: var(--status-info-fg);
}

.git-badge {
  display: inline-block;
  padding: 3px 7px;
  color: var(--text-secondary);
  background: var(--bg-tertiary);
  border-radius: 6px;
  font-size: var(--text-meta-size);
  font-weight: 500;
}

.stats-text {
  font-size: var(--text-meta-size);
  color: var(--text-tertiary);
  margin-left: auto;
}

/* 类型标签 */
.type-tag {
  display: inline-block;
  padding: 2px 6px;
  border-radius: 4px;
  font-size: var(--text-meta-size);
  font-weight: 500;
}

.type-tag.compose,
.type-tag.standalone {
  background: var(--bg-tertiary);
  color: var(--text-secondary);
}

/* 名称包装器 */
.name-wrapper {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: 1;
  min-width: 0;
}

.type-icon {
  flex-shrink: 0;
  color: var(--text-secondary);
}

/* 信息列表 */
.compose-info {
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
}

.info-value.mono {
  font-family: 'JetBrains Mono', monospace;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 140px;
}

.self-message {
  padding-top: 10px;
  padding-bottom: 2px;
  margin-top: auto;
  border-top: 1px solid var(--border-subtle);
  text-align: center;
  font-size: var(--text-meta-size);
  color: var(--status-warning-fg);
}

.btn-spinner {
  display: inline-block;
  width: 14px;
  height: 14px;
  border: 2px solid currentColor;
  border-right-color: transparent;
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

.card-actions.is-processing .action-btn {
  opacity: 0.85;
}
</style>
