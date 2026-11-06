<template>
  <div class="volume-card" :class="{ 'volume-card-inuse': isInUse, 'is-selected': selected }" @click="$emit('select')">
    <slot name="selection" />
    <!-- 名称 -->
    <div class="card-header">
      <h3 class="volume-name" :title="volume.Name">{{ volume.Name }}</h3>
    </div>

    <!-- 状态 -->
    <div class="status-row">
      <span class="status-badge" :class="isInUse ? 'in-use' : 'unused'">
        {{ isInUse ? '使用中' : '未使用' }}
      </span>
    </div>

    <!-- 信息列表 -->
    <div class="volume-info">
      <div class="info-row">
        <span class="info-label">驱动</span>
        <span class="info-value">{{ volume.Driver || 'local' }}</span>
      </div>
      <div class="info-row">
        <span class="info-label">容器</span>
        <span class="info-value" :class="{ 'has-containers': containerCount > 0 }">
          {{ containerCount }} 个
        </span>
      </div>
      <div class="info-row">
        <span class="info-label">挂载</span>
        <span class="info-value" :title="volume.Mountpoint">{{ shortMountpoint }}</span>
      </div>
    </div>

    <!-- 操作按钮 -->
    <ResourceRowActions variant="card" class="card-actions" data-remote-write>
      <button class="action-btn info" data-resource-action="browse" title="浏览文件" aria-label="浏览文件" @click.stop="$emit('browse')">
        <DynamicIcon name="folder-open" :size="14" />
      </button>
      <button 
        class="action-btn danger"
        data-resource-action="remove"
        :disabled="isInUse"
        :title="isInUse ? '使用中，无法删除' : '删除'"
        @click.stop="$emit('remove')"
      >
        <DynamicIcon name="delete" :size="14" />
      </button>
    </ResourceRowActions>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import ResourceRowActions from '@/components/resource-workbench/ResourceRowActions.vue'

const props = defineProps({
  volume: {
    type: Object,
    required: true
  },
  selected: {
    type: Boolean,
    default: false
  }
})

defineEmits(['select', 'browse', 'remove'])

// 容器数量
const containerCount = computed(() => {
  if (!props.volume.Containers) return 0
  return Object.keys(props.volume.Containers).length
})

// 是否在使用中
const isInUse = computed(() => {
  return containerCount.value > 0
})

// 短挂载点
const shortMountpoint = computed(() => {
  const path = props.volume.Mountpoint || ''
  if (path.length > 30) {
    return '...' + path.slice(-27)
  }
  return path || '-'
})
</script>

<style scoped>
.volume-card {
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

.volume-card:hover {
  border-color: var(--border-default);
  transform: none;
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-hover-shadow);
}

.volume-card:active {
  transition-duration: 0.1s;
}

/* 使用状态由标签表达，保留统一的卡片表面。 */
.volume-card-inuse {
  background: var(--bg-elevated);
}

.volume-card-inuse:hover {
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-hover-shadow);
}

/* 头部 */
.card-header {
  margin-bottom: 6px;
}

.volume-name {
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

.status-badge.in-use {
  background: var(--status-success-bg);
  color: var(--status-success-fg);
}

.status-badge.unused {
  background: var(--bg-tertiary);
  color: var(--text-tertiary);
}

/* 信息列表 */
.volume-info {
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

.info-value.has-containers {
  color: var(--status-success-fg);
  font-weight: 500;
}

</style>
