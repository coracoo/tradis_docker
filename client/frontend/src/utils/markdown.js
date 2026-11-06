import DOMPurify from 'dompurify'
import { marked } from 'marked'
import '@/assets/css/markdown.css'

const HTML_ESCAPE_MAP = {
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
  '"': '&quot;',
  "'": '&#39;'
}

const SANITIZE_OPTIONS = {
  USE_PROFILES: { html: true },
  FORBID_TAGS: [
    'button',
    'embed',
    'form',
    'iframe',
    'math',
    'object',
    'select',
    'style',
    'svg',
    'textarea'
  ],
  FORBID_ATTR: ['style']
}

const MARKED_OPTIONS = {
  async: false,
  breaks: true,
  gfm: true
}

export function escapeHtml(value) {
  return String(value ?? '').replace(/[&<>"']/g, char => HTML_ESCAPE_MAP[char])
}

function enhanceSafeMarkup(markup) {
  const template = document.createElement('template')
  template.innerHTML = DOMPurify.sanitize(markup, SANITIZE_OPTIONS)

  template.content.querySelectorAll('a[href]').forEach((link) => {
    const href = link.getAttribute('href') || ''
    link.removeAttribute('target')
    link.removeAttribute('rel')
    if (/^(?:https?:)?\/\//i.test(href)) {
      link.setAttribute('target', '_blank')
      link.setAttribute('rel', 'noopener noreferrer')
    }
  })

  template.content.querySelectorAll('input').forEach((input) => {
    const isTaskCheckbox = input.getAttribute('type') === 'checkbox' && input.hasAttribute('disabled')
    if (!isTaskCheckbox) {
      input.remove()
      return
    }

    const isChecked = input.hasAttribute('checked')
    Array.from(input.attributes).forEach(attribute => input.removeAttribute(attribute.name))
    input.setAttribute('type', 'checkbox')
    input.setAttribute('disabled', '')
    if (isChecked) input.setAttribute('checked', '')
  })

  template.content.querySelectorAll('img').forEach((image) => {
    image.setAttribute('loading', 'lazy')
    image.setAttribute('decoding', 'async')
  })

  return template.innerHTML
}

function render(value, inline = false) {
  const source = String(value ?? '')
  if (!source.trim()) return ''

  const markup = inline
    ? marked.parseInline(source, MARKED_OPTIONS)
    : marked.parse(source, MARKED_OPTIONS)

  return enhanceSafeMarkup(markup)
}

export function renderSafeMarkdown(value) {
  return render(value)
}

export function renderSafeMarkdownInline(value) {
  return render(value, true)
}

// Shared frontend: stable top-level blocks let streaming replies retain completed DOM.
export function renderSafeMarkdownBlocks(value, streaming = false) {
  const source = String(value ?? '')
  if (!source.trim()) return []
  const tokens = marked.lexer(source, MARKED_OPTIONS)
  let offset = 0
  return tokens.flatMap((token, index) => {
    const id = offset
    const raw = token.raw || ''
    offset += raw.length
    if (token.type === 'space' || token.type === 'def') return []
    const fence = token.type === 'code' && raw.match(/^ {0,3}(`{3,}|~{3,})/)
    const closedFence = fence && new RegExp(`\\n {0,3}${fence[1][0]}{${fence[1].length},}\\s*$`).test(raw)
    const closed = !streaming || index < tokens.length - 1 || /\n[ \t]*\n$/.test(raw) || closedFence
    const blockTokens = [token]
    blockTokens.links = tokens.links
    return [{ id, html: closed
      ? enhanceSafeMarkup(marked.parser(blockTokens, MARKED_OPTIONS))
      : `<span class="stream-tail">${escapeHtml(raw)}</span>` }]
  })
}
