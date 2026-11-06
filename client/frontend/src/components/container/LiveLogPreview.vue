<template>
  <section class="live-log-preview" :aria-label="title">
    <header class="live-log-header">
      <p class="section-label">{{ title }}</p>
      <div class="live-log-header-actions">
        <span v-if="source?.running" class="live-log-status" :class="`is-${connectionState}`">
          <StatusIndicator :status="indicatorStatus" />
          {{ connectionLabel }}
        </span>
        <button
          v-if="expandable && source?.id"
          type="button"
          class="live-log-expand"
          title="打开完整日志"
          @click="$emit('open')"
        >
          <DynamicIcon name="maximize" :size="13" />
        </button>
      </div>
    </header>

    <div v-if="emptyText" class="live-log-empty">{{ emptyText }}</div>
    <ol v-else class="live-log-list" aria-live="polite">
      <li
        v-for="line in logLines"
        :key="line.id"
        :class="`is-${line.tone}`"
        :title="lineTooltip(line)"
        tabindex="0"
        aria-keyshortcuts="Control+C Meta+C"
        @keydown="copyLogLine($event, line)"
      >
        <b class="live-log-source" :aria-label="line.service" :style="logPreviewSourceStyle(line.sourceIndex)">{{ line.sourceIndex + 1 }}</b>
        <code>{{ line.text }}</code>
      </li>
    </ol>
  </section>
</template>

<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { buildApiUrl } from '@/utils/request.js'
import { copyToClipboard } from '@/utils/helpers.js'
import { parseLogPreviewEntry, logPreviewSourceStyle } from '@/utils/logPresentation.js'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import StatusIndicator from '@/components/ui/StatusIndicator.vue'
import { useEnvironmentContext } from '@/composables/useEnvironmentContext.js'

const props = defineProps({
  source: {
    type: Object,
    default: null
  },
  title: {
    type: String,
    default: '实时日志'
  },
  tail: {
    type: Number,
    default: 20
  },
  maxLines: {
    type: Number,
    default: 80
  },
  expandable: {
    type: Boolean,
    default: false
  }
})

defineEmits(['open'])

const logLines = ref([])
const connectionState = ref('idle')
const streamMessage = ref('')
let eventSource = null
let sequence = 0
const sourceIndexes = new Map()
const { environmentId, isRemoteEnvironment } = useEnvironmentContext()

const streamSignature = computed(() => [
  props.source?.type || '',
  props.source?.id || '',
  props.source?.running ? '1' : '0',
  props.tail,
	environmentId.value
].join('|'))

// A transient stream error retries; a failed stream has exhausted recovery.
const indicatorStatus = computed(() => ({ live: 'connected', error: 'reconnecting', failed: 'failed', ended: 'stopped' }[connectionState.value] || 'connecting'))

const connectionLabel = computed(() => {
  if (connectionState.value === 'live') return '实时'
  if (connectionState.value === 'ended') return '已结束'
  if (connectionState.value === 'failed') return '连接失败'
  if (connectionState.value === 'error') return '重连中'
  return '连接中'
})

const emptyText = computed(() => {
  if (!props.source?.running) return '无'
  if (logLines.value.length > 0) return ''
  if (connectionState.value === 'ended') return streamMessage.value || '日志流已结束'
  if (connectionState.value === 'failed') return streamMessage.value || '日志连接失败'
  if (connectionState.value === 'error') return '日志连接中断，正在重试'
  if (connectionState.value === 'connecting') return '正在连接日志流'
  return '暂无日志'
})

function disconnect() {
  eventSource?.close()
  eventSource = null
}

function parseLogLine(raw) {
  const entry = parseLogPreviewEntry(raw, new Date())
  const sourceKey = entry.source || String(props.source?.label || props.source?.id || 'container')
  const sourceLabel = props.source?.sourceLabels?.[sourceKey]
  const service = sourceLabel?.label || sourceKey
  if (!sourceIndexes.has(sourceKey)) sourceIndexes.set(sourceKey, sourceIndexes.size)
  return {
    ...entry,
    service,
    isServiceGroup: Boolean(sourceLabel?.isService),
    sourceIndex: sourceIndexes.get(sourceKey)
  }
}

function prependLog(raw) {
  const parsed = parseLogLine(raw)
  if (!parsed.rawText) return
  sequence += 1
  logLines.value = [{ id: sequence, ...parsed }, ...logLines.value].slice(0, props.maxLines)
  connectionState.value = 'live'
}

function lineTooltip(line) {
  const source = line.isServiceGroup ? `服务：${line.source}\n对应容器：${line.service}` : `容器：${line.service}`
  return [source, `记录时间：${line.timestamp}`, line.text].join('\n')
}

