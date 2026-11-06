<template>
  <div v-if="user.isLoggedIn && store.hasActive" class="deploy-task-float" :class="{ 'is-dragging': dragging }" :style="positionStyle">
    <ActionButton ref="launcher" class="task-float-launcher" type="primary" icon="layers" :aria-label="`后台任务，${summary}`" title="后台任务 · 拖动可移动" :aria-expanded="expanded" aria-controls="global-task-list" @pointerdown="beginDrag" @click="toggleList" />
    <span class="task-float-count" aria-hidden="true">{{ store.activeList.length > 99 ? '99+' : store.activeList.length }}</span>
    <AnchoredMenu v-model:open="expanded" :anchor="launcherElement" :min-width="320" :max-width="400">
      <section class="task-float-popover" aria-label="后台任务">
        <header class="task-float-header">
          <div class="task-float-summary"><strong>后台任务</strong><span>{{ summary }}</span></div>
          <ActionButton v-if="store.finishedCount" size="sm" type="ghost" icon="check-check" title="清除已结束任务" aria-label="清除已结束任务" @click="store.clearFinished()" />
        </header>
        <ul id="global-task-list" class="task-float-list">
          <li v-for="task in store.activeList" :key="task.key" class="task-float-item">
            <button class="task-float-open" type="button" :aria-label="`查看${task.name || '后台任务'}${taskActionLabel(task.action)}详情`" @click="openTask(task)">
              <TaskProgressPanel :title="task.name || '后台任务'" :status="task.status" :action="task.action" :phase="taskPhaseLabel(task)" compact />
              <DynamicIcon class="task-float-chevron" name="chevron-right" :size="16" aria-hidden="true" />
            </button>
            <ActionButton v-if="taskIsTerminal(task.status)" class="task-float-dismiss" size="sm" type="ghost" icon="x" :aria-label="`清除任务 ${task.name || '后台任务'}`" title="清除此任务" @click="store.dismiss(task.taskId, task.environmentId)" />
          </li>
        </ul>
      </section>
    </AnchoredMenu>
  </div>
  <BackgroundTaskDetails v-if="user.isLoggedIn && selectedTask" :task="selectedTask" @close="selectedTask = null" />
</template>

<script setup>
// Public / Community shared: display only; edition adapter opens existing details.
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import ActionButton from '@/components/ui/ActionButton.vue'
import AnchoredMenu from '@/components/ui/AnchoredMenu.vue'
import DynamicIcon from '@/components/ui/DynamicIcon.vue'
import { BackgroundTaskDetails } from '@edition/compose-feature-dialogs'
import { useUserStore } from '@/stores/user.js'
import { useDeployTasksStore } from '@/stores/deployTasks.js'
import TaskProgressPanel from './TaskProgressPanel.vue'
import { taskActionLabel, taskIsTerminal, taskPhaseLabel } from './taskProgress.js'

const POSITION_KEY = 'tradis_background_tasks_position'
const store = useDeployTasksStore()
const user = useUserStore()
const expanded = ref(false)
const launcher = ref(null)
const launcherElement = computed(() => launcher.value?.$el || null)
const selectedTask = shallowRef(null)
const position = ref(null)
const dragging = ref(false)
let pointer = null
let ignoreClick = false
const positionStyle = computed(() => position.value ? { left: `${position.value.x}px`, top: `${position.value.y}px`, right: 'auto', bottom: 'auto' } : null)
const summary = computed(() => store.runningCount ? `${store.runningCount} 项进行中` : `${store.finishedCount} 项已结束`)

