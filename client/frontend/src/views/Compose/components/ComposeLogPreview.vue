<template>
  <LiveLogPreview
    :source="logSource"
    title="Compose 日志"
    :tail="tail"
    :max-lines="maxLines"
    :expandable="expandable"
    @open="$emit('open', project)"
  />
</template>

<script setup>
import { computed } from 'vue'
import LiveLogPreview from '@/components/container/LiveLogPreview.vue'
import { useEnvironmentContext } from '@/composables/useEnvironmentContext.js'

const props = defineProps({
  project: {
    type: Object,
    default: null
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
const { isRemoteEnvironment } = useEnvironmentContext()

function isRunning(container) {
  const state = String(container?.State || container?.state || '').toLowerCase()
  return state === 'running' || state === '运行中'
}

function containerLabel(container) {
  const dockerName = container?.Names?.[0]?.replace(/^\//, '')
  return dockerName || container?._name || container?.Name?.replace(/^\//, '') || container?.Service || container?.service || String(container?.Id || '').slice(0, 12) || 'container'
}

function sourceLabels(containers) {
  const labels = Object.create(null)
  for (const container of containers) {
    const name = containerLabel(container)
    const service = container?.Labels?.['com.docker.compose.service']
      || container?.Config?.Labels?.['com.docker.compose.service']
      || container?._service || container?.Service || container?.service
    const aliases = new Set([name, service, String(container?.Id || container?.id || '').slice(0, 12)])
    for (const alias of aliases) {
      if (!alias) continue
      labels[alias] = {
        label: labels[alias] ? `${labels[alias].label}、${name}` : name,
        isService: alias === service
      }
    }
  }
  return labels
}

const logSource = computed(() => {
  const containers = props.project?.containers || []
  const running = containers.some(isRunning)

  if (props.project?.type === 'container') {
    const container = containers[0]
    return {
      type: 'container',
      id: container?.Id || container?.id || '',
      label: containerLabel(container),
      running
    }
  }

	const displayName = String(props.project?.name || '').trim()
	const name = isRemoteEnvironment.value
		? String(props.project?.composeProjectName || displayName).trim()
		: displayName
  return {
    type: 'compose',
    id: name,
		label: displayName || name || 'compose',
    sourceLabels: sourceLabels(containers),
    running
  }
})
</script>
