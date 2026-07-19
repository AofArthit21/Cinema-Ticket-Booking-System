# Cinema Ticket Booking System

ระบบจองตั๋วภาพยนตร์ตาม take-home assignment โดยเน้น correctness เมื่อผู้ใช้หลายคนแย่งที่นั่งเดียวกัน ระบบใช้ Go (Gin), Vue 3 + TypeScript, MongoDB, Redis Distributed Lock, WebSocket, Apache Kafka, Google OAuth 2.0 และ Docker Compose

## Quick start

ต้องมี Docker Desktop จากนั้นรันคำสั่งเดียวที่ root ของ repository:

```bash
docker compose up --build
```

เปิด [http://localhost:3000](http://localhost:3000)

- ทดสอบได้ทันทีด้วยปุ่ม `เข้าเป็น User` หรือ `เข้าเป็น Admin` เพราะ compose เปิด local dev auth ไว้
- การใช้ Google จริงให้ copy `.env.example` เป็น `.env`, ใส่ credentials และตั้ง redirect URI เป็น `http://localhost:3000/api/auth/google/callback`
- ต้องตั้ง `DEV_AUTH_ENABLED=false`, ใช้ `JWT_SECRET` แบบสุ่มที่แข็งแรง และ `COOKIE_SECURE=true` เมื่อ deploy ผ่าน HTTPS

ข้อมูลตัวอย่างมี 2 รอบฉาย รอบละ 40 ที่นั่ง ระบบ seed เฉพาะเมื่อ collection `showtimes` ยังว่าง

## 1. System Architecture

```mermaid
flowchart LR
    U["Browser / Vue 3"] -->|"REST + HttpOnly session"| N["Nginx"]
    U <-->|"WebSocket seat events"| N
    N --> G["Go / Gin API"]
    G -->|"users, showtimes, bookings, audit"| M[("MongoDB")]
    G -->|"SET NX PX / Lua owner check"| R[("Redis")]
    G -->|"booking.succeeded"| K[("Apache Kafka")]
    K --> C["Async audit + mock notification consumer"]
    C --> M
    G --> W["WebSocket Hub"]
    W --> N
    O["Google OAuth 2.0"] --> G
```

ส่วนประกอบอยู่ใน directory ดังนี้:

```text
backend/
  cmd/server/          application bootstrap และ routes
  internal/auth/       Google OAuth, JWT cookie, role middleware
  internal/service/    booking/lock invariant และ expiry listener
  internal/store/      MongoDB repository, index, seed
  internal/messaging/  Kafka producer/consumer
  internal/realtime/   WebSocket hub
frontend/
  src/views/           Login, Booking, Admin
  src/                 typed API/auth/router/shared styles
postman/               Postman collection
docker-compose.yml     ทั้งระบบและ health checks
```

## 2. Tech Stack Overview

| Layer | Technology | หน้าที่ |
|---|---|---|
| Backend | Go 1.23, Gin | REST API, auth middleware, booking orchestration |
| Frontend | Vue 3, TypeScript, Vite | User seat map และ Admin Dashboard |
| Database | MongoDB 8 | users, showtimes, bookings, audit logs |
| Distributed lock | Redis 7 | exclusive seat lease 5 นาที และ expiry event |
| Realtime | Gorilla WebSocket | broadcast `LOCKED`, `AVAILABLE`, `BOOKED` |
| Message queue | Apache Kafka 4.3 (KRaft) | durable async `booking.succeeded` pipeline |
| Auth | Google OAuth 2.0 + signed JWT cookie | identity และ USER/ADMIN authorization |
| Deployment | Docker, Docker Compose, Nginx | one-command local environment |

## 3. Booking Flow

```mermaid
sequenceDiagram
    participant A as User A
    participant B as User B
    participant API as Gin API
    participant R as Redis
    participant M as MongoDB
    participant K as Kafka
    participant WS as WebSocket clients

    A->>API: POST lock show-1/A1
    API->>M: Is A1 already booked?
    API->>R: SET cinema:lock:show-1:A1 hold-json NX PX 300000
    R-->>API: OK
    API->>M: Re-check booked after acquiring lock
    API-->>WS: A1 = LOCKED, expiresAt
    B->>API: POST lock show-1/A1
    API->>R: SET ... NX
    R-->>API: nil
    API-->>B: 409 seat is unavailable
    A->>API: POST bookings/confirm + holdId
    API->>R: Lua compare owner + extend only if TTL under 30s
    API->>M: INSERT booking
    Note over M: Unique(showtime_id, seat_id)
    API->>R: Lua compare-and-delete
    API-->>WS: A1 = BOOKED
    API->>K: booking.succeeded
    API-->>A: 201 booking
    K->>M: BOOKING_SUCCESS audit + mock notification
```

ทีละขั้น:

1. Client โหลด seat map จาก MongoDB (ข้อมูล booked) และ Redis (ข้อมูล lock ปัจจุบัน)
2. เมื่อเลือกที่นั่ง API ตรวจว่าที่นั่งมีจริงและยังไม่ booked
3. API ขอ Redis lock ด้วยคำสั่ง atomic `SET key value NX PX 300000`
4. หลังได้ lock จะ re-check MongoDB เพื่อปิดช่องว่างระหว่างการตรวจครั้งแรกกับการได้ lock
5. ส่งสถานะ `LOCKED` พร้อม `expiresAt` ผ่าน WebSocket ทุก client ในรอบฉายเดียวกัน
6. การยืนยัน mock payment ต้องส่ง `holdId`; API ตรวจทั้ง hold ID และ user ID
7. ก่อน insert จะใช้ Lua ตรวจ ownership แบบ atomic และต่อ TTL ให้เหลืออย่างน้อย 30 วินาที เผื่อ commit ที่ boundary ของ TTL
8. Insert booking ใน MongoDB ซึ่งมี unique compound index เป็น final guard
9. ลบ lock ด้วย compare-and-delete Lua เท่านั้น จึงไม่สามารถลบ lock ใหม่ของคนอื่นได้
10. Broadcast `BOOKED` แล้วส่ง event เข้า Kafka; consumer สร้าง audit และ mock email notification แบบ async

หากไม่ชำระใน 5 นาที Redis ลบ key โดย TTL อัตโนมัติ Backend subscribe key-expiry event เพื่อ broadcast `AVAILABLE` และบันทึก `BOOKING_TIMEOUT` + `SEAT_RELEASED` ผู้ใช้รายอื่นจึงเลือกต่อได้

## 4. Redis Lock Strategy

Key คือ `cinema:lock:{showtime_id}:{seat_id}` และ value เป็น JSON ที่มี `holdId`, `userId`, `showtimeId`, `seatId`, `expiresAt`

เหตุผลที่เลือก lease per seat:

- granular: คนละที่นั่งทำงานพร้อมกันได้ ไม่เกิด global bottleneck
- atomic acquire: `SET NX PX` เป็นคำสั่งเดียว จึงมีผู้ชนะเพียงรายเดียวแม้ยิงพร้อมกันข้ามหลาย process
- bounded: process crash ไม่ทำให้ lock ค้าง เพราะ Redis เป็นผู้บังคับ TTL
- ownership-safe: release/confirm ใช้ Lua เปรียบเทียบ value ก่อนแก้ key ป้องกัน client เก่าลบ lock รุ่นใหม่
- durable invariant: Redis เป็น coordination layer ไม่ใช่ source of truth; unique index `(showtime_id, seat_id)` ใน MongoDB ห้าม double booking แม้เกิด failure ที่ขอบ TTL

การใช้ Redlock ไม่จำเป็นสำหรับโจทย์/compose นี้เพราะมี Redis node เดียว หาก production ต้องทน Redis node failure ควรเลือก Redis deployment ที่มี HA และทบทวน consistency model ตาม failure budget แทนการเพิ่ม algorithm โดยไม่มี operational guarantee

## 5. Message Queue Use Case

Kafka ไม่ได้วางไว้เฉย ๆ เมื่อ booking บันทึกสำเร็จ API produce event `booking.succeeded` ลง topic `booking.events` จริง จากนั้น consumer group `cinema-audit-consumer` ทำงานสองอย่าง:

1. บันทึก `BOOKING_SUCCESS` audit log
2. จำลองส่ง email notification โดยบันทึก metadata `notification: mock-email`

Consumer commit offset หลังเขียน MongoDB สำเร็จเท่านั้น จึงเป็น at-least-once delivery และใช้ audit ID `booking-success:{bookingId}` แบบ deterministic เพื่อให้ handler idempotent เมื่อ Kafka redeliver

## 6. Authentication & Security

- Google OAuth ใช้ authorization-code flow และ random `state` cookie ป้องกัน login CSRF
- ดึง identity จาก Google OpenID userinfo และรับเฉพาะ email ที่ verified
- Session เป็น JWT แบบ HMAC มี issuer/expiry อยู่ใน `HttpOnly`, `SameSite=Lax` cookie
- email ใน `ADMIN_EMAILS` จะได้ role `ADMIN`; ที่เหลือเป็น `USER`
- `/api/admin/*` บังคับ auth และ `RequireAdmin` ที่ server ไม่พึ่งการซ่อนเมนูหน้าเว็บ
- ไม่มี config สำคัญ hardcode ใน source; compose รับค่าจาก `.env`
- Dev login ถูก gate ด้วย `DEV_AUTH_ENABLED` และมีไว้ให้ reviewer รันระบบโดยไม่ต้องถือ Google secret เท่านั้น

สำหรับ production ควรเพิ่ม TLS, secret manager, CSRF token สำหรับ state-changing endpoints, OAuth token/session revocation, rate limit และ Kafka/Redis/Mongo authentication

## 7. API Summary

| Method | Endpoint | Role | Description |
|---|---|---|---|
| GET | `/api/auth/google` | Public | เริ่ม Google OAuth |
| GET | `/api/auth/google/callback` | Public | OAuth callback |
| POST | `/api/auth/dev-login` | Local only | reviewer login |
| GET | `/api/auth/me` | USER/ADMIN | current session |
| GET | `/api/showtimes` | USER/ADMIN | รอบฉายทั้งหมด |
| GET | `/api/showtimes/:id/seats` | USER/ADMIN | realtime-ready seat map |
| POST | `/api/showtimes/:id/seats/:seat/lock` | USER/ADMIN | acquire 5-minute lock |
| DELETE | `/api/showtimes/:id/seats/:seat/lock?hold_id=...` | owner | release owned lock |
| POST | `/api/bookings/confirm` | lock owner | mock payment + booking |
| GET | `/api/bookings/mine` | USER/ADMIN | booking ของตน |
| GET | `/api/ws/showtimes/:id` | USER/ADMIN | WebSocket seat events |
| GET | `/api/admin/bookings` | ADMIN | bookings; filter `showtime_id`, `user_id` |
| GET | `/api/admin/audit-logs` | ADMIN | audit; filter `type` |

Postman collection อยู่ที่ `postman/Cinema-Booking.postman_collection.json` โดย Postman cookie jar จะเก็บ session จาก dev login ให้อัตโนมัติ

## 8. Tests and Validation

```bash
cd backend
go test -race ./...

cd ../frontend
npm install
npm run build

cd ..
docker compose config
docker compose up --build
```

`booking_test.go` ปล่อย goroutine 30 ตัวแย่ง `show-1/A1` พร้อมกันบน Redis-compatible server และ assert ว่ามีผู้ได้ lock เพียง 1 คน ส่วน MongoDB unique index ป้องกัน invariant ซ้ำอีกชั้นใน runtime

Manual concurrency test: เปิด browser สองหน้าต่าง (หรือ incognito) ด้วย user คนละคน เลือกที่นั่งเดียวกัน หน้าแรกจะได้ lock ส่วนอีกหน้าจะเห็น `LOCKED` ทันทีและ API ตอบ 409 หากยิงซ้ำ

## 9. Assumptions & Trade-offs

- Payment เป็น mock ตามโจทย์: การเรียก confirm ถือว่าชำระสำเร็จ
- ใช้หนึ่ง backend instance ใน compose ดังนั้น WebSocket hub เป็น in-memory หาก scale หลาย instance ต้องเพิ่ม cross-instance fan-out (เช่น Redis Pub/Sub สำหรับ transient seat signal หรือ Kafka consumer ต่อ instance) และ sticky connection ไม่ใช่ข้อบังคับ
- MongoDB เป็น source of truth ของ booking; Redis restart จะเสีย hold ที่กำลังดำเนินการ แต่ไม่เสีย booking และไม่ทำให้ double booking
- Redis keyspace expiry notification เป็น best-effort สำหรับ audit/realtime หาก backend down ตอนหมดอายุ lock ยังคงถูกปล่อยอย่างถูกต้อง และ client จะ reconcile จาก seat-map เมื่อ reconnect แต่ timeout audit อาจหาย ควรใช้ durable delay queue/sweeper ใน production
- การเขียน MongoDB แล้ว publish Kafka ยังเป็น dual-write; ถ้า Kafka down booking สำเร็จแต่ event อาจหาย ระบบบันทึก `SYSTEM_ERROR` ไว้ สำหรับ production ควรใช้ transactional outbox + relay เพื่อรับประกัน event publication
- Kafka/Mongo/Redis ใช้ single node เพื่อให้ reviewer รันง่าย ไม่ใช่ topology สำหรับ high availability
- Audit query และ booking query จำกัด 200 รายการล่าสุด; production ควรใช้ cursor pagination

## 10. Reset local data

```bash
docker compose down -v
```

คำสั่งนี้ลบ MongoDB, Redis และ Kafka volume ของ local project ทั้งหมด