function clampPosition(x, y) {
  const size = launcherElement.value?.offsetWidth || 40
  const gap = 12
  return { x: Math.max(gap, Math.min(x, window.innerWidth - size - gap)), y: Math.max(gap, Math.min(y, window.innerHeight - size - gap)) }
}
function persistPosition() { try { localStorage.setItem(POSITION_KEY, JSON.stringify(position.value)) } catch { /* Moving still works without browser storage. */ } }
function resizePosition() { if (position.value) position.value = clampPosition(position.value.x, position.value.y) }
function beginDrag(event) {
  if (event.button !== 0 || event.isPrimary === false || pointer || !launcherElement.value) return
  const rect = launcherElement.value.getBoundingClientRect()
  pointer = { id: event.pointerId, startX: event.clientX, startY: event.clientY, x: rect.left, y: rect.top }
  ignoreClick = false
  launcherElement.value.setPointerCapture?.(event.pointerId)
  launcherElement.value.addEventListener('pointermove', moveDrag)
  launcherElement.value.addEventListener('pointerup', finishDrag)
  launcherElement.value.addEventListener('pointercancel', cancelDrag)
}
function moveDrag(event) {
  if (!pointer || event.pointerId !== pointer.id) return
  const dx = event.clientX - pointer.startX, dy = event.clientY - pointer.startY
  if (!dragging.value && Math.hypot(dx, dy) < 5) return
  dragging.value = true; ignoreClick = true; expanded.value = false
  position.value = clampPosition(pointer.x + dx, pointer.y + dy)
}
function endDrag() {
  const element = launcherElement.value
  element?.removeEventListener('pointermove', moveDrag)
  element?.removeEventListener('pointerup', finishDrag)
  element?.removeEventListener('pointercancel', cancelDrag)
  if (pointer && element?.hasPointerCapture?.(pointer.id)) element.releasePointerCapture(pointer.id)
  pointer = null; dragging.value = false
}
function finishDrag() { if (dragging.value) persistPosition(); endDrag() }
function cancelDrag() { ignoreClick = false; endDrag() }
function toggleList() { if (ignoreClick) { ignoreClick = false; return }; expanded.value = !expanded.value }
function openTask(task) { selectedTask.value = { ...task }; expanded.value = false }
watch(() => user.token, (token, previous) => {
  if (previous && token !== previous) { store.reset(); selectedTask.value = null; expanded.value = false }
  if (token) store.start()
  else store.stop()
}, { immediate: true })
onMounted(() => {
  try {
    const saved = JSON.parse(localStorage.getItem(POSITION_KEY) || 'null')
    if (saved && Number.isFinite(saved.x) && Number.isFinite(saved.y)) position.value = clampPosition(saved.x, saved.y)
  } catch { /* Ignore invalid saved coordinates. */ }
  window.addEventListener('resize', resizePosition)
})
onBeforeUnmount(() => { store.stop(); endDrag(); window.removeEventListener('resize', resizePosition) })
</script>

<style scoped>
.deploy-task-float { position: fixed; right: 20px; bottom: max(20px, env(safe-area-inset-bottom)); z-index: 1200; width: var(--control-height, 40px); height: var(--control-height, 40px); }
.task-float-launcher { width: 100%; height: 100%; min-width: 0; padding: 0; aspect-ratio: 1; touch-action: none; cursor: grab; box-shadow: var(--shadow-md); }
.is-dragging .task-float-launcher { cursor: grabbing; }
.task-float-count { pointer-events: none; position: absolute; right: -5px; top: -5px; min-width: 18px; height: 18px; padding: 0 4px; display: grid; place-items: center; border: 2px solid var(--bg-elevated); border-radius: var(--radius-full); color: var(--status-primary-fg); background: var(--action-soft-bg); font-size: 10px; font-weight: 600; line-height: 1; }
.task-float-popover { width: min(380px, calc(100vw - 32px)); color: var(--text-primary); }
.task-float-header { display: flex; align-items: center; justify-content: space-between; gap: var(--spacing-3); padding: var(--spacing-3) var(--spacing-4); border-bottom: 1px solid var(--border-subtle); }
.task-float-summary { display: flex; align-items: baseline; gap: var(--spacing-2); font-size: var(--text-body-size); }
.task-float-summary > span { font-size: var(--text-meta-size); color: var(--text-secondary); }
.task-float-list { display: grid; gap: var(--spacing-2); padding: var(--spacing-2); margin: 0; list-style: none; overflow-y: auto; max-height: min(52vh, 460px); }
.task-float-item { display: flex; align-items: center; min-width: 0; border: 1px solid var(--border-subtle); border-radius: var(--control-radius); background: var(--bg-secondary); }
.task-float-open { display: flex; align-items: center; flex: 1; min-width: 0; padding: 0; border: 0; color: inherit; background: transparent; text-align: left; cursor: pointer; border-radius: inherit; }
.task-float-open:hover { background: var(--bg-hover); }
.task-float-open:focus-visible { outline: 2px solid var(--color-primary-500); outline-offset: -2px; }
.task-float-open :deep(.task-progress-panel) { flex: 1; min-width: 0; }
.task-float-chevron { flex: none; margin-right: var(--spacing-2); color: var(--text-tertiary); }
.task-float-dismiss { flex: none; margin-right: var(--spacing-2); }
</style>
