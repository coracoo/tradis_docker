// Public, Community-shared semantic roles; no runtime/network dependency.
import { materialPalettes } from './materialPalettes.js'
import { themeCatalog } from './themeCatalog.js'

export const DEFAULT_THEME = 'ocean'
export const themes = themeCatalog
export const iconLibraries = [
  { id: 'lucide', name: 'Lucide' },
  { id: 'tabler', name: 'Tabler' },
]

const channels = hex => hex.slice(1).match(/../g).map(part => parseInt(part, 16))
const tint = (foreground, background, amount) => {
  const base = channels(background)
  return '#' + channels(foreground).map((value, index) => Math.round(base[index] + (value - base[index]) * amount).toString(16).padStart(2, '0')).join('')
}

export function createThemeTokens(themeId, dark = false) {
  const theme = themes.find(item => item.id === themeId) || themes.find(item => item.id === DEFAULT_THEME)
  const { primary: p, accent: a, neutral: n } = materialPalettes[theme.id]
  // Legacy shades remain available; semantic roles below are preferred for new UI.
  const steps = dark
    ? { 50: 14, 100: 20, 200: 28, 300: 85, 400: 80, 500: 80, 600: 75, 700: 85, 800: 90, 900: 95, 950: 98 }
    : { 50: 98, 100: 95, 200: 90, 300: 80, 400: 60, 500: 40, 600: 35, 700: 30, 800: 25, 900: 20, 950: 10 }
  const tokens = Object.fromEntries(Object.entries(steps).map(([level, tone]) => [`--color-primary-${level}`, p[tone]]))
  for (const opacity of [5, 10, 15, 20, 30]) {
    tokens[`--color-primary-500-${opacity}`] = `rgba(${channels(p[dark ? 80 : 40]).join(', ')}, ${opacity / 100})`
  }
  const roles = {
    // Canvas < navigation < content < raised overlay. Nested panels are recessed.
    'workspace-bg': n[dark ? 6 : 96],
    'bg-primary': n[dark ? 14 : 100],
    'bg-secondary': n[dark ? 12 : 99],
    'bg-tertiary': n[dark ? 20 : 94],
    'bg-elevated': n[dark ? 18 : 100],
    'bg-hover': n[dark ? 24 : 94],
    'bg-selected': tint(p[dark ? 80 : 40], n[dark ? 20 : 96], dark ? 0.12 : 0.08),
    'bg-focus': p[dark ? 20 : 98],
    'text-primary': n[dark ? 95 : 10],
    'text-secondary': n[dark ? 85 : 30],
    'text-tertiary': n[dark ? 75 : 40],
    'text-disabled': n[dark ? 50 : 55],
    'border-subtle': n[dark ? 28 : 90],
    'border-default': n[dark ? 35 : 80],
    'border-strong': n[dark ? 55 : 60],
    'sidebar-bg': n[dark ? 10 : 94],
    'sidebar-ink': n[dark ? 95 : 20],
    'sidebar-muted': n[dark ? 80 : 35],
    'sidebar-subtle': n[dark ? 75 : 40],
    'sidebar-hover': n[dark ? 20 : 90],
    'sidebar-selected': tint(p[dark ? 80 : 40], n[dark ? 18 : 92], dark ? 0.12 : 0.08),
    'sidebar-selected-fg': p[dark ? 90 : 20],
    'sidebar-line': n[dark ? 28 : 85],
    'sidebar-focus': p[dark ? 80 : 40],
    'sidebar-accent': p[dark ? 80 : 35],
    'chrome-bg': p[dark ? 20 : 35],
    'chrome-fg': p[dark ? 95 : 100],
    'chrome-soft': p[dark ? 25 : 30],
    'chrome-footer-bg': n[dark ? 10 : 94],
    'chrome-footer-fg': n[dark ? 95 : 20],
    'chrome-accent-bg': a[dark ? 80 : 90],
    'chrome-accent-fg': a[dark ? 10 : 20],
    'surface-mist': n[dark ? 20 : 94],
    'surface-auxiliary': n[dark ? 20 : 94],
    'conversation-surface': n[dark ? 14 : 100],
    'detail-surface': n[dark ? 10 : 96],
    'section-surface': n[dark ? 20 : 94],
    'section-border': n[dark ? 28 : 85],
    'modal-surface': n[dark ? 20 : 100],
    'modal-header-surface': n[dark ? 25 : 96],
    'action-primary-bg': p[dark ? 80 : 40],
    'action-primary-hover': p[dark ? 85 : 35],
    'action-primary-active': p[dark ? 75 : 30],
    'action-primary-fg': p[dark ? 10 : 100],
    'action-secondary-bg': n[dark ? 20 : 98],
    'action-secondary-hover': n[dark ? 25 : 94],
    'action-secondary-border': n[dark ? 40 : 80],
    'action-soft-bg': p[dark ? 20 : 95],
    'action-soft-hover': p[dark ? 25 : 90],
    'action-soft-fg': p[dark ? 85 : 30],
    'action-soft-border': p[dark ? 40 : 80],
    'status-primary-fg': p[dark ? 85 : 30],
    'focus-ring': p[dark ? 80 : 40],
  }
  for (const [name, value] of Object.entries(roles)) tokens[`--${name}`] = value
  tokens['--header-bg'] = roles['chrome-bg']
  tokens['--workspace-grid-line'] = `rgba(${channels(n[dark ? 70 : 30]).join(', ')}, ${dark ? 0.025 : 0.018})`
  tokens['--ring-primary'] = tokens['--color-primary-500-10']
  tokens['--shadow-primary'] = tokens['--color-primary-500-15']
  return tokens
}
