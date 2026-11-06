<template>
  <Teleport to="body">
    <div v-if="visible" class="resource-selection-marquee" :style="$attrs.style" aria-hidden="true" />
  </Teleport>
</template>

<script setup>
// Community shared: visual overlay, without resource actions.
defineOptions({ inheritAttrs: false })
defineProps({ visible: Boolean })
</script>

<style scoped>
.resource-selection-marquee {
  position: fixed;
  pointer-events: none;
  z-index: 110;
  border: 1px solid var(--focus-ring);
  background: var(--color-primary-500-15);
}
</style>
