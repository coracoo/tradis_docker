import { reactive } from 'vue'

// Shared Full / Community request guard. Different resources remain independent.
export function useExclusiveAction() {
  const pending = reactive(new Set())
  async function run(key, action) {
    if (pending.has(key)) return
    pending.add(key)
    try { return await action() } finally { pending.delete(key) }
  }
  return { run, isRunning: key => pending.has(key) }
}
