export interface User { id: string; email: string; name: string; picture?: string; role: 'USER' | 'ADMIN' }
export interface Showtime { id: string; movie: string; theater: string; startsAt: string; price: number; createdAt: string }
export interface Seat { id: string; row: string; number: number; status: 'AVAILABLE' | 'LOCKED' | 'BOOKED'; lockedByMe?: boolean; expiresAt?: string }
export interface Hold { id: string; userId: string; showtimeId: string; seatId: string; expiresAt: string }
export interface Booking { id: string; userId: string; userEmail: string; showtimeId: string; movie: string; seatId: string; amount: number; status: string; paymentRef: string; bookedAt: string }
export interface AuditLog { id: string; type: string; userId?: string; showtimeId?: string; seatId?: string; message: string; createdAt: string }
export interface SeatEvent { type: string; showtimeId: string; seatId: string; status: Seat['status']; expiresAt?: string }
