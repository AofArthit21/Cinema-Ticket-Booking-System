<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api } from '../api'
import type { Booking, Hold, Seat, SeatEvent, Showtime } from '../types'

const showtimes = ref<Showtime[]>([])
const selectedShowtimeId = ref('')
const seats = ref<Seat[]>([])
const hold = ref<Hold | null>(null)
const loading = ref(true)
const actionBusy = ref(false)
const error = ref('')
const success = ref<Booking | null>(null)
const now = ref(Date.now())
let socket: WebSocket | null = null
let reconnectTimer: number | undefined
let clock: number | undefined

const showtime = computed(() => showtimes.value.find(item => item.id === selectedShowtimeId.value))
const selectedSeat = computed(() => seats.value.find(seat => seat.id === hold.value?.seatId))
const secondsLeft = computed(() => Math.max(0, Math.ceil(((hold.value ? new Date(hold.value.expiresAt).getTime() : 0) - now.value) / 1000)))
const countdown = computed(() => `${String(Math.floor(secondsLeft.value / 60)).padStart(2, '0')}:${String(secondsLeft.value % 60).padStart(2, '0')}`)

onMounted(async () => {
  clock = window.setInterval(() => now.value = Date.now(), 1000)
  try {
    const result = await api<{ showtimes: Showtime[] }>('/showtimes')
    showtimes.value = result.showtimes
    selectedShowtimeId.value = result.showtimes[0]?.id || ''
  } catch (cause) { showError(cause) } finally { loading.value = false }
})

onBeforeUnmount(() => { socket?.close(); clearTimeout(reconnectTimer); clearInterval(clock) })

watch(selectedShowtimeId, async id => {
  if (!id) return
  success.value = null
  restoreHold(id)
  await loadSeats()
  connectSocket(id)
})

watch(secondsLeft, value => {
  if (value === 0 && hold.value) {
    localStorage.removeItem(holdKey(hold.value.showtimeId))
    hold.value = null
    void loadSeats()
  }
})

async function loadSeats() {
  try {
    const result = await api<{ seats: Seat[] }>(`/showtimes/${selectedShowtimeId.value}/seats`)
    seats.value = result.seats
    if (hold.value) {
      const mine = seats.value.find(seat => seat.id === hold.value?.seatId)
      if (!mine?.lockedByMe) clearHold()
    }
  } catch (cause) { showError(cause) }
}

function connectSocket(showtimeId: string) {
  socket?.close()
  clearTimeout(reconnectTimer)
  const protocol = location.protocol === 'https:' ? 'wss' : 'ws'
  socket = new WebSocket(`${protocol}://${location.host}/api/ws/showtimes/${showtimeId}`)
  socket.onmessage = message => applyEvent(JSON.parse(message.data) as SeatEvent)
  socket.onclose = () => {
    if (selectedShowtimeId.value === showtimeId) reconnectTimer = window.setTimeout(() => connectSocket(showtimeId), 1500)
  }
}

function applyEvent(event: SeatEvent) {
  const seat = seats.value.find(item => item.id === event.seatId)
  if (!seat) return
  seat.status = event.status
  seat.expiresAt = event.expiresAt
  seat.lockedByMe = event.status === 'LOCKED' && hold.value?.seatId === event.seatId
  if (event.status !== 'LOCKED' && hold.value?.seatId === event.seatId) clearHold()
}

async function selectSeat(seat: Seat) {
  if (seat.status !== 'AVAILABLE' || actionBusy.value) return
  actionBusy.value = true
  error.value = ''
  try {
    if (hold.value) await releaseCurrent()
    const result = await api<{ hold: Hold }>(`/showtimes/${selectedShowtimeId.value}/seats/${seat.id}/lock`, { method: 'POST' })
    hold.value = result.hold
    localStorage.setItem(holdKey(selectedShowtimeId.value), JSON.stringify(result.hold))
    seat.status = 'LOCKED'; seat.lockedByMe = true; seat.expiresAt = result.hold.expiresAt
  } catch (cause) { showError(cause); await loadSeats() } finally { actionBusy.value = false }
}

async function releaseCurrent() {
  if (!hold.value) return
  const current = hold.value
  await api(`/showtimes/${current.showtimeId}/seats/${current.seatId}/lock?hold_id=${encodeURIComponent(current.id)}`, { method: 'DELETE' })
  clearHold()
}

async function release() {
  actionBusy.value = true
  try { await releaseCurrent() } catch (cause) { showError(cause) } finally { actionBusy.value = false; await loadSeats() }
}

