<template>
  <div 
    class="form-field" 
    :class="{ 'is-error': hasError, 'is-required': required, 'has-value': hasValue, 'is-focused': isFocused }"
    role="group"
    :aria-required="required"
    :aria-invalid="hasError"
  >
    <label
      v-if="label"
      class="field-label"
      :id="labelId"
      :for="controlId"
      @click="handleLabelClick"
    >
      {{ label }}
      <span v-if="required" class="required-mark" aria-hidden="true">*</span>
    </label>
    <div ref="fieldWrapper" class="field-wrapper" @click="handleWrapperClick">
      <slot />
    </div>
    <div v-if="hasError" :id="errorId" class="field-error motion-field-error" role="alert" aria-live="assertive">
      <DynamicIcon name="error" :size="14" aria-hidden="true" />
      {{ errorMessage }}
    </div>
    <div v-else-if="hint" class="field-hint" :id="hintId">
      {{ hint }}
    </div>
  </div>
</template>

<script setup>
import { ref, computed, onBeforeUnmount, onMounted, useId, watch } from 'vue'
import DynamicIcon from '../ui/DynamicIcon.vue'

const props = defineProps({
  label: {
    type: String,
    default: ''
  },
  required: {
    type: Boolean,
    default: false
  },
  errorMessage: {
    type: String,
    default: ''
  },
  hint: {
    type: String,
    default: ''
  },
  // P2: 是否启用浮动 label 效果
  floating: {
    type: Boolean,
    default: false
  }
})

const hasError = computed(() => !!props.errorMessage)
const fieldWrapper = ref(null)
const isFocused = ref(false)
const hasValue = ref(false)
const generatedId = `tradis-field-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`
const controlId = ref(generatedId)
const labelId = `${generatedId}-label`
const hintId = `${generatedId}-hint`
const errorId = `${generatedId}-error`

function fieldControl() {
  return fieldWrapper.value?.querySelector('input, select, textarea') || null
}

function checkValue() {
  const input = fieldControl()
  if (input) {
    hasValue.value = input.value !== ''
  }
}

function handleWrapperClick() {
  fieldControl()?.focus()
}

function handleLabelClick() {
  fieldControl()?.focus()
}

function handleFocus() {
  isFocused.value = true
}

function handleBlur() {
  isFocused.value = false
  checkValue()
}

function syncControlAccessibility() {
  const input = fieldControl()
  if (!input) return
  if (props.label && !input.hasAttribute('aria-label') && (!input.hasAttribute('aria-labelledby') || input.getAttribute('aria-labelledby') === labelId)) input.setAttribute('aria-labelledby', labelId)
  else if (input.getAttribute('aria-labelledby') === labelId) input.removeAttribute('aria-labelledby')
  input.setAttribute('aria-required', String(props.required))
  input.setAttribute('aria-invalid', String(hasError.value))
  const described = (input.getAttribute('aria-describedby') || '').split(/\s+/).filter(id => id && id !== hintId && id !== errorId)
  if (hasError.value) described.push(errorId)
  else if (props.hint) described.push(hintId)
  if (described.length) input.setAttribute('aria-describedby', described.join(' '))
  else input.removeAttribute('aria-describedby')
}

watch(() => [props.label, props.required, props.hint, props.errorMessage], syncControlAccessibility, { flush: 'post' })

onMounted(() => {
  const input = fieldControl()
  if (input) {
    if (input.id) {
      controlId.value = input.id
    } else {
      input.id = controlId.value
    }
    syncControlAccessibility()
    input.addEventListener('focus', handleFocus)
    input.addEventListener('blur', handleBlur)
    // Vue commits select models on change. Updating the field on input can
    // rerender the slot before that commit and restore the previous selection.
    input.addEventListener(input.tagName === 'SELECT' ? 'change' : 'input', checkValue)
    checkValue()
  }
})

onBeforeUnmount(() => {
  const input = fieldControl()
  input?.removeEventListener('focus', handleFocus)
  input?.removeEventListener('blur', handleBlur)
  input?.removeEventListener(input.tagName === 'SELECT' ? 'change' : 'input', checkValue)
})
</script>

<style scoped>
.form-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.field-label {
  font-size: 0.875rem;
  font-weight: 500;
  color: var(--text-primary);
  /* P2: Label 过渡动画 */
  transition: all var(--motion-duration-quick) var(--motion-ease-out);
}

/* P2: 聚焦时的 label 效果 */
.form-field.is-focused .field-label {
  color: var(--text-primary);
}

.form-field.is-error .field-label {
  color: var(--status-danger-fg);
}

.required-mark {
  color: var(--status-danger-fg);
  margin-left: 4px;
}

.field-wrapper {
  position: relative;
}

.field-wrapper :deep(.form-input),
.field-wrapper :deep(.form-select) {
  box-sizing: border-box;
  width: 100%;
  min-height: var(--control-height);
  padding: 8px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: var(--control-radius);
  background: var(--bg-elevated);
  color: var(--text-primary);
  font: inherit;
  font-size: var(--text-body-size);
}

.field-wrapper :deep(input:not([type='checkbox']):not([type='radio']):not([type='file'])),
.field-wrapper :deep(select),
.field-wrapper :deep(textarea) {
  background-color: var(--bg-elevated);
  border-radius: var(--control-radius);
  font-family: inherit;
  font-size: var(--text-body-size);
  color: var(--text-primary);
}

.field-wrapper :deep(input:not([type='checkbox']):not([type='radio']):not([type='file'])),
.field-wrapper :deep(select) {
  min-height: var(--control-height);
}

.field-wrapper :deep(input):focus-visible,
.field-wrapper :deep(select):focus-visible,
.field-wrapper :deep(textarea):focus-visible {
  outline: 2px solid var(--focus-ring);
  outline-offset: 2px;
}

.field-error {
  display: flex;
  align-items: center;
  gap: 4px;
  font-size: 0.75rem;
  color: var(--status-danger-fg);
  /* 错误提示进入动画由全局 .motion-field-error 承担 */
}

.field-hint {
  font-size: 0.75rem;
  color: var(--text-tertiary);
}

.form-field.is-error .field-wrapper :deep(input),
.form-field.is-error .field-wrapper :deep(select),
.form-field.is-error .field-wrapper :deep(textarea) {
  border-color: var(--color-danger-500);
}

.form-field.is-error .field-wrapper :deep(input):focus,
.form-field.is-error .field-wrapper :deep(select):focus,
.form-field.is-error .field-wrapper :deep(textarea):focus {
  box-shadow: 0 0 0 3px var(--color-danger-ring);
}
</style>
