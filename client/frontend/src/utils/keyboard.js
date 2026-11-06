// Public, Community-shared keyboard event guard. Vue v-model keeps the
// target's composing flag in sync with compositionstart/compositionend.
export function isComposingEvent(event) {
  return Boolean(event?.isComposing
    || event?.keyCode === 229
    || event?.which === 229
    || event?.target?.composing)
}
