import { reactive } from 'vue'
import { api, ApiError } from './api'
import type { User } from './types'

export const authState = reactive<{ user: User | null; loaded: boolean }>({ user: null, loaded: false })

export async function loadUser(force = false) {
  if (authState.loaded && !force) return authState.user
  try {
    const result = await api<{ user: User }>('/auth/me')
    authState.user = result.user
  } catch (error) {
    if (!(error instanceof ApiError) || error.status !== 401) console.error(error)
    authState.user = null
  } finally {
    authState.loaded = true
  }
  return authState.user
}

export async function logout() {
  await api('/auth/logout', { method: 'POST' })
  authState.user = null
  authState.loaded = true
}
