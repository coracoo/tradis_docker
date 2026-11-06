<template>
  <button
    v-if="!following"
    type="button"
    class="log-follow-control"
    :class="{ 'has-updates': hasUpdates }"
    :aria-label="hasUpdates ? '有新日志，跳至最新' : '跳至最新日志'"
    @click="$emit('latest')"
  >
    <DynamicIcon name="arrow-down" :size="14" aria-hidden="true" />
    <span>最新</span>
    <span v-if="hasUpdates" class="log-follow-control__dot" aria-hidden="true"></span>
  </button>
</template>

<script setup>
// Public / Community shared; state and scrolling belong to each useLogFollow instance.
import DynamicIcon from './DynamicIcon.vue'

defineProps({
  following: { type: Boolean, default: true },
  hasUpdates: { type: Boolean, default: false }
})
defineEmits(['latest'])
</script>

<style scoped>
.log-follow-control {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  gap: 5px;
  min-height: var(--control-height-sm);
  padding: 4px 8px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--control-radius);
  background: var(--bg-elevated);
  color: var(--text-secondary);
  font-size: var(--text-meta-size);
  font-weight: 500;
  line-height: 1;
  cursor: pointer;
  transition: background var(--motion-duration-quick) var(--motion-ease-out), color var(--motion-duration-quick) var(--motion-ease-out);
}
.log-follow-control:hover { background: var(--bg-hover); color: var(--text-primary); }
.log-follow-control:focus-visible { outline: 2px solid var(--focus-ring); outline-offset: 2px; }
.log-follow-control__dot { width: 5px; height: 5px; border-radius: 50%; background: currentColor; }
@media (prefers-reduced-motion: reduce) { .log-follow-control { transition: none; } }
</style>
