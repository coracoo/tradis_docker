// Public / Community shared: one independent, cancellable follow state per log pane.
import { nextTick, onBeforeUnmount, ref } from 'vue'

const bottomThreshold = 32

export function useLogFollow(container) {
  const following = ref(true)
  const hasUpdates = ref(false)
  let generation = 0
  let pending = false
  let frame = null
  let disposed = false
  let lastFollowTop = null

  function cancelPending() {
    generation += 1
    pending = false
    if (frame !== null) cancelAnimationFrame(frame)
    frame = null
  }

  function onScroll() {
    const element = container.value
    if (disposed || !element) return
    const top = element.scrollTop
    // A scroll event from our last frame can arrive after the next append.
    // Only a changed position should turn that follow into a user pause.
    if (following.value && top === lastFollowTop) return
    lastFollowTop = null
    following.value = element.scrollHeight - element.clientHeight - top <= bottomThreshold
    if (following.value) {
      hasUpdates.value = false
    } else if (pending) {
      hasUpdates.value = true
      cancelPending()
    }
  }

  function scheduleFollow() {
    if (disposed || pending) return
    pending = true
    const scheduledGeneration = generation
    nextTick(() => {
      if (disposed || generation !== scheduledGeneration) return
      frame = requestAnimationFrame(() => {
        if (disposed || generation !== scheduledGeneration) return
        frame = null
        pending = false
        const element = container.value
        if (!following.value || !element) return
        element.scrollTop = element.scrollHeight
        lastFollowTop = element.scrollTop
        hasUpdates.value = false
      })
    })
  }

  function onContentChange() {
    if (disposed) return
    if (following.value) scheduleFollow()
    else hasUpdates.value = true
  }

  function jumpToLatest() {
    if (disposed) return
    following.value = true
    hasUpdates.value = false
    lastFollowTop = null
    scheduleFollow()
  }

  function reset() {
    cancelPending()
    following.value = true
    hasUpdates.value = false
    lastFollowTop = null
  }

  onBeforeUnmount(() => {
    disposed = true
    cancelPending()
  })

  return { following, hasUpdates, onScroll, onContentChange, jumpToLatest, reset }
}
