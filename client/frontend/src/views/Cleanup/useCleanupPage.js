import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import cleanupApi from '../../api/cleanup.js'

const TERMINAL_TASK_STATUSES = new Set(['success', 'error', 'failed', 'completed', 'cancelled', 'canceled'])
const READ_RETRY_DELAYS = [1500, 3000, 6000]
// Old servers and restored display snapshots do not yet carry recommendation fields.
const CATEGORY_RECOMMENDATIONS = {
  build_cache: { value: 'clean', reason: '用于加速再次构建，需要时可重新生成。' },
  dangling_image: { value: 'clean', reason: '无标签且未被容器引用，通常可清理。' },
  unused_image: { value: 'optional', reason: '可能用于版本回退或后续启动，按需清理。' },
  unused_volume: { value: 'optional', reason: '未被容器引用，是否保留取决于其中的数据。' },
  stopped_container: { value: 'keep', reason: '保留了容器配置和可写层，可能仍需再次启动。' },
  unused_network: { value: 'keep', reason: '占用空间很少，可能供后续容器或 Compose 项目复用。' }
}
const RECOMMENDATION_ORDER = { clean: 0, optional: 1, keep: 2 }
const CATEGORY_STAGES = {
  stopped_container: 'containers',
  dangling_image: 'images',
  unused_image: 'images',
  unused_volume: 'volumes',
  unused_network: 'networks',
  build_cache: 'build_cache'
}