async function confirm() {
  if (!hold.value) return
  actionBusy.value = true
  error.value = ''
  try {
    const result = await api<{ booking: Booking }>('/bookings/confirm', {
      method: 'POST', body: JSON.stringify({ showtimeId: hold.value.showtimeId, seatId: hold.value.seatId, holdId: hold.value.id }),
    })
    success.value = result.booking
    clearHold()
    await loadSeats()
  } catch (cause) { showError(cause); await loadSeats() } finally { actionBusy.value = false }
}

function restoreHold(id: string) {
  try {
    const saved = JSON.parse(localStorage.getItem(holdKey(id)) || 'null') as Hold | null
    hold.value = saved && new Date(saved.expiresAt).getTime() > Date.now() ? saved : null
  } catch { hold.value = null }
}
function clearHold() { if (hold.value) localStorage.removeItem(holdKey(hold.value.showtimeId)); hold.value = null }
function holdKey(id: string) { return `cinema-hold:${id}` }
function showError(cause: unknown) { error.value = cause instanceof Error ? cause.message : 'เกิดข้อผิดพลาด กรุณาลองใหม่' }
function formatDate(value: string) { return new Intl.DateTimeFormat('th-TH', { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(value)) }
</script>

<template>
  <section class="booking-page">
    <div class="page-heading">
      <div><p class="eyebrow">NOW SHOWING</p><h1>เลือกที่นั่งของคุณ</h1></div>
      <label class="showtime-picker">รอบฉาย<select v-model="selectedShowtimeId"><option v-for="item in showtimes" :key="item.id" :value="item.id">{{ item.movie }} · {{ formatDate(item.startsAt) }}</option></select></label>
    </div>
    <div v-if="showtime" class="movie-strip card">
      <div class="poster">{{ showtime.movie.slice(0, 1) }}</div>
      <div><p class="eyebrow">{{ showtime.theater }}</p><h2>{{ showtime.movie }}</h2><p>{{ formatDate(showtime.startsAt) }} · ฿{{ showtime.price.toLocaleString() }} / ที่นั่ง</p></div>
      <span class="live-pill"><i></i> LIVE</span>
    </div>
    <div v-if="loading" class="empty">กำลังโหลดรอบฉาย…</div>
    <div v-else class="booking-grid">
      <div class="seat-panel card">
        <div class="screen"><span>SCREEN</span></div>
        <div class="seat-map">
          <button v-for="seat in seats" :key="seat.id" class="seat" :class="[seat.status.toLowerCase(), { mine: seat.lockedByMe }]" :disabled="seat.status !== 'AVAILABLE' || actionBusy" :title="`${seat.id}: ${seat.status}`" @click="selectSeat(seat)"><span>{{ seat.id }}</span></button>
        </div>
        <div class="legend"><span><i class="available"></i>ว่าง</span><span><i class="locked"></i>กำลังถูกเลือก</span><span><i class="mine"></i>ที่นั่งของคุณ</span><span><i class="booked"></i>จองแล้ว</span></div>
      </div>
      <aside class="summary card">
        <p class="eyebrow">BOOKING SUMMARY</p><h2>สรุปการจอง</h2>
        <div v-if="hold && selectedSeat" class="hold-detail">
          <div class="seat-ticket"><small>SEAT</small><strong>{{ selectedSeat.id }}</strong></div>
          <div><b>{{ showtime?.movie }}</b><p>{{ showtime?.theater }}</p></div>
          <div class="countdown"><small>เวลาที่เหลือ</small><strong>{{ countdown }}</strong></div>
          <div class="price"><span>ยอดชำระ (Mock)</span><strong>฿{{ showtime?.price.toLocaleString() }}</strong></div>
          <button class="primary" :disabled="actionBusy || secondsLeft === 0" @click="confirm">ยืนยันและชำระเงิน</button>
          <button class="ghost full" :disabled="actionBusy" @click="release">ปล่อยที่นั่ง</button>
        </div>
        <div v-else class="empty-summary"><span>⌁</span><p>เลือกที่นั่งว่างจากแผนผัง<br />ระบบจะล็อกไว้ให้ 5 นาที</p></div>
        <p v-if="error" class="error">{{ error }}</p>
      </aside>
    </div>
    <div v-if="success" class="success-toast"><strong>จองสำเร็จ</strong><span>{{ success.movie }} · ที่นั่ง {{ success.seatId }}</span><button @click="success = null">×</button></div>
  </section>
</template>
