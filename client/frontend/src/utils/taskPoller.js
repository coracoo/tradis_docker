const terminalStatuses = new Set(['success', 'completed', 'error', 'failed', 'cancelled', 'canceled'])

// A UI subscription, not ownership of the backend task. Disposing never calls
// a task-cancel endpoint. Targets/metadata are captured before the first await.
export function createTaskPoller({ read, onTerminal = () => {}, onError = () => {}, intervalMs = 2000, maxFailures = 4 }) {
  const pending = new Map()
  let disposed = false
  const active = state => !disposed && pending.get(state.id) === state && !state.controller.signal.aborted

  function stop(id) {
    const state = pending.get(String(id))
    if (!state) return
    pending.delete(state.id)
    if (state.timer !== null) clearTimeout(state.timer)
    state.controller.abort()
  }

  async function poll(state) {
    if (!active(state)) return
    let task
    try {
      task = await read(state.id, { signal: state.controller.signal }, state.meta)
    } catch (error) {
      if (!active(state)) return
      state.failures += 1
      const status = Number(error?.status || 0)
      const transient = status === 0 || status === 408 || status === 429 || status >= 500
      if (!transient || state.failures >= maxFailures) {
        stop(state.id)
        onError(error, state.meta)
        return
      }
      schedule(state, Math.min(30000, intervalMs * 2 ** state.failures))
      return
    }
    if (!active(state)) return
    state.failures = 0
    if (terminalStatuses.has(String(task?.status || '').toLowerCase())) {
      stop(state.id)
      await onTerminal(task, state.meta)
      return
    }
    schedule(state, intervalMs)
  }

  function schedule(state, delay) {
    if (!active(state)) return
    state.timer = setTimeout(() => {
      state.timer = null
      void poll(state).catch(error => {
        if (active(state)) { stop(state.id); onError(error, state.meta) }
      })
    }, delay)
  }

  return {
    start(id, meta = {}) {
      const key = String(id || '').trim()
      if (disposed || !key) return Promise.resolve()
      if (pending.has(key)) return pending.get(key).promise
      const state = { id: key, meta: { ...meta }, timer: null, failures: 0, controller: new AbortController(), promise: null }
      pending.set(key, state)
      state.promise = poll(state)
      return state.promise
    },
    stop,
    stopAll() { for (const id of [...pending.keys()]) stop(id) },
    dispose() { disposed = true; for (const id of [...pending.keys()]) stop(id) }
  }
}
