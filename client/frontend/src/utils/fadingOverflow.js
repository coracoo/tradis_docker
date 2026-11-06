// Public / Community shared: progressive text overflow; no service or edition dependency.
const controllers = new WeakMap()
const pendingMeasurements = new Set()
let measurementFrame = 0

function measureControllersTogether(batch) {
  const measurements = batch.map(controller => [controller, controller.readMeasurement()])
  for (const [controller, measurement] of measurements) controller.applyMeasurement(measurement)
}

function scheduleMeasurement(controller) {
  pendingMeasurements.add(controller)
  if (!measurementFrame) measurementFrame = requestAnimationFrame(() => {
    measurementFrame = 0
    const batch = [...pendingMeasurements]
    pendingMeasurements.clear()
    measureControllersTogether(batch)
  })
}
const protectedSelector = 'input,textarea,select,option,pre,code,svg,[contenteditable]:not([contenteditable="false"]),.monaco-editor,.cm-editor,.CodeMirror,.xterm,[data-fading-scroll-ignore]'
const focusOwnerSelector = 'button,a[href],summary,[role="button"],[role="tab"],[tabindex],.session-item,.sidebar-entry,.session-row,[data-fading-scroll-no-tab]'
const textTags = new Set(['SPAN', 'STRONG', 'SMALL', 'EM', 'B', 'I', 'P', 'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'DT', 'DD', 'A', 'BUTTON', 'LABEL', 'DIV'])

function setFlag(element, name, enabled) {
  if (enabled) {
    if (!element.hasAttribute(name)) element.setAttribute(name, '')
  } else element.removeAttribute(name)
}

export function createFadingTextController(element, { axis = 'y', maxHeight, observe = true, onMeasure, initialMeasure = true, listenWheel = true } = {}) {
  const previous = controllers.get(element)
  if (previous) return previous
  const originalTabIndex = element.getAttribute('tabindex')
  const originalHeight = element.style.getPropertyValue('--fading-auto-height')
  let ownsTabIndex = false
  let resizeObserver
  let disposed = false
  element.setAttribute('data-fading-scroll-axis', axis)
  if (maxHeight) element.style.setProperty('--fading-auto-height', maxHeight)

  function metrics() {
    return axis === 'x'
      ? { position: element.scrollLeft, maximum: Math.max(0, element.scrollWidth - element.clientWidth), viewport: element.clientWidth }
      : { position: element.scrollTop, maximum: Math.max(0, element.scrollHeight - element.clientHeight), viewport: element.clientHeight }
  }

  function readMeasurement() {
    const { position, maximum, viewport } = metrics()
    const overflowing = viewport > 0 && maximum > 1
    const hasStart = overflowing && position > 1
    const hasEnd = overflowing && maximum - position > 1
    // A button/row already owns keyboard focus; do not create nested tab stops.
    const focusOwner = element.parentElement?.closest(focusOwnerSelector)
    const interactive = element.matches('button,a[href],summary,[role="button"],[role="tab"]')
    return { overflowing, hasStart, hasEnd, needsTabIndex: overflowing && !focusOwner && !interactive && originalTabIndex === null }
  }

  function applyMeasurement({ overflowing, hasStart, hasEnd, needsTabIndex }) {
    if (disposed) return
    setFlag(element, 'data-fading-scroll-start', hasStart)
    setFlag(element, 'data-fading-scroll-end', hasEnd)
    if (needsTabIndex) {
      element.setAttribute('tabindex', '0')
      ownsTabIndex = true
    } else if (ownsTabIndex) {
      element.removeAttribute('tabindex')
      ownsTabIndex = false
    }
    onMeasure?.({ overflowing, hasStart, hasEnd })
  }

  function measure() {
    if (!disposed) applyMeasurement(readMeasurement())
  }

  function move(delta) {
    const { position, maximum, viewport } = metrics()
    if (!viewport || maximum <= 1 || !delta) return false
    const next = Math.min(maximum, Math.max(0, position + delta))
    if (Math.abs(next - position) < 0.5) return false
    if (axis === 'x') element.scrollLeft = next
    else element.scrollTop = next
    measure()
    return true
  }

  function wheel(event) {
    if (event.defaultPrevented || event.ctrlKey || event.metaKey) return
    // Horizontal gestures already scroll natively, including trackpad momentum
    // and Shift+wheel. Translate only a vertical wheel on a horizontal track.
    const horizontalGesture = axis === 'x' && (event.shiftKey || Math.abs(event.deltaX) > Math.abs(event.deltaY))
    if (horizontalGesture && element.contains(event.target)) return
    const { viewport } = metrics()
    const lineHeight = Number.parseFloat(getComputedStyle(element).lineHeight) || 16
    const unit = event.deltaMode === 1 ? lineHeight : event.deltaMode === 2 ? viewport : 1
    // Keep fine pixel gestures one-to-one; amplify coarse mouse notches only.
    const coarse = event.deltaMode === 1 || (event.deltaMode === 0 && !event.deltaX && Number.isInteger(event.deltaY) && Math.abs(event.deltaY) >= 24)
    const speed = axis === 'x' && coarse && !horizontalGesture ? 1.8 : 1
    // A stretched sibling button can receive the hit instead of this label.
    // In that case proxy its horizontal gesture at native pixel speed.
    const delta = horizontalGesture && !event.shiftKey ? event.deltaX : event.deltaY
    if (move(delta * unit * speed)) event.preventDefault()
  }

  function keydown(event) {
    if (event.target !== element || !ownsTabIndex || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    const { viewport, maximum, position } = metrics()
    const steps = axis === 'x' ? { ArrowLeft: -40, ArrowRight: 40 } : { ArrowUp: -40, ArrowDown: 40 }
    const delta = { ...steps, PageUp: -viewport, PageDown: viewport, Home: -position, End: maximum - position }[event.key]
    if (delta !== undefined && move(delta)) event.preventDefault()
  }

  element.addEventListener('scroll', measure, { passive: true })
  if (listenWheel) element.addEventListener('wheel', wheel, { passive: false })
  element.addEventListener('keydown', keydown)
  if (observe && typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(() => controller.scheduleMeasure())
    resizeObserver.observe(element)
  }
  const controller = {
    element, measure, readMeasurement, applyMeasurement, wheel,
    scheduleMeasure: () => { if (!disposed) scheduleMeasurement(controller) },
    dispose() {
      if (disposed) return
      disposed = true
      pendingMeasurements.delete(controller)
      if (!pendingMeasurements.size && measurementFrame) {
        cancelAnimationFrame(measurementFrame)
        measurementFrame = 0
      }
      resizeObserver?.disconnect()
      element.removeEventListener('scroll', measure)
      element.removeEventListener('wheel', wheel)
      element.removeEventListener('keydown', keydown)
      for (const attribute of ['data-fading-scroll-axis', 'data-fading-scroll-start', 'data-fading-scroll-end']) element.removeAttribute(attribute)
      if (ownsTabIndex) element.removeAttribute('tabindex')
      if (originalHeight) element.style.setProperty('--fading-auto-height', originalHeight)
      else element.style.removeProperty('--fading-auto-height')
      controllers.delete(element)
    }
  }
  controllers.set(element, controller)
  if (initialMeasure) measure()
  return controller
}

function safeTextElement(element) {
  return element?.namespaceURI === 'http://www.w3.org/1999/xhtml'
    && textTags.has(element.tagName)
    && !element.closest(protectedSelector)
    && !element.querySelector('button,a,input,textarea,select,svg,img,pre,code,[contenteditable],video,audio')
    && Boolean(element.textContent?.trim())
}

/** Installs once per app. Mutation work is limited to changed nodes/new subtrees. */
export function installFadingOverflow(root = document.body) {
  const active = new Map()
  const pending = new Set()
  let frame = 0
  let disposed = false
  const resizeObserver = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(entries => {
    measureControllersTogether(entries.map(entry => active.get(entry.target)).filter(Boolean))
  })

  function release(element) {
    const controller = active.get(element)
    if (!controller) return
    resizeObserver?.unobserve(element)
    controller.dispose()
    active.delete(element)
  }

  function inspect(element, changes, measured) {
    if (!root.contains(element) || element.closest('.fading-scroll-text')) return
    if (!safeTextElement(element)) { changes.push(() => release(element)); return }
    if (active.has(element)) { measured.push(active.get(element)); return }
    const style = getComputedStyle(element)
    const lines = Number.parseInt(style.webkitLineClamp, 10)
    const multiline = Number.isFinite(lines) && lines > 0
    if (!multiline && style.textOverflow !== 'ellipsis') return
    const lineHeight = Number.parseFloat(style.lineHeight) || Number.parseFloat(style.fontSize) * 1.5
    const maxHeight = multiline && lineHeight > 0 ? `${lines * lineHeight}px` : undefined
    changes.push(() => {
      const controller = createFadingTextController(element, {
        axis: multiline ? 'y' : 'x', observe: false, initialMeasure: false,
        // The root delegates wheel events to automatic labels; do not register
        // a second non-passive handler for every title in a resource table.
        listenWheel: false, maxHeight
      })
      active.set(element, controller)
      resizeObserver?.observe(element)
      measured.push(controller)
    })
  }

  function flush() {
    frame = 0
    if (disposed) return
    const elements = [...pending]
    pending.clear()
    const changes = [], measured = []
    for (const element of elements) inspect(element, changes, measured)
    for (const change of changes) change()
    measureControllersTogether(measured)
  }

  function queue(element) {
    if (!element || disposed) return
    pending.add(element)
    if (!frame) frame = requestAnimationFrame(flush)
  }

  function scan(node) {
    if (node.nodeType !== 1 || node.namespaceURI !== 'http://www.w3.org/1999/xhtml' || node.closest(protectedSelector)) return
    queue(node)
    for (const element of node.querySelectorAll('span,strong,small,em,b,i,p,h1,h2,h3,h4,h5,h6,dt,dd,a,button,label,div')) queue(element)
  }

  function removeSubtree(node) {
    if (node.nodeType !== 1 || root.contains(node)) return
    release(node)
    for (const element of node.querySelectorAll('[data-fading-scroll-axis]')) release(element)
  }

  const mutations = new MutationObserver(records => {
    for (const record of records) {
      if (record.type === 'childList') {
        for (const node of record.removedNodes) removeSubtree(node)
        for (const node of record.addedNodes) {
          if (node.nodeType === 1) scan(node)
        }
        queue(record.target)
      } else queue(record.type === 'characterData' ? record.target.parentElement : record.target)
    }
  })

  // Stretched session buttons can cover a sibling device label with ::after.
  // Resolve only the target's small local subtree, preserving its click behavior.
  function routeWheel(event) {
    if (event.defaultPrevented) return
    if (event.target instanceof Element && event.target.closest(protectedSelector)) return
    const path = event.composedPath?.() || []
    for (const element of path) {
      const controller = controllers.get(element)
      if (controller) { controller.wheel(event); return }
    }
    let scope = event.target instanceof Element ? event.target : event.target?.parentElement
    for (let depth = 0; scope && scope !== root && depth < 3; depth++, scope = scope.parentElement) {
      for (const element of scope.querySelectorAll('[data-fading-scroll-axis]')) {
        const rect = element.getBoundingClientRect()
        if (event.clientX >= rect.left && event.clientX <= rect.right && event.clientY >= rect.top && event.clientY <= rect.bottom) {
          controllers.get(element)?.wheel(event)
          return
        }
      }
    }
  }

  root.addEventListener('wheel', routeWheel, { capture: true, passive: false })
  mutations.observe(root, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['class', 'style'] })
  scan(root)
  return () => {
    disposed = true
    mutations.disconnect()
    resizeObserver?.disconnect()
    root.removeEventListener('wheel', routeWheel, true)
    if (frame) cancelAnimationFrame(frame)
    pending.clear()
    for (const controller of active.values()) controller.dispose()
    active.clear()
  }
}
