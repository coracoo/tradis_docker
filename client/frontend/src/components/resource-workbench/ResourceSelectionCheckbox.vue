<template>
  <label class="resource-selection-check" @pointerdown.stop @click.stop>
    <input type="checkbox" :checked="checked" :disabled="disabled" :aria-label="label" @change="$emit('change', $event.target.checked)" />
  </label>
</template>

<script setup>
// Community shared: native checkbox for existing resource batch selections.
defineProps({ checked: Boolean, disabled: Boolean, label: { type: String, required: true } })
defineEmits(['change'])
</script>

<style scoped>
.resource-selection-check {
  position: absolute;
  top: 10px;
  right: 10px;
  z-index: 2;
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  border-radius: 6px;
  background: var(--bg-elevated);
  cursor: pointer;
}
.resource-selection-check input { width: 16px; height: 16px; margin: 0; accent-color: var(--action-primary-bg); cursor: pointer; }
.resource-selection-check:has(input:disabled) { opacity: 0.5; cursor: not-allowed; }
</style>