export function useCleanupPage({ api = cleanupApi, EventSourceImpl = globalThis.EventSource } = {}) {
  const evaluation = ref(emptyEvaluation())
  const query = ref('')
  const recommendationFilter = ref('all')
  const selectedKeys = shallowRef(new Set())
  const activeTask = ref(null)
  const taskLogs = ref([])
  const loading = ref(false)
  const evaluating = ref(false)
  const evaluationComplete = ref(false)
  const evaluationError = ref('')
  const taskError = ref('')
  const error = computed(() => [evaluationError.value, taskError.value].filter(Boolean).join('；'))

  let taskSource = null
  let disposed = false
  let taskEpoch = 0
  let evaluationGeneration = 0
  let evaluationController = null
  let hasEvaluation = false
  let pollTimer = null
  let taskRetryTimer = null

  const allItems = computed(() => (
    evaluation.value.categories.flatMap(category => category.items || [])
  ))

  const filteredCategories = computed(() => {
    const term = query.value.trim().toLowerCase()
    return evaluation.value.categories
      .filter(category => recommendationFilter.value === 'all' || category.recommendation === recommendationFilter.value)
      .map(category => ({
        ...category,
        items: (category.items || []).filter(item => {
          if (!term) return true
          return [item.name, item.detail, item.id, category.label]
            .filter(Boolean)
            .join(' ')
            .toLowerCase()
            .includes(term)
        })
      }))
      .filter(category => category.items.length > 0)
  })

  const selectedItems = computed(() => (
    allItems.value.filter(item => selectedKeys.value.has(item.key))
  ))

  const selectedKnownBytes = computed(() => (
    selectedItems.value.reduce((total, item) => (
      item.sizeState === 'known' ? total + Number(item.sizeBytes || 0) : total
    ), 0)
  ))

  const selectedUnknownSizeCount = computed(() => (
    selectedItems.value.filter(item => item.sizeState === 'unknown').length
  ))

  const requiresHighRiskConfirmation = computed(() => (
    selectedItems.value.some(item => item.category === 'unused_volume')
  ))

  const taskRunning = computed(() => {
    const status = String(activeTask.value?.status || '').toLowerCase()
    return status === 'pending' || status === 'running'
  })

  function cancelEvaluation() {
    clearTimeout(pollTimer)
    pollTimer = null
    evaluationController?.abort()
    evaluationController = null
    evaluationGeneration++
  }

  async function loadEvaluation({ resetSelection = false, force = false } = {}) {
    if (disposed) return
    cancelEvaluation()
    const generation = evaluationGeneration
    evaluationController = new AbortController()
    evaluating.value = true
    evaluationComplete.value = false
    evaluationError.value = ''
    if (resetSelection) selectedKeys.value = new Set()
    return readEvaluation(generation, force ? { refresh: true } : {})
  }

  function scheduleRead(generation, params, delay, retry = 0) {
    pollTimer = setTimeout(() => {
      pollTimer = null
      if (!disposed && generation === evaluationGeneration) {
        void readEvaluation(generation, params, retry).catch(() => {})
      }
    }, delay)
  }

  async function readEvaluation(generation, params, retry = 0) {
    const current = () => !disposed && generation === evaluationGeneration
    try {
      const progressive = typeof api.getReadState === 'function'
      const response = progressive
        ? await api.getReadState({ ...params, signal: evaluationController.signal })
        : await api.getEvaluation({ refresh: !!params.refresh })
      if (!current()) return
      const stageErrors = progressive ? Object.values(response.errors || {}).filter(Boolean) : []
      const stages = progressive ? Object.values(response.stages || {}) : []
      evaluationComplete.value = !progressive || (!response.running && stageErrors.length === 0 && stages.every(stage => stage === 'complete'))
      if (!progressive || (!response.unchanged && response.evaluation)) {
        evaluation.value = normalizeEvaluation(progressive ? response.evaluation : response)
        hasEvaluation ||= !progressive || evaluationComplete.value || evaluation.value.summary.candidateCount > 0 || stages.includes('complete')
      }
      // Acquisition diagnostics describe background work, not failure to use the
      // displayed inventory. Keep candidates and sampling markers without a banner.
      evaluationError.value = ''
      const available = new Set(allItems.value.map(item => item.key))
      selectedKeys.value = new Set([...selectedKeys.value].filter(key => {
        if (available.has(key)) return true
        const stage = CATEGORY_STAGES[key.split(':', 1)[0]]
        return progressive && response.stages?.[stage] !== 'complete'
      }))
      evaluating.value = progressive && response.running === true
      if (evaluating.value) {
        scheduleRead(generation, { revision: response.revision }, 1500)
      }
      return evaluation.value
    } catch (reason) {
      if (!current()) return
      evaluationComplete.value = false
      const transient = isTransientReadFailure(reason)
      if (typeof api.getReadState === 'function' && transient && retry < READ_RETRY_DELAYS.length) {
        evaluating.value = true
        evaluationError.value = ''
        // The failed request may already have started a scan. Retry the read,
        // never replay its refresh flag or any cleanup mutation.
        scheduleRead(generation, params.revision ? { revision: params.revision } : {}, READ_RETRY_DELAYS[retry], retry + 1)
        return evaluation.value
      }
      evaluating.value = false
      evaluationError.value = transient && hasEvaluation ? '' : transient
        ? '暂时无法读取空间评估，请检查连接后点击“重新评估”'
        : readableError(reason, '评估 Docker 空间失败')
      throw reason
    }
  }

  function toggleItem(item) {
    const next = new Set(selectedKeys.value)
    if (next.has(item.key)) next.delete(item.key)
    else next.add(item.key)
    selectedKeys.value = next
  }

  function toggleCategory(category) {
    const items = category.items || []
    const next = new Set(selectedKeys.value)
    const allSelected = items.length > 0 && items.every(item => next.has(item.key))
    for (const item of items) {
      if (allSelected) next.delete(item.key)
      else next.add(item.key)
    }
    selectedKeys.value = next
  }

  async function submitCleanup({ confirmHighRisk = false } = {}) {
    if (disposed || selectedItems.value.length === 0 || taskRunning.value) return null
    loading.value = true
    taskError.value = ''
    disconnectTaskStream()
    const epoch = taskEpoch
    taskLogs.value = []
    try {
      const response = await api.startTask({
        items: selectedItems.value.map(item => ({ category: item.category, id: item.id })),
        confirmHighRisk
      })
      if (disposed || epoch !== taskEpoch) return null
      activeTask.value = {
        ...response,
        id: response.id || response.taskId,
        status: response.status || 'pending'
      }
      loading.value = false
      connectTaskStream(activeTask.value)
      return activeTask.value
    } catch (reason) {
      if (disposed || epoch !== taskEpoch) return null
      taskError.value = readableError(reason, '启动空间清理失败')
      throw reason
    } finally {
      if (!disposed && epoch === taskEpoch) loading.value = false
    }
  }

  async function resumeActiveTask(retry = 0) {
    if (disposed) return null
    clearTimeout(taskRetryTimer)
    taskRetryTimer = null
    const epoch = taskEpoch
    if (retry === 0) taskError.value = ''
    try {
      const tasks = await api.listTasks({ statuses: 'pending,running', limit: 10 })
      if (disposed || epoch !== taskEpoch) return null
      taskError.value = ''
      const task = Array.isArray(tasks) ? tasks[0] : null
      if (!task) return null
      activeTask.value = task
      connectTaskStream(task)
      return task
    } catch (reason) {
      if (disposed || epoch !== taskEpoch) return null
      if (isTransientReadFailure(reason) && retry < READ_RETRY_DELAYS.length) {
        taskError.value = '暂时无法读取清理任务，正在重试…'
        taskRetryTimer = setTimeout(() => {
          taskRetryTimer = null
          if (!disposed && epoch === taskEpoch) void resumeActiveTask(retry + 1)
        }, READ_RETRY_DELAYS[retry])
      } else {
        taskError.value = `恢复清理任务失败：${readableError(reason, '请检查连接后重新进入页面')}`
      }
      return null
    }
  }

  async function initialize() {
    await Promise.allSettled([loadEvaluation(), resumeActiveTask()])
  }

  function connectTaskStream(task) {
    const taskID = task?.id || task?.taskId
    if (disposed || !taskID || typeof EventSourceImpl !== 'function') return
    disconnectTaskStream()
    const source = new EventSourceImpl(api.getTaskEventsUrl(taskID))
    taskSource = source
    source.onmessage = async event => {
      if (disposed || taskSource !== source) return
      const payload = parseTaskEvent(event.data)
      if (payload.type !== 'result') {
        taskLogs.value = [...taskLogs.value, payload]
        return
      }
      disconnectTaskStream()
      const epoch = taskEpoch
      try {
        const result = await api.getTask(taskID)
        if (disposed || epoch !== taskEpoch) return
        activeTask.value = result
      } catch {
        if (disposed || epoch !== taskEpoch) return
        activeTask.value = { ...task, id: taskID, status: payload.status, error: payload.error || '' }
      }
      if (!disposed && epoch === taskEpoch) await loadEvaluation({ force: true }).catch(() => {})
    }
    source.onerror = () => {
      if (disposed || taskSource !== source) return
      if (TERMINAL_TASK_STATUSES.has(String(activeTask.value?.status || '').toLowerCase())) {
        disconnectTaskStream()
      }
    }
  }

  function disconnectTaskStream() {
    taskEpoch++
    clearTimeout(taskRetryTimer)
    taskRetryTimer = null
    taskSource?.close?.()
    taskSource = null
  }

  onScopeDispose(() => {
    disposed = true
    cancelEvaluation()
    disconnectTaskStream()
  })

  return {
    evaluation,
    query,
    recommendationFilter,
    filteredCategories,
    selectedKeys,
    selectedItems,
    selectedKnownBytes,
    selectedUnknownSizeCount,
    requiresHighRiskConfirmation,
    activeTask,
    taskLogs,
    taskRunning,
    loading,
    evaluating,
    evaluationComplete,
    error,
    initialize,
    loadEvaluation,
    toggleItem,
    toggleCategory,
    submitCleanup,
    resumeActiveTask,
    disconnectTaskStream
  }
}

