// Public / Community shared. Track existing Compose tasks; this store does not
// submit deployments or grant access to remote/Agent capabilities.
import { computed, onScopeDispose, reactive } from 'vue'
import { defineStore } from 'pinia'
import compose from '@/api/compose.js'
import { taskFailureLabel, taskIsTerminal, taskStatusKind } from '@/components/tasks/taskProgress.js'

const POLL_INTERVAL_MS = 3000
const TERMINAL_KEEP_MS = 15000
const STORAGE_KEY = 'tradis_deploy_task_float'
const MAX_TASKS = 40

export const useDeployTasksStore = defineStore('deployTasks', () => {
  const tasks = reactive(new Map())
  let timer = null
  let controller = null
  let recoveryController = null
  let polling = false
  let enabled = false
  let recovered = false

  const activeList = computed(() => [...tasks.values()].sort((a, b) => a.savedAt - b.savedAt))
  const hasActive = computed(() => tasks.size > 0)
  const runningCount = computed(() => activeList.value.filter(task => !taskIsTerminal(task.status)).length)
  const finishedCount = computed(() => tasks.size - runningCount.value)
  const keyFor = (taskId, environmentId) => JSON.stringify([environmentId || 'local', taskId])

  function persist() {
    try {
      const snapshot = activeList.value.filter(task => taskStatusKind(task.status) !== 'success')
        .map(({ taskId, environmentId, name, action, migrationId, savedAt, status }) => ({ taskId, environmentId, name, action, migrationId, savedAt, status }))
      localStorage.setItem(STORAGE_KEY, JSON.stringify(snapshot))
    } catch { /* Progress remains available in memory when storage is blocked. */ }
  }

  function track({ taskId, environmentId = 'local', name = '', action = '', migrationId = '', status = 'running', savedAt } = {}) {
    taskId = String(taskId || '').slice(0, 256)
    environmentId = String(environmentId || 'local').slice(0, 256)
    if (!taskId) return
    const key = keyFor(taskId, environmentId)
    if (tasks.has(key)) {
      if (migrationId) { tasks.get(key).migrationId = String(migrationId).slice(0, 256); persist() }
      return
    }
    if (tasks.size >= MAX_TASKS) {
      const finished = activeList.value.find(task => taskIsTerminal(task.status))
      if (finished) tasks.delete(finished.key)
      else return
    }
    tasks.set(key, { key, taskId, environmentId, name: String(name || '').slice(0, 256), action: String(action || '').slice(0, 80), migrationId: String(migrationId || '').slice(0, 256), status: String(status || 'running'), latestLog: '', savedAt: Number.isFinite(savedAt) ? savedAt : Date.now(), removeAt: 0, connectionUnavailable: false })
    persist()
    enabled = true
    schedule(0)
  }

  function dismiss(taskId, environmentId = 'local') {
    const key = keyFor(String(taskId || ''), environmentId)
    if (!taskIsTerminal(tasks.get(key)?.status)) return
    tasks.delete(key)
    persist()
    schedule()
  }

  function refresh(taskId, environmentId = 'local') {
    const key = keyFor(String(taskId || ''), environmentId)
    const task = tasks.get(key)
    if (!task) return
    // Re-read an existing outcome after the server reconciles a saved task.
    // Replacing the object also discards any earlier in-flight poll response.
    tasks.set(key, { ...task, status: 'pending', removeAt: 0, failureReason: '', connectionUnavailable: false })
    persist()
    enabled = true
    schedule(0)
  }

  function clearFinished() {
    for (const task of tasks.values()) if (taskIsTerminal(task.status)) tasks.delete(task.key)
    persist()
    schedule()
  }

  function schedule(delay = POLL_INTERVAL_MS) {
    if (timer !== null) clearTimeout(timer)
    timer = null
    if (!enabled || polling || !activeList.value.some(task => !taskIsTerminal(task.status) || task.removeAt)) return
    timer = setTimeout(() => { timer = null; void poll() }, delay)
  }

  async function poll() {
    if (polling || !enabled) return
    polling = true
    const currentController = new AbortController()
    controller = currentController
    try {
      for (const task of [...tasks.values()]) {
        if (!enabled || currentController.signal.aborted) break
        if (task.removeAt && Date.now() >= task.removeAt) { tasks.delete(task.key); persist(); continue }
        if (taskIsTerminal(task.status)) continue
        try {
          const snapshot = await compose.getTask(task.taskId, { signal: currentController.signal, timeout: 10000 }, { environmentId: task.environmentId })
          if (currentController.signal.aborted || tasks.get(task.key) !== task) continue
          if (snapshot?.environmentId && snapshot.environmentId !== task.environmentId) { task.connectionUnavailable = true; continue }
          task.status = String(snapshot?.status || task.status)
          task.latestLog = String(snapshot?.latestLog || '').slice(0, 2048)
          task.failureReason = taskStatusKind(task.status) === 'error' ? taskFailureLabel(snapshot?.error) : ''
          task.connectionUnavailable = false
          if (taskIsTerminal(task.status)) {
            task.removeAt = taskStatusKind(task.status) === 'success' ? Date.now() + TERMINAL_KEEP_MS : 0
            persist()
          }
        } catch (error) {
          if (currentController.signal.aborted || tasks.get(task.key) !== task) continue
          if (error?.status === 404) { tasks.delete(task.key); persist() }
          else task.connectionUnavailable = true
        }
      }
    } finally {
      if (controller === currentController) controller = null
      polling = false
      schedule()
    }
  }

  function start({ recover = true } = {}) {
    enabled = true
    if (recover && !recovered) {
      recovered = true
      let saved = []
      try { saved = JSON.parse(localStorage.getItem(STORAGE_KEY) || '[]') } catch { /* Ignore malformed local state. */ }
      for (const entry of (Array.isArray(saved) ? saved : []).slice(0, MAX_TASKS)) {
        if (entry && typeof entry.taskId === 'string') track(entry)
      }
      const recovery = new AbortController()
      recoveryController = recovery
      void compose.listTasks({ statuses: 'pending,running', limit: 20, environmentId: 'local' }, { signal: recovery.signal, timeout: 10000 })
        .then(result => {
          if (!enabled || recovery.signal.aborted) return
          for (const task of (Array.isArray(result) ? result : result?.items || []).slice(0, MAX_TASKS)) {
            if (task?.id) track({ taskId: task.id, environmentId: task.environmentId || 'local', name: task.name || '', action: task.type || '', status: task.status || 'running' })
          }
        }).catch(() => { /* Stored tasks still recover through their own reads. */ })
        .finally(() => { if (recoveryController === recovery) recoveryController = null })
    }
    schedule(0)
  }

  function stop() {
    enabled = false
    if (timer !== null) clearTimeout(timer)
    timer = null
    controller?.abort()
    recoveryController?.abort()
  }

  function reset() {
    stop()
    tasks.clear()
    recovered = false
    persist()
  }

  onScopeDispose(stop)
  return { tasks, activeList, hasActive, runningCount, finishedCount, track, refresh, dismiss, clearFinished, start, stop, reset }
})
