import { createRouter, createWebHistory } from 'vue-router'
import { loadUser } from './auth'
import LoginView from './views/LoginView.vue'
import BookingView from './views/BookingView.vue'
import AdminView from './views/AdminView.vue'

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', component: BookingView, meta: { auth: true } },
    { path: '/login', component: LoginView },
    { path: '/admin', component: AdminView, meta: { auth: true, admin: true } },
  ],
})

router.beforeEach(async (to) => {
  const user = await loadUser()
  if (to.meta.auth && !user) return { path: '/login', query: { redirect: to.fullPath } }
  if (to.meta.admin && user?.role !== 'ADMIN') return '/'
  if (to.path === '/login' && user) return '/'
})
