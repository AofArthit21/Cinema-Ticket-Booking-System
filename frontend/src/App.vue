<script setup lang="ts">
import { authState, logout } from './auth'
import { useRouter } from 'vue-router'

const router = useRouter()
async function signOut() {
  await logout()
  await router.push('/login')
}
</script>

<template>
  <div class="app-shell">
    <header class="topbar">
      <RouterLink class="brand" to="/">
        <span class="brand-mark">O</span>
        <span><strong>ORBIT</strong><small>CINEMA</small></span>
      </RouterLink>
      <nav v-if="authState.user">
        <RouterLink to="/">จองที่นั่ง</RouterLink>
        <RouterLink v-if="authState.user.role === 'ADMIN'" to="/admin">Admin</RouterLink>
      </nav>
      <div v-if="authState.user" class="user-box">
        <img v-if="authState.user.picture" :src="authState.user.picture" alt="" />
        <span><b>{{ authState.user.name }}</b><small>{{ authState.user.role }}</small></span>
        <button class="ghost small" @click="signOut">ออกจากระบบ</button>
      </div>
    </header>
    <main><RouterView /></main>
  </div>
</template>
