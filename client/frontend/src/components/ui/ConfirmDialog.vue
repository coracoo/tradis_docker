<template>
  <Modal
    :visible="visible"
    width="400px"
    :aria-label="title"
    :show-close="false"
    :close-on-overlay="false"
    @close="handleCancel"
  >
    <div class="confirm-header">
      <div class="confirm-icon" :class="`icon-${type}`">
        <DynamicIcon :name="iconName" :size="24" />
      </div>
      <h3 class="confirm-title">{{ title }}</h3>
      <p class="confirm-message">{{ message }}</p>
    </div>
    <template #footer>
      <div class="confirm-footer">
        <ActionButton @click="handleCancel">
          {{ cancelText }}
        </ActionButton>
        <ActionButton :type="type === 'danger' ? 'danger' : 'primary'" :variant="type === 'danger' ? 'solid' : 'soft'" @click="handleConfirm">
          {{ confirmText }}
        </ActionButton>
      </div>
    </template>
  </Modal>
</template>

<script setup>
import { computed } from 'vue'
import DynamicIcon from './DynamicIcon.vue'
import Modal from '../feedback/Modal.vue'
import ActionButton from './ActionButton.vue'

const props = defineProps({
  visible: {
    type: Boolean,
    default: false
  },
  type: {
    type: String,
    default: 'warning',
    validator: (v) => ['info', 'success', 'warning', 'danger'].includes(v)
  },
  title: {
    type: String,
    default: '确认'
  },
  message: {
    type: String,
    default: '确定执行此操作？'
  },
  confirmText: {
    type: String,
    default: '确定'
  },
  cancelText: {
    type: String,
    default: '取消'
  }
})

const emit = defineEmits(['confirm', 'cancel'])

const iconMap = {
  info: 'info',
  success: 'success',
  warning: 'warning',
  danger: 'error'
}

const iconName = computed(() => iconMap[props.type])

function handleConfirm() {
  emit('confirm')
}

function handleCancel() {
  emit('cancel')
}
</script>

<style scoped>
.confirm-header {
  padding: 8px 0 0;
  text-align: center;
}

.confirm-icon {
  width: 56px;
  height: 56px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  margin: 0 auto 16px;
}

.icon-info {
  background: var(--color-info-100);
  color: var(--status-info-fg);
}

.icon-success {
  background: var(--color-success-100);
  color: var(--status-success-fg);
}

.icon-warning {
  background: var(--color-warning-100);
  color: var(--status-warning-fg);
}

.icon-danger {
  background: var(--color-danger-100);
  color: var(--status-danger-fg);
}

.confirm-title {
  font-size: var(--text-dialog-size);
  font-weight: 600;
  color: var(--text-primary);
  margin: 0 0 8px;
}

.confirm-message {
  font-size: var(--text-body-size);
  color: var(--text-secondary);
  margin: 0;
  line-height: 1.5;
}

.confirm-footer {
  display: flex;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 12px;
  width: 100%;
}

</style>
