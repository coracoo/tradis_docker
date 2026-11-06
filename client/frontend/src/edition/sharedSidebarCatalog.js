export const sharedSidebarCatalog = [
  {
    key: 'overview',
    title: '总览',
    items: [
      { path: '/', label: '仪表盘', ariaLabel: '仪表盘', icon: 'dashboard' },
      { path: '/navigation', label: '导航页', ariaLabel: '应用导航', icon: 'navigation', shortcutTone: 'success' },
      { path: '/settings', label: '全局设置', ariaLabel: '全局设置', icon: 'settings' }
    ]
  },
  {
    key: 'services',
    title: '服务',
    items: [
      { path: '/appstore', label: 'AppStore', ariaLabel: 'AppStore', icon: 'store', shortcutTone: 'accent' },
      { path: '/tutorials', label: '玩法教程', ariaLabel: '玩法教程', icon: 'book-open' },
      { path: '/scheduled-tasks', label: '定时任务', ariaLabel: '定时任务', icon: 'clock', remoteRestricted: true }
    ]
  },
  {
    key: 'docker',
    title: 'Docker 管理',
    items: [
      { path: '/compose', label: 'Compose', ariaLabel: 'Compose 项目', icon: 'compose', shortcutTone: 'brand' },
      { path: '/containers', label: '容器', ariaLabel: '容器管理', icon: 'container', shortcutTone: 'info' },
      { path: '/images', label: '镜像', ariaLabel: '镜像管理', icon: 'image', shortcutTone: 'warning' },
      { path: '/volumes', label: '数据卷', ariaLabel: '数据卷管理', icon: 'database', shortcutTone: 'success' },
      { path: '/networks', label: '网络', ariaLabel: '网络管理', icon: 'network', shortcutTone: 'accent' },
      { path: '/ports', label: '端口', ariaLabel: '端口管理', icon: 'server', remoteRestricted: true },
      { path: '/cleanup', label: '空间清理', ariaLabel: '空间清理', icon: 'brush', remoteRestricted: true }
    ]
  }
]

// Shared Full/Community page names and shortcut surfaces. Detail routes retain their own metadata.
export function sidebarPageLabel(path, catalog = sharedSidebarCatalog) {
  const normalizedPath = String(path || '/').replace(/\/+$/, '') || '/'
  return catalog.flatMap(section => section.items).find(item => item.path === normalizedPath)?.label || ''
}

export function sidebarShortcutStyle(path, catalog = sharedSidebarCatalog) {
  const tone = catalog.flatMap(section => section.items).find(item => item.path === path)?.shortcutTone
  const roles = {
    brand: ['action-soft-bg', 'action-soft-fg'],
    accent: ['chrome-accent-bg', 'chrome-accent-fg'],
    info: ['status-info-bg', 'status-info-fg'],
    success: ['status-success-bg', 'status-success-fg'],
    warning: ['status-warning-bg', 'status-warning-fg']
  }
  const [background, foreground] = roles[tone] || ['bg-secondary', 'text-secondary']
  return { '--shortcut-bg': `var(--${background})`, '--shortcut-fg': `var(--${foreground})` }
}
