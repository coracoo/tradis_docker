<template>
  <input
    v-bind="$attrs"
    class="secret-input"
    :class="{ 'is-masked': masked }"
    :type="type === 'password' ? 'text' : type"
    :value="modelValue === undefined ? $attrs.value : modelValue"
    autocomplete="off"
    autocapitalize="off"
    :spellcheck="false"
    data-lpignore="true"
    data-1p-ignore
    data-bwignore="true"
    @input="$emit('update:modelValue', $event.target.value)"
    @copy="protectClipboard"
    @cut="protectClipboard"
  />
</template>

<script setup>
// Public UI: service credentials are masked text, independent of account login.
import { computed } from 'vue'
defineOptions({ inheritAttrs: false })
const props = defineProps({ modelValue: { type: [String, Number], default: undefined }, type: { type: String, default: 'password' } })
defineEmits(['update:modelValue'])
const masked = computed(() => props.type === 'password')
function protectClipboard(event) { if (masked.value) event.preventDefault() }
</script>

<style scoped>
.is-masked { -webkit-text-security: disc; }
.is-masked::placeholder { -webkit-text-security: none; }
@supports not (-webkit-text-security: disc) {
  .is-masked { color: transparent; caret-color: var(--text-primary); }
  .is-masked::placeholder { color: var(--text-tertiary); }
}
</style>
