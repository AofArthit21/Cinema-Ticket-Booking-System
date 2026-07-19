<script setup lang="ts">
import { ref } from 'vue'
import { api } from '../api'
import { authState } from '../auth'
import { useRouter } from 'vue-router'
import type { User } from '../types'

const router = useRouter()
const busy = ref(false)
const error = ref('')

async function devLogin(role: 'USER' | 'ADMIN') {
  busy.value = true
  error.value = ''
  try {
    const result = await api<{ user: User }>('/auth/dev-login', {
      method: 'POST', body: JSON.stringify({ email: role === 'ADMIN' ? 'admin@local.test' : 'user@local.test', role }),
    })
    authState.user = result.user
    authState.loaded = true
    await router.push(role === 'ADMIN' ? '/admin' : '/')
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : 'เข้าสู่ระบบไม่สำเร็จ'
  } finally { busy.value = false }
}
</script>

<template>
  <section class="login-page">
    <div class="login-copy">
      <p class="eyebrow">REAL-TIME TICKET EXPERIENCE</p>
      <h1>ทุกที่นั่ง<br /><em>มีเพียงคนเดียว</em></h1>
      <p>เลือก ล็อก และยืนยันการจองได้อย่างมั่นใจ เห็นทุกการเปลี่ยนแปลงพร้อมกันแบบเรียลไทม์</p>
      <div class="feature-row"><span>Redis lock</span><span>Live seats</span><span>Secure booking</span></div>
    </div>
    <div class="login-card card">
      <span class="ticket-icon">◎</span>
      <h2>เข้าสู่ Orbit Cinema</h2>
      <p>ใช้บัญชี Google เพื่อเริ่มจองภาพยนตร์</p>
      <a class="button google" href="/api/auth/google"><span>G</span> ดำเนินการต่อด้วย Google</a>
      <div class="divider"><span>LOCAL DEMO</span></div>
      <div class="demo-actions">
        <button class="secondary" :disabled="busy" @click="devLogin('USER')">เข้าเป็น User</button>
        <button class="secondary" :disabled="busy" @click="devLogin('ADMIN')">เข้าเป็น Admin</button>
      </div>
      <p v-if="error" class="error">{{ error }}</p>
      <small class="notice">Local demo เปิดจาก DEV_AUTH_ENABLED เท่านั้น และต้องปิดใน production</small>
    </div>
  </section>
</template>
