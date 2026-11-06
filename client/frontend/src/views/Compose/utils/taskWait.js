import { createTaskPoller } from '../../../utils/taskPoller.js'

// A finite foreground subscription using the same poller as background tasks.
// Ending this subscription never calls a task-cancel endpoint or retries a write.
export function waitForTaskInScope({ taskId, read, signal, isActive, timeoutMs, intervalMs = 1000 }) {
  const detached = () => ({ task: null, pending: true, detached: true })
  const active = () => !signal.aborted && isActive()
  if (!active()) return Promise.resolve(detached())

  return new Promise((resolve, reject) => {
    let settled = false
    let timer = null
    let lastTask = null
    const finish = (result, error = null) => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      signal.removeEventListener('abort', onAbort)
      poller.dispose()
      if (error) reject(error)
      else resolve(result)
    }
    const onAbort = () => finish(detached())
    const poller = createTaskPoller({
      intervalMs,
      // Keep the batch's existing per-item failure behaviour. A failed read
      // does not resubmit the operation or silently count as task success.
      maxFailures: 1,
      read: async (id, options) => {
        if (settled || !active()) { finish(detached()); return null }
        const task = await read(id, options)
        if (settled || !active()) { finish(detached()); return null }
        lastTask = task
        return task
      },
      onTerminal: task => finish(active() ? { task, pending: false, detached: false } : detached()),
      onError: error => active() ? finish(null, error) : finish(detached())
    })
    signal.addEventListener('abort', onAbort, { once: true })
    // The deadline also bounds a slow in-flight read, not just the sleep
    // between polls. Dispose aborts that read before a background handoff.
    timer = setTimeout(() => finish(active()
      ? { task: lastTask, pending: true, detached: false }
      : detached()), timeoutMs)
    void poller.start(taskId).catch(error => finish(null, error))
  })
}