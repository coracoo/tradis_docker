<template>
  <input
    v-model="draft"
    class="inline-remark-input"
    type="text"
    :maxlength="maxlength"
    :aria-label="label"
    :disabled="disabled || saving"
    placeholder="添加备注..."
    autocomplete="off"
    @click.stop
    @pointerdown.stop
    @keydown.stop
    @keydown.enter.prevent="$event.currentTarget.blur()"
    @keydown.esc.prevent="cancel($event)"
    @blur="commit"
  />
</template>

<script setup>
// Public / Community-shared: presentation and local remark editing only.
import { ref, watch } from 'vue'

const props = defineProps({
  value: { type: String, default: '' },
  label: { type: String, default: '备注' },
  disabled: Boolean,
  maxlength: { type: Number, default: 128 },
  save: { type: Function, required: true }
})
const draft = ref(props.value)
const saving = ref(false)
watch(() => props.value, (value, previous) => {
  // Refresh untouched fields while keeping a draft that the user is editing.
  if (draft.value === previous) draft.value = value
})

function cancel(event) {
  draft.value = props.value
  event.currentTarget.blur()
}

async function commit() {
  if (props.disabled || saving.value || draft.value === props.value) return
  saving.value = true
  try {
    const saved = await props.save(draft.value)
    if (saved !== false) draft.value = props.value
  } catch {
    // Keep the draft available for retry; the caller reports the API error.
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.inline-remark-input {
  width: 100%;
  min-width: 0;
  padding: 5px 7px;
  border: 1px solid transparent;
  border-radius: var(--radius-sm);
  background: transparent;
  color: var(--text-secondary);
  font: inherit;
  font-size: 12px;
  line-height: 1.5;
  text-overflow: ellipsis;
}
.inline-remark-input:hover { background: var(--bg-hover); border-color: var(--border-default); }
.inline-remark-input:focus { outline: none; background: var(--bg-primary); border-color: var(--color-primary); }
.inline-remark-input::placeholder { color: var(--text-tertiary); }
.inline-remark-input:disabled { cursor: default; opacity: 0.65; }
</style>
