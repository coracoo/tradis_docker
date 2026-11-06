// Public / Community shared. A fixed worker pool reuses the existing API clients
// and backend Docker pool; it never creates a request for every item at once.
export function createTaskQueue(concurrency = 3) {
  const limit = Math.max(1, Math.min(4, Math.floor(Number(concurrency)) || 3))
  const queue = []
  let running = 0
  function drain() {
    while (running < limit && queue.length) {
      const { task, resolve, reject } = queue.shift()
      running++
      Promise.resolve().then(task).then(resolve, reject).finally(() => {
        running--
        drain()
      })
    }
  }
  return task => new Promise((resolve, reject) => {
    queue.push({ task, resolve, reject })
    drain()
  })
}

export async function runBatchTasks(items, task, { concurrency = 3, isActive = () => true } = {}) {
  const targets = [...items]
  const size = Math.min(targets.length, Math.max(1, Math.min(4, Math.floor(Number(concurrency)) || 3)))
  const results = new Array(targets.length)
  let cursor = 0
  async function worker() {
    while (isActive() && cursor < targets.length) {
      const index = cursor++
      const item = targets[index]
      try {
        results[index] = { item, status: 'fulfilled', value: await task(item, index) }
      } catch (reason) {
        results[index] = { item, status: 'rejected', reason }
      }
    }
  }
  await Promise.all(Array.from({ length: size }, worker))
  return results.filter(Boolean)
}

export function summarizeBatchResults(results, nameOf) {
  return {
    succeeded: results.filter(result => result.status === 'fulfilled').length,
    failures: results.filter(result => result.status === 'rejected').map(result => ({
      name: nameOf(result.item), reason: result.reason?.message || String(result.reason || '')
    }))
  }
}

function failureText(failure) {
  if (typeof failure === 'string') return failure.slice(0, 180)
  const name = String(failure?.name || '未知对象')
  const reason = String(failure?.reason || '').trim()
  return reason ? `${name}：${reason.slice(0, 180)}` : name
}

export function notifyBatchResult(uiStore, { label, succeeded = 0, failures = [], pending = 0, suffix = '' }) {
  const failed = failures.length
  const summary = `${label}结束：成功 ${succeeded} 个，失败 ${failed} 个${suffix}`
  if (failed === 0) {
    if (pending > 0 || succeeded === 0) {
      uiStore.toastInfo(summary)
    } else {
      uiStore.toastSuccess(summary)
    }
    return
  }

  const message = `${summary}；失败项：\n${failures.map(failureText).join('\n')}`
  if (succeeded > 0) {
    uiStore.toastWarning(message)
  } else {
    uiStore.toastError(message)
  }
}
