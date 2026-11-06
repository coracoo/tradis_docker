import { sidebarPageLabel } from './sharedSidebarCatalog.js'

export const sharedChildRoutes = [
  {
    path: '',
    name: 'Overview',
    component: () => import('../views/Overview/index.vue')
  },
  {
    path: '/images',
    name: 'Images',
    component: () => import('../views/Images/index.vue')
  },
  {
    path: '/networks',
    name: 'Networks',
    component: () => import('../views/Networks/index.vue')
  },
  {
    path: '/volumes',
    name: 'Volumes',
    component: () => import('../views/Volumes/index.vue')
  },
  {
    path: '/containers',
    name: 'Containers',
    component: () => import('../views/Containers/index.vue')
  },
  {
    path: '/compose',
    name: 'Compose',
    component: () => import('../views/Compose/index.vue')
  },
  {
    path: '/navigation',
    name: 'Navigation',
    component: () => import('../views/Navigation/index.vue')
  },
  {
    path: '/appstore',
    name: 'AppStore',
    component: () => import('../views/AppStore/index.vue')
  },
  {
    path: '/appstore/deploy/:id',
    name: 'AppDeploy',
    meta: { title: '应用部署' },
    component: () => import('../views/AppStore/Deploy.vue')
  },
  {
    path: '/tutorials',
    name: 'Tutorials',
    component: () => import('../views/Tutorials/index.vue')
  },
  {
    path: '/tutorials/:slug',
    name: 'TutorialDetail',
    meta: { title: '玩法教程' },
    component: () => import('../views/Tutorials/index.vue')
  },
  {
    path: '/ports',
    name: 'Ports',
    component: () => import('../views/Ports/index.vue')
  },
  {
    path: '/cleanup',
    name: 'Cleanup',
    component: () => import('../views/Cleanup/index.vue')
  },
  {
    path: '/settings',
    name: 'Settings',
    component: () => import('../views/Settings/index.vue')
  },
  {
    path: '/scheduled-tasks',
    name: 'ScheduledTasks',
    component: () => import('../views/ScheduledTasks/index.vue')
  }
].map(route => ({
  ...route,
  meta: { ...route.meta, title: sidebarPageLabel(route.path) || route.meta?.title }
}))
