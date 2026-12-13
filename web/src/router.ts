import { createRouter, createWebHashHistory } from 'vue-router'

const router = createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/', redirect: '/overview' },
    {
      path: '/overview',
      name: 'overview',
      component: () => import('./views/OverviewView.vue'),
    },
    {
      path: '/components',
      name: 'components',
      component: () => import('./views/ComponentsView.vue'),
    },
    { path: '/logs', name: 'logs', component: () => import('./views/LogsView.vue') },
    {
      path: '/purchases',
      name: 'purchases',
      component: () => import('./views/PurchasesView.vue'),
    },
    {
      path: '/projects',
      name: 'projects',
      component: () => import('./views/ProjectsView.vue'),
    },
    {
      path: '/projects/:id',
      name: 'project-detail',
      component: () => import('./views/ProjectDetailView.vue'),
    },
    {
      path: '/settings',
      name: 'settings',
      component: () => import('./views/SettingsView.vue'),
    },
    { path: '/backup', name: 'backup', component: () => import('./views/BackupView.vue') },
    { path: '/:pathMatch(.*)*', redirect: '/overview' },
  ],
})

export default router
