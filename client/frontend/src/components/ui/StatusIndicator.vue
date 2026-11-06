<template>
  <span
    class="status-indicator"
    :class="`status-indicator--${resolvedTone}`"
    :style="{ '--indicator-color': `var(--status-${resolvedTone}-indicator)` }"
    :role="label ? 'img' : undefined"
    :aria-label="label || undefined"
    :aria-hidden="label ? undefined : 'true'"
  />
</template>

<script setup>
// Public, Community-shared: canonical 6px status light; labels are for standalone use.
import { computed } from 'vue'
import { statusTone } from '@/utils/statusTone.js'

const props = defineProps({
  status: { type: String, default: 'unknown' },
  tone: { type: String, default: '', validator: value => !value || ['success', 'info', 'warning', 'danger', 'neutral'].includes(value) },
  label: { type: String, default: '' }
})

const resolvedTone = computed(() => props.tone || statusTone(props.status))
</script>

<style scoped>
.status-indicator {
  display: inline-block;
  width: 6px;
  height: 6px;
  flex: 0 0 6px;
  border-radius: 50%;
  background-color: var(--indicator-color);
}
</style>
