// Public, offline build gate: Node standard library only.
import { readFileSync, readdirSync, lstatSync } from 'node:fs'
import { createHash } from 'node:crypto'
import { dirname, resolve, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const tags = new Set('svg g defs path rect circle ellipse line polyline polygon text tspan textPath title desc style use symbol clipPath mask linearGradient radialGradient stop pattern marker filter feBlend feColorMatrix feComponentTransfer feComposite feConvolveMatrix feDiffuseLighting feDisplacementMap feDistantLight feDropShadow feFlood feFuncA feFuncB feFuncG feFuncR feGaussianBlur feMerge feMergeNode feMorphology feOffset fePointLight feSpecularLighting feSpotLight feTile feTurbulence'.split(' '))
const digest = bytes => createHash('sha256').update(bytes).digest('hex')
const fail = message => { throw new Error(message) }
const namePattern = /^[a-z0-9][a-z0-9-]*$/
const hashPattern = /^[a-f0-9]{64}$/
const licenseMarkers = {
  'Apache-2.0': ['Apache License', 'Version 2.0', 'TERMS AND CONDITIONS', 'END OF TERMS AND CONDITIONS'],
  'CC-BY-4.0': ['Attribution 4.0 International', 'Section 1', 'Section 8'],
  MIT: ['MIT License', 'Permission is hereby granted', 'THE SOFTWARE IS PROVIDED']
}

function entities(text) {
  if (/&(?![A-Za-z]+;|#(?:[0-9]+|x[0-9a-f]+);)/i.test(text)) fail('Invalid SVG entity')
  const predefined = { amp: '&', lt: '<', gt: '>', quot: '"', apos: "'" }
  return text.replace(/&([^;\s]+);/g, (_, value) => {
    if (Object.hasOwn(predefined, value)) return predefined[value]
    if (!/^#(?:[0-9]+|x[0-9a-f]+)$/i.test(value)) fail('Unsafe SVG entity')
    const code = value[1].toLowerCase() === 'x' ? parseInt(value.slice(2), 16) : Number(value.slice(1))
    const validXmlCharacter = code === 0x9 || code === 0xa || code === 0xd ||
      (code >= 0x20 && code <= 0xd7ff) || (code >= 0xe000 && code <= 0xfffd) ||
      (code >= 0x10000 && code <= 0x10ffff)
    if (!validXmlCharacter) fail('Invalid SVG entity')
    return String.fromCodePoint(code)
  })
}

function safeValue(value) {
  if (/[\\@]|expression\s*\(|(?:https?|data|javascript|vbscript|file):|\/\//i.test(value)) fail('Unsafe SVG/CSS value')
  for (const match of value.matchAll(/url\s*\(([^)]*)\)/gi)) {
    if (!/^[\s"']*#[A-Za-z0-9_.:-]+[\s"']*$/.test(match[1])) fail('External SVG resource')
  }
}

// A deliberately restricted XML grammar for selected static SVGs. No DOM,
// packages, entity declarations, processing instructions or active elements.
export function validateSvg(bytes) {
  if (bytes.length > 2_000_000) fail('SVG exceeds size limit')
  let text = new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\ufffe\uffff]/.test(text)) fail('Invalid SVG XML character')
  if (/<!\s*(?:DOCTYPE|ENTITY)|<\?(?!xml\s)/i.test(text)) fail('Unsafe XML declaration')
  text = text.replace(/<\?xml\s[^?]*\?>/g, '').replace(/<!--[\s\S]*?-->/g, '')
  const stack = []
  let offset = 0
  let root = false
  while (offset < text.length) {
    if (text[offset] !== '<') {
      const end = text.indexOf('<', offset)
      const content = entities(text.slice(offset, end < 0 ? text.length : end))
      if (stack.at(-1) === 'style') safeValue(content)
      if (!stack.length && content.trim()) fail('Text outside SVG root')
      offset = end < 0 ? text.length : end
      continue
    }
    const close = /^<\/([A-Za-z][\w-]*)\s*>/.exec(text.slice(offset))
    if (close) {
      if (stack.pop() !== close[1]) fail('Unbalanced SVG XML')
      offset += close[0].length
      continue
    }
    const open = /^<([A-Za-z][\w-]*)\b((?:[^>"']|"[^"]*"|'[^']*')*)>/.exec(text.slice(offset))
    if (!open || !tags.has(open[1])) fail('Non-static or invalid SVG element')
    const tag = open[1]
    if (!stack.length) {
      if (root || tag !== 'svg') fail('SVG root required')
      root = true
    }
    let attributes = open[2]
    const selfClosing = /\/\s*$/.test(attributes)
    if (selfClosing) attributes = attributes.replace(/\/\s*$/, '')
    const seen = new Set()
    while (attributes.trim()) {
      const attribute = /^\s+([A-Za-z_][\w:.-]*)\s*=\s*(?:"([^"<]*)"|'([^'<]*)')/.exec(attributes)
      if (!attribute || seen.has(attribute[1])) fail('Invalid SVG attribute')
      const key = attribute[1]
      seen.add(key)
      const value = entities(attribute[2] ?? attribute[3])
      if (key === 'xmlns' || key === 'xmlns:xlink') {
        if (value !== (key === 'xmlns' ? 'http://www.w3.org/2000/svg' : 'http://www.w3.org/1999/xlink')) fail('Unsafe SVG namespace')
      } else if (key.startsWith('xmlns:')) {
        // Namespace declarations are identifiers, never fetched resources.
        // Prefixed elements/attributes remain excluded by the grammar above.
      } else if (key !== 'xml:space') {
        if (/^on/i.test(key) || (key.includes(':') && key !== 'xlink:href')) fail('Unsafe SVG attribute')
        if (['href', 'xlink:href'].includes(key) && !/^#[A-Za-z0-9_.:-]+$/.test(value)) fail('External SVG link')
        safeValue(value)
      }
      attributes = attributes.slice(attribute[0].length)
    }
    if (!selfClosing) stack.push(tag)
    offset += open[0].length
  }
  if (!root || stack.length) fail('Incomplete SVG XML')
}

export function checkAppIcons(root) {
  const manifest = JSON.parse(readFileSync(join(root, 'src/assets/app-icons/catalog.json'), 'utf8'))
  const assets = join(root, 'public/assets/app-icons')
  if (manifest.schemaVersion !== 1 || !Object.keys(manifest.sources ?? {}).length || !Object.keys(manifest.icons ?? {}).length) fail('Invalid app icon manifest schema')
  const managed = new Set()
  function checkedFile(file, hash) {
    if (!/^[A-Za-z0-9][A-Za-z0-9.-]*$/.test(file) || !hashPattern.test(hash)) fail('Invalid file or SHA-256')
    if (managed.has(file)) fail('Duplicate bundled file: ' + file)
    managed.add(file)
    const path = join(assets, file)
    if (!lstatSync(path).isFile()) fail('Bundled file must be regular: ' + file)
    const bytes = readFileSync(path)
    if (digest(bytes) !== hash) fail('App icon hash mismatch: ' + file)
    return bytes
  }
  for (const [key, source] of Object.entries(manifest.sources)) {
    if (!namePattern.test(key) || !/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(source.repository) || !/^[a-f0-9]{40}$/.test(source.commit) || !licenseMarkers[source.license]) fail('Invalid pinned icon source')
    if (source.licenseFile !== `LICENSE.${key}.txt`) fail('Invalid license file')
    const license = checkedFile(source.licenseFile, source.licenseSha256).toString('utf8')
    if (!licenseMarkers[source.license].every(marker => license.includes(marker))) fail('Incomplete source license: ' + key)
  }
  for (const [name, icon] of Object.entries(manifest.icons)) {
    if (!namePattern.test(name) || !Object.hasOwn(manifest.sources, icon.source) || icon.file !== name + '.svg' || !/^svg\/[a-z0-9-]+\.svg$/.test(icon.path)) fail('Invalid icon entry: ' + name)
    validateSvg(checkedFile(icon.file, icon.sha256))
  }
  for (const [alias, target] of Object.entries(manifest.aliases ?? {})) {
    if (!namePattern.test(alias) || !Object.hasOwn(manifest.icons, target) || (Object.hasOwn(manifest.icons, alias) && alias !== target)) fail('Invalid or shadowing app icon alias: ' + alias)
  }
  if (manifest.attribution?.file !== 'ATTRIBUTION.html') fail('Missing app icon attribution')
  checkedFile(manifest.attribution.file, manifest.attribution.sha256)
  for (const file of readdirSync(assets)) if (!managed.has(file)) fail('Untracked bundled icon file: ' + file)
  return Object.keys(manifest.icons).length
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    const root = process.argv[2] === '--root' ? resolve(process.argv[3]) : resolve(dirname(fileURLToPath(import.meta.url)), '..')
    console.log(`App icons: ${checkAppIcons(root)} SVGs, pinned sources, licenses and attribution verified offline.`)
  } catch (error) {
    console.error('App icon check failed: ' + error.message)
    process.exitCode = 1
  }
}
