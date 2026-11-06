// Public Docker/OCI platform aliases, kept in step with pkg/containerplatform.
export function normalizeContainerPlatform(value = '') {
  value = String(value).trim().toLowerCase().replace(/^linux\//, '')
  if (value === 'unknown' || value === 'unspecified') return ''
  return ({ x86_64: 'amd64', 'x86-64': 'amd64', x64: 'amd64', aarch64: 'arm64', 'arm64/v8': 'arm64', armhf: 'arm/v7', armv7: 'arm/v7', armv7l: 'arm/v7', armv6: 'arm/v6', armv6l: 'arm/v6', arm32: 'arm', i386: '386', i686: '386' })[value] || value
}

export function containerPlatformCompatibility(target, supported) {
  target = normalizeContainerPlatform(target)
  if (!target || !Array.isArray(supported) || !supported.length) return 'unknown'
  let unknown = false
  for (const raw of supported) {
    const candidate = normalizeContainerPlatform(raw)
    if (candidate === target && candidate !== 'arm') return 'supported'
    if (!candidate || /[$\{\}]/.test(candidate) || ['all', '*'].includes(candidate) || (candidate.startsWith('arm/') && target === 'arm') || (candidate === 'arm' && (target === 'arm' || target.startsWith('arm/')))) unknown = true
  }
  return unknown ? 'unknown' : 'unsupported'
}

export function containerPlatformLabel(supported) {
  if (!Array.isArray(supported) || !supported.length) return '架构待确认'
  return [...new Set(supported.map(normalizeContainerPlatform))].join(' / ')
}
