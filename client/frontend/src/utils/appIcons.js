import catalog from '../assets/app-icons/catalog.json'

// Public / Community shared. Signed GitHub attachments expire and must not be
// requested directly by the browser, including from older cached catalogs.
export function catalogImageSource(source) {
  const value = String(source || '').trim()
  if (!value) return ''
  try {
    const url = new URL(value, 'https://tradis.invalid')
    if (url.hostname.toLowerCase() === 'private-user-images.githubusercontent.com') return ''
  } catch { return '' }
  return value
}

// Catalog icons only use bundled artwork or source-bound registrations. Older
// cached lists must not bypass the server cache with a direct upstream request.
export function catalogIconSource(source) {
  const value = catalogImageSource(source)
  if (/^https?:\/\//i.test(value)) {
    try {
      const url = new URL(value)
      if (/(^|\.)bing\.(net|com)$/i.test(url.hostname) && value.includes('OIP-C.Yb_TWldxJ4Czo6cYCVc2nwHaEq')) return '/app-art/tradis-app-default.png'
    } catch { return '' }
  }
  if (/^\/api\/appstore\/icons\/[a-f0-9]{64}\/[a-f0-9]{64}$/.test(value)) return value
  if (/^\/assets\/app-icons\/[a-z0-9][a-z0-9_-]*\.svg(?:\?v=[a-f0-9]{64})?$/.test(value)) return value
  if (/^\/app-art\/[a-z0-9][a-z0-9_.-]*\.(?:png|webp|svg)$/.test(value)) return value
  return ''
}

function knownIcon(value) {
  const normalized = String(value || '').trim().toLowerCase()
  // Exact names and explicit aliases only, with a numeric instance suffix.
  for (const candidate of [normalized, normalized.replace(/[_-]\d+$/, '')]) {
    const key = Object.hasOwn(catalog.icons, candidate) ? candidate : catalog.aliases[candidate]
    if (key && Object.hasOwn(catalog.icons, key)) {
      const icon = catalog.icons[key]
      return `/assets/app-icons/${icon.file}?v=${icon.sha256}`
    }
  }
  return ''
}

export function resolveAppIcon(name, identity = '') {
  const named = knownIcon(name)
  if (named) return named
  const compose = /^compose:([^:]+):([^:]+)$/.exec(String(identity || ''))
  if (compose) return knownIcon(compose[2]) || knownIcon(compose[1])
  return ''
}
