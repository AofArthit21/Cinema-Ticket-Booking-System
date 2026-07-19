<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { api } from '../api'
import type { AuditLog, Booking, Showtime } from '../types'

const bookings = ref<Booking[]>([])
const logs = ref<AuditLog[]>([])
const showtimes = ref<Showtime[]>([])
const showtimeFilter = ref('')
const userFilter = ref('')
const typeFilter = ref('')
const error = ref('')

onMounted(async () => {
  try {
    showtimes.value = (await api<{ showtimes: Showtime[] }>('/showtimes')).showtimes
    await Promise.all([loadBookings(), loadLogs()])
  } catch (cause) { error.value = cause instanceof Error ? cause.message : 'โหลดข้อมูลไม่สำเร็จ' }
})

async function loadBookings() {
  const query = new URLSearchParams()
  if (showtimeFilter.value) query.set('showtime_id', showtimeFilter.value)
  if (userFilter.value) query.set('user_id', userFilter.value)
  bookings.value = (await api<{ bookings: Booking[] }>(`/admin/bookings?${query}`)).bookings
}
async function loadLogs() {
  const query = typeFilter.value ? `?type=${encodeURIComponent(typeFilter.value)}` : ''
  logs.value = (await api<{ auditLogs: AuditLog[] }>(`/admin/audit-logs${query}`)).auditLogs
}
function date(value: string) { return new Intl.DateTimeFormat('th-TH', { dateStyle: 'short', timeStyle: 'medium' }).format(new Date(value)) }
</script>

<template>
  <section class="admin-page">
    <div class="page-heading"><div><p class="eyebrow">OPERATIONS</p><h1>Admin Dashboard</h1></div><span class="admin-badge">ADMIN ONLY</span></div>
    <p v-if="error" class="error">{{ error }}</p>
    <div class="metric-grid"><div class="metric card"><small>BOOKINGS</small><strong>{{ bookings.length }}</strong><span>รายการล่าสุด</span></div><div class="metric card"><small>REVENUE</small><strong>฿{{ bookings.reduce((sum, item) => sum + item.amount, 0).toLocaleString() }}</strong><span>Mock payment</span></div><div class="metric card"><small>AUDIT EVENTS</small><strong>{{ logs.length }}</strong><span>200 รายการล่าสุด</span></div></div>
    <div class="admin-section card">
      <div class="section-head"><div><p class="eyebrow">BOOKING RECORDS</p><h2>รายการจองทั้งหมด</h2></div><div class="filters"><select v-model="showtimeFilter" @change="loadBookings"><option value="">ทุกรอบฉาย</option><option v-for="item in showtimes" :key="item.id" :value="item.id">{{ item.movie }}</option></select><input v-model="userFilter" placeholder="กรองด้วย user_id" @keyup.enter="loadBookings" /><button class="secondary" @click="loadBookings">ค้นหา</button></div></div>
      <div class="table-wrap"><table><thead><tr><th>เวลา</th><th>ภาพยนตร์</th><th>ที่นั่ง</th><th>ผู้ใช้</th><th>ยอด</th><th>สถานะ</th></tr></thead><tbody><tr v-for="item in bookings" :key="item.id"><td>{{ date(item.bookedAt) }}</td><td>{{ item.movie }}<small>{{ item.showtimeId }}</small></td><td><b>{{ item.seatId }}</b></td><td>{{ item.userEmail }}<small>{{ item.userId }}</small></td><td>฿{{ item.amount.toLocaleString() }}</td><td><span class="status">{{ item.status }}</span></td></tr><tr v-if="!bookings.length"><td colspan="6" class="empty">ยังไม่มีรายการจอง</td></tr></tbody></table></div>
    </div>
    <div class="admin-section card">
      <div class="section-head"><div><p class="eyebrow">SYSTEM TRACE</p><h2>Audit Logs</h2></div><select v-model="typeFilter" @change="loadLogs"><option value="">ทุกเหตุการณ์</option><option>BOOKING_SUCCESS</option><option>BOOKING_TIMEOUT</option><option>SEAT_RELEASED</option><option>SYSTEM_ERROR</option></select></div>
      <div class="log-list"><div v-for="log in logs" :key="log.id" class="log-row"><span class="log-dot" :class="log.type.toLowerCase()"></span><div><b>{{ log.type }}</b><p>{{ log.message }}</p></div><span>{{ log.showtimeId }} {{ log.seatId }}</span><time>{{ date(log.createdAt) }}</time></div><div v-if="!logs.length" class="empty">ยังไม่มี audit log</div></div>
    </div>
  </section>
</template>
