import { createRouter, createWebHistory } from 'vue-router'
import { routes } from './routes'
import { createAuthGuard } from './guard'

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior(_to, _from, savedPosition) {
    if (savedPosition) return savedPosition
    return { top: 0 }
  }
})

router.beforeEach(createAuthGuard(router))

export default router
