<template>
  <div 
    class="image-card"
    :class="{ 
      'is-selected': selected, 
      'is-hovered': hovered,
      'no-repo': !displayName || displayName === '<none>' || displayName === '未命名镜像',
      'has-update': image.hasUpdate
    }"
    @click="$emit('click', image)"
    @mouseenter="hovered = true"
    @mouseleave="hovered = false"
  >
    <slot name="selection" />
    <!-- 镜像名称 -->
    <div class="card-header">
      <h3 class="image-name" :title="displayName">{{ displayName }}</h3>
    </div>

    <!-- 状态和标签 -->
    <div class="status-row">
      <span class="status-badge" :class="statusInfo.class">
        {{ statusInfo.label }}
      </span>
      <span v-if="image.hasUpdate" class="update-badge" data-resource-badge="update"><DynamicIcon name="cloud-download" :size="14" />更新</span>
      <span class="tag-separator">|</span>
      <div class="image-tag-wrapper" data-fading-scroll-ignore>
        <span v-for="tag in imageTags" :key="tag" class="image-tag-inline" data-resource-badge="image-tag">{{ tag }}</span>
      </div>
    </div>

    <!-- 镜像信息 -->
    <div class="image-info">
      <div class="info-row">
        <span class="info-label">ID</span>
        <span class="info-value">{{ shortId }}</span>
      </div>
      <div class="info-row">
        <span class="info-label">大小</span>
        <span class="info-value">{{ formattedSize }}</span>
      </div>
      <div class="info-row">
        <span class="info-label">创建</span>
        <span class="info-value">{{ formattedDate }}</span>
      </div>
    </div>

    <!-- 操作按钮 -->
    <ResourceRowActions variant="card" class="card-actions" data-remote-write>
      <button 
        class="action-btn"
        :class="{ 'is-running': isInUse }"
        title="运行"
        data-resource-action="start"
        @click.stop="$emit('run', image)"
      >
        <DynamicIcon name="play" :size="14" />
      </button>
      <button 
        v-if="image.hasUpdate"
        class="action-btn update"
        title="更新"
        data-resource-action="update"
        @click.stop="$emit('update', image)"
      >
        <DynamicIcon name="cloud-download" :size="14" />
      </button>
      <button 
        class="action-btn"
        title="导出"
        data-resource-action="export"
        @click.stop="$emit('export', image)"
      >
        <DynamicIcon name="download" :size="14" />
      </button>
      <button 
        class="action-btn"
        title="修改标签"
        data-resource-action="tag"
        @click.stop="$emit('tag', image)"
      >
        <DynamicIcon name="tag" :size="14" />
      </button>
      <button 
        class="action-btn danger"
        :disabled="isInUse"
        title="删除"
        data-resource-action="remove"
        @click.stop="$emit('remove', image)"
      >
        <DynamicIcon name="delete" :size="14" />
      </button>
    </ResourceRowActions>
  </div>
</template>

<script setup>
import { formatResourceTime } from '@/components/resource-workbench/resourcePresentation.js'
import { computed, ref } from 'vue'
import { formatBytes } from '@/utils/format.js'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import ResourceRowActions from '@/components/resource-workbench/ResourceRowActions.vue'

const props = defineProps({
  image: {
    type: Object,
    required: true
  },
  selected: {
    type: Boolean,
    default: false
  },
  inUseIds: {
    type: Set,
    default: () => new Set()
  }
})

defineEmits(['click', 'run', 'export', 'tag', 'remove', 'update'])

const hovered = ref(false)

function parseImageRef(ref) {
  const value = String(ref || '')
  const lastSlash = value.lastIndexOf('/')
  const lastColon = value.lastIndexOf(':')
  if (lastColon > lastSlash) {
    return {
      name: value.slice(0, lastColon) || '<none>',
      tag: value.slice(lastColon + 1) || 'latest'
    }
  }
  return {
    name: value || '<none>',
    tag: 'latest'
  }
}

// 显示名称
const displayName = computed(() => {
  if (props.image.RepoTags && props.image.RepoTags.length > 0) {
    return parseImageRef(props.image.RepoTags[0]).name
  }
  return '<none>'
})

const imageTags = computed(() => {
  const tags = props.image.RepoTags || []
  return tags.length ? [...new Set(tags.map(tag => parseImageRef(tag).tag))] : ['latest']
})

// 简化 ID
const shortId = computed(() => {
  const id = props.image.Id
  if (!id) return '-'
  return id.replace('sha256:', '').slice(0, 12)
})

// 格式化大小
const formattedSize = computed(() => {
  return props.image.Size >= 0 ? formatBytes(props.image.Size) : '未知'
})

// 格式化日期
const formattedDate = computed(() => formatResourceTime(props.image.Created))

// 是否在使用中
const isInUse = computed(() => {
  return props.inUseIds.has(props.image.Id)
})

// 状态信息
const statusInfo = computed(() => {
  if (isInUse.value) {
    return { 
      class: 'in-use', 
      label: '使用中'
    }
  }
  
  // 检查是否是悬空镜像（无标签或无命名）
  const hasValidTag = props.image.RepoTags && props.image.RepoTags.length > 0 && 
                      props.image.RepoTags[0] !== '<none>:<none>'
  if (!hasValidTag) {
    return { 
      class: 'dangling', 
      label: '未标记'
    }
  }
  
  return { 
    class: 'unused', 
    label: '未使用'
  }
})
</script>

<style scoped>
.image-card {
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

.image-card:hover {
  border-color: var(--border-default);
  transform: none;
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-hover-shadow);
}

.image-card:active {
  transition-duration: 0.1s;
}

.image-card.is-selected {
  border-color: var(--color-primary-500);
  box-shadow: inset 0 1px 0 var(--panel-highlight), 0 0 0 3px var(--ring-primary), var(--surface-shadow);
}

.image-card.no-repo {
  background: var(--bg-elevated);
  border-color: var(--border-subtle);
}

/* 有更新的镜像 - 主题色渐变 */
.image-card.has-update {
  background: var(--bg-elevated);
}

.image-card.has-update:hover {
  box-shadow: inset 0 1px 0 var(--panel-highlight), var(--surface-hover-shadow);
}

/* 头部 */
.card-header {
  margin-bottom: 6px;
}

.image-name {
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

.tag-separator {
  color: var(--border-medium);
  font-size: var(--text-meta-size);
  margin: 0 2px;
}

.image-tag-wrapper {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  min-width: 0;
  max-width: 100%;
  gap: 4px;
}

.image-tag-inline {
  font-size: var(--text-meta-size);
  color: var(--text-tertiary);
  font-family: 'JetBrains Mono', monospace;
  white-space: normal;
  overflow-wrap: anywhere;
  max-width: 100%;
  min-width: 0;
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

.status-badge.dangling {
  background: var(--status-warning-bg);
  color: var(--status-warning-fg);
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

/* 镜像信息 */
.image-info {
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
}

</style>