async function copyLogLine(event, line) {
  if (!(event.ctrlKey || event.metaKey) || event.altKey || event.key.toLowerCase() !== 'c') return
  // Preserve native copying when the user has selected text anywhere on the page.
  if (window.getSelection()?.toString()) return
  event.preventDefault()
  const target = event.currentTarget
  await copyToClipboard(line.rawText)
  // The HTTP/LAN clipboard fallback temporarily focuses its textarea.
  if (document.activeElement === document.body && target?.isConnected) target.focus({ preventScroll: true })
}

function connect() {
  disconnect()
  logLines.value = []
  streamMessage.value = ''
  sequence = 0
  sourceIndexes.clear()

  const source = props.source
  if (!source?.running || !source.id || typeof EventSource === 'undefined') {
    connectionState.value = 'idle'
    return
  }

  const query = new URLSearchParams({ tail: String(props.tail) })
	if (isRemoteEnvironment.value) query.set('environmentId', environmentId.value)
  const id = encodeURIComponent(String(source.id))
  const path = source.type === 'container'
    ? `/containers/${id}/logs/events?${query.toString()}`
    : `/compose/${id}/logs?${query.toString()}`

  connectionState.value = 'connecting'
  eventSource = new EventSource(buildApiUrl(path))
  eventSource.onopen = () => {
    connectionState.value = 'live'
  }
  eventSource.onmessage = event => prependLog(event.data)
  eventSource.addEventListener('complete', event => {
    streamMessage.value = String(event.data || '日志流已结束')
    connectionState.value = 'ended'
    disconnect()
  })
  eventSource.addEventListener('stream-error', event => {
    streamMessage.value = String(event.data || '日志连接失败')
    connectionState.value = 'failed'
    disconnect()
  })
  eventSource.onerror = () => {
    connectionState.value = 'error'
  }
}

watch(streamSignature, connect, { immediate: true })
onBeforeUnmount(disconnect)
</script>

<style scoped>
.live-log-preview {
  display: flex;
  flex-direction: column;
  min-height: 156px;
  overflow: hidden;
}

.live-log-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex: 0 0 auto;
  position: sticky;
  top: 0;
  z-index: 1;
}

.live-log-header-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.live-log-expand {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  padding: 0;
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  color: var(--text-secondary);
  background: var(--bg-primary);
  cursor: pointer;
}

.live-log-expand:hover {
  border-color: var(--color-primary-300);
  color: var(--status-primary-fg);
  background: var(--color-primary-50);
}

.section-label {
  margin: 0;
  color: var(--text-secondary);
  font-size: var(--text-meta-size);
  font-weight: 800;
  letter-spacing: 0.04em;
  text-transform: uppercase;
}

.live-log-status {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--status-info-fg);
  font-size: var(--text-meta-size);
  font-weight: 500;
}

.live-log-status.is-live {
  color: var(--status-success-fg);
}

.live-log-status.is-error {
  color: var(--status-warning-fg);
}

.live-log-status.is-failed {
  color: var(--status-danger-fg);
}

.live-log-status.is-ended {
  color: var(--text-tertiary);
}

.live-log-empty {
  display: grid;
  place-items: center;
  flex: 1 1 auto;
  min-height: 108px;
  color: var(--text-tertiary);
  font-size: var(--text-meta-size);
}

.live-log-list {
  display: grid;
  align-content: start;
  gap: 2px;
  flex: 1 1 auto;
  min-height: 0;
  margin: 10px 0 0;
  padding: 0 2px 0 0;
  overflow-y: auto;
  list-style: none;
}

.live-log-list li {
  display: grid;
  grid-template-columns: 22px minmax(0, 1fr);
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 1px 0;
}

.live-log-list li:focus-visible {
  outline: 1px solid var(--border-strong);
  outline-offset: -1px;
}

.live-log-source {
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  box-sizing: border-box;
  border: 1px solid var(--border-subtle);
  border-radius: 4px;
  overflow: hidden;
  font-family: var(--font-mono, 'JetBrains Mono', ui-monospace, monospace);
  font-size: 12px;
  font-weight: 700;
  line-height: 1.45;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.live-log-list code {
  overflow: hidden;
  min-width: 0;
  color: var(--text-secondary);
  font-family: var(--font-mono, 'JetBrains Mono', ui-monospace, monospace);
  font-size: 12px;
  line-height: 1.45;
  text-overflow: ellipsis;
  white-space: pre;
}

.live-log-list li.is-error code {
  color: color-mix(in srgb, var(--text-primary) 72%, var(--color-danger-500));
}

.live-log-list li.is-warning code {
  color: color-mix(in srgb, var(--text-primary) 76%, var(--color-warning-500));
}

.live-log-list li.is-success code { color: var(--status-success-fg); }
.live-log-list li.is-info code { color: var(--status-info-fg); }
.live-log-list li.is-debug code { color: var(--text-tertiary); }
</style>
