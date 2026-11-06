<template>
  <UpdateDialog :visible="true" :project-name="task.name" :existing-task-id="task.taskId" :task-environment-id="task.environmentId || 'local'" :task-title="`${task.name || '后台任务'} · ${taskActionLabel(task.action)}详情`" @update:visible="value => { if (!value) emit('close') }" />
</template>

<script setup>
// Public / Community shared: resume the original Compose task log dialog.
import UpdateDialog from '@/views/Compose/components/UpdateDialog.vue'
import { taskActionLabel } from './taskProgress.js'
defineProps({ task: { type: Object, required: true } })
const emit = defineEmits(['close'])
</script>