function emptyEvaluation() {
  return {
    evaluatedAt: '',
    summary: { candidateCount: 0, knownReclaimableBytes: 0, unknownSizeCount: 0 },
    categories: []
  }
}

function normalizeEvaluation(value) {
  const result = value && typeof value === 'object' ? value : emptyEvaluation()
  return {
    evaluatedAt: result.evaluatedAt || '',
    summary: {
      candidateCount: Number(result.summary?.candidateCount || 0),
      knownReclaimableBytes: Number(result.summary?.knownReclaimableBytes || 0),
      unknownSizeCount: Number(result.summary?.unknownSizeCount || 0)
    },
    categories: Array.isArray(result.categories)
      ? result.categories.map(category => {
        const fallback = CATEGORY_RECOMMENDATIONS[category.key] || { value: 'keep', reason: '确认用途后再决定是否清理。' }
        const items = Array.isArray(category.items) ? category.items : []
        const size = item => item.sizeState === 'known' ? Number(item.sizeBytes) : -1
        return {
          ...category,
          recommendation: Object.hasOwn(RECOMMENDATION_ORDER, category.recommendation) ? category.recommendation : fallback.value,
          recommendationReason: category.recommendationReason || fallback.reason,
          items: category.key === 'unused_image' ? [...items].sort((a, b) => size(b) - size(a)) : items
        }
      }).sort((a, b) => RECOMMENDATION_ORDER[a.recommendation] - RECOMMENDATION_ORDER[b.recommendation])
      : []
  }
}

function parseTaskEvent(raw) {
  if (raw && typeof raw === 'object') return raw
  try {
    return JSON.parse(raw)
  } catch {
    return { type: 'info', message: String(raw || '') }
  }
}

function readableError(reason, fallback) {
  return String(reason?.message || reason?.error || fallback)
}

function isTransientReadFailure(reason) {
  if (reason?.status) return [500, 502, 503, 504].includes(reason.status)
  return reason instanceof TypeError || reason?.code === 'REQUEST_TIMEOUT'
}
