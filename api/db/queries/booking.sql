-- Buchung & Termine (WP2). Alle Namen mit Präfix Bk, damit sie nicht mit anderen Bereichen kollidieren.

-- name: BkLockSlot :exec
-- Serialisiert alle Änderungen an einem Kurstermin (Buchen, Stornieren, Nachrücken, Plätze ändern) bis zum Ende der Transaktion.
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: BkListCourses :many
SELECT * FROM courses ORDER BY start_time, sort, id;

-- name: BkGetCourse :one
SELECT * FROM courses WHERE id = $1;

-- name: BkGetMember :one
SELECT * FROM members WHERE id = $1;

-- name: BkGetOverride :one
SELECT * FROM slot_overrides WHERE course_id = $1 AND date = $2;

-- name: BkListOverrides :many
SELECT * FROM slot_overrides WHERE date BETWEEN @from_date AND @to_date;

-- name: BkUpsertOverride :exec
INSERT INTO slot_overrides (course_id, date, spots) VALUES ($1, $2, $3)
ON CONFLICT (course_id, date) DO UPDATE SET spots = EXCLUDED.spots, updated_at = now();

-- name: BkDeleteOverride :exec
DELETE FROM slot_overrides WHERE course_id = $1 AND date = $2;

-- name: BkSlotCounts :many
SELECT course_id, date, status, count(*)::int AS n
FROM bookings
WHERE date BETWEEN @from_date AND @to_date AND status <> 'cancelled'
GROUP BY course_id, date, status;

-- name: BkMemberBookingsRange :many
SELECT * FROM bookings
WHERE member_id = @member_id AND date BETWEEN @from_date AND @to_date AND status <> 'cancelled';

-- name: BkCountBooked :one
SELECT count(*)::int FROM bookings WHERE course_id = $1 AND date = $2 AND status = 'booked';

-- name: BkListWaitlist :many
SELECT * FROM bookings WHERE course_id = $1 AND date = $2 AND status = 'waitlist' ORDER BY created_at, id;

-- name: BkGetActiveForMember :one
SELECT * FROM bookings
WHERE course_id = $1 AND date = $2 AND member_id = $3 AND status <> 'cancelled';

-- name: BkInsertBooking :one
INSERT INTO bookings (course_id, date, start_time, title, member_id, name, email, status, series_id, booked_by, created_at)
VALUES (@course_id, @date, @start_time, @title, @member_id, @name, @email, @status, @series_id, @booked_by, clock_timestamp())
RETURNING *;

-- name: BkGetBooking :one
SELECT * FROM bookings WHERE id = $1;

-- name: BkGetBookingForMember :one
SELECT * FROM bookings WHERE id = $1 AND member_id = $2;

-- name: BkListSeriesForMember :many
SELECT * FROM bookings
WHERE series_id = $1 AND member_id = $2 AND status <> 'cancelled'
ORDER BY date;

-- name: BkCancelBooking :exec
UPDATE bookings SET status = 'cancelled', cancelled_at = @cancelled_at, late_cancel = @late_cancel
WHERE id = @id AND status <> 'cancelled';

-- name: BkSetStatus :exec
UPDATE bookings SET status = $2 WHERE id = $1 AND status <> 'cancelled';

-- name: BkSetAttendance :exec
UPDATE bookings SET attended = $2 WHERE id = $1;

-- name: BkListWeekBookings :many
SELECT * FROM bookings
WHERE date BETWEEN @from_date AND @to_date AND status <> 'cancelled'
ORDER BY date, created_at, id;
