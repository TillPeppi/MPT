-- Kunden-Akten (Admin) und Kundenbereich (WP3). Alle Namen beginnen mit "Mem", damit sie
-- nicht mit Abfragen anderer Bereiche kollidieren.

-- name: MemLockMember :one
-- Kunde sperren (serialisiert Änderungen an einer Akte); sql.ErrNoRows = nicht vorhanden.
SELECT * FROM members WHERE id = $1 FOR UPDATE;

-- name: MemGetMember :one
SELECT * FROM members WHERE id = $1;

-- name: MemInsertMember :one
INSERT INTO members (email, name, phone, birthday, goal, active, tariff, groups,
                     trial_start, trial_end, next_measurement_due, notes)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id;

-- name: MemUpdateMember :exec
UPDATE members
   SET email = $2, name = $3, phone = $4, birthday = $5, goal = $6, active = $7, tariff = $8, groups = $9,
       trial_start = $10, trial_end = $11, next_measurement_due = $12, notes = $13
 WHERE id = $1;

-- name: MemDeleteMember :execrows
DELETE FROM members WHERE id = $1;

-- name: MemListMembers :many
SELECT * FROM members ORDER BY lower(name), id;

-- name: MemDeleteSessions :exec
DELETE FROM member_sessions WHERE member_id = $1;

-- name: MemScrubNewsAudience :exec
-- Gelöschten Kunden aus Zielgruppen entfernen (News, Kursbeschränkungen).
UPDATE news SET member_ids = array_remove(member_ids, @member_id::text) WHERE @member_id::text = ANY(member_ids);

-- name: MemScrubCourseAudience :exec
UPDATE courses SET allowed_member_ids = array_remove(allowed_member_ids, @member_id::text)
 WHERE @member_id::text = ANY(allowed_member_ids);

-- name: MemScrubParticipants :exec
-- Als weitere Person in fremden Buchungen eingetragen: Verweis und Name entfernen.
UPDATE bookings b
   SET participants = (
         SELECT COALESCE(jsonb_agg(CASE WHEN t.p->>'memberId' = @member_id::text
                                        THEN jsonb_build_object('name', 'Gelöschter Kunde') ELSE t.p END ORDER BY t.ord), '[]'::jsonb)
           FROM jsonb_array_elements(b.participants) WITH ORDINALITY AS t(p, ord))
 WHERE b.participants @> jsonb_build_array(jsonb_build_object('memberId', @member_id::text));

-- Teilgenommen-Zählung (Konzept 04.12.2026): gebuchte Einheit gilt, wenn sie vorbei ist und nicht als
-- "nicht erschienen" markiert wurde; eine späte Absage zählt als teilgenommen; dazu alle Trainingslogs.

-- name: MemLastSessions :many
SELECT x.member_id::text AS member_id, max(x.d)::date AS last_date
  FROM (
    SELECT b.member_id, b.date AS d FROM bookings b
     WHERE b.member_id IS NOT NULL AND b.date <= @today::date
       AND ((b.status = 'booked' AND b.attended IS DISTINCT FROM false
             AND (b.date + b.start_time) AT TIME ZONE @tz::text <= @now::timestamptz)
         OR (b.status = 'cancelled' AND b.late_cancel))
    UNION ALL
    SELECT p.member_id, l.date FROM training_logs l JOIN plans p ON p.id = l.plan_id WHERE l.date <= @today::date
  ) x
 GROUP BY x.member_id;

-- name: MemSessionDays :many
SELECT d::date AS day FROM (
    SELECT b.date AS d FROM bookings b
     WHERE b.member_id = @member_id::text AND b.date BETWEEN @from_date::date AND @to_date::date
       AND ((b.status = 'booked' AND b.attended IS DISTINCT FROM false
             AND (b.date + b.start_time) AT TIME ZONE @tz::text <= @now::timestamptz)
         OR (b.status = 'cancelled' AND b.late_cancel))
    UNION
    SELECT l.date FROM training_logs l JOIN plans p ON p.id = l.plan_id
     WHERE p.member_id = @member_id::text AND l.date BETWEEN @from_date::date AND @to_date::date
  ) x
 ORDER BY 1;

-- name: MemListBookingsSince :many
SELECT * FROM bookings WHERE member_id = @member_id::text AND date >= @since::date
 ORDER BY date, start_time, created_at, id;

-- name: MemListBookingsAll :many
SELECT * FROM bookings WHERE member_id = @member_id::text
 ORDER BY date DESC, start_time DESC, created_at DESC, id;

-- name: MemListAppointments :many
SELECT * FROM appointments WHERE member_id = @member_id::text ORDER BY created_at DESC, id;

-- name: MemListOrders :many
SELECT * FROM orders WHERE member_id = @member_id::text ORDER BY created_at DESC, id;

-- name: MemListOrderItems :many
SELECT * FROM order_items WHERE order_id = ANY(@order_ids::text[]) ORDER BY order_id, pos;

-- name: MemListNews :many
-- Veröffentlichte News, die für diesen Kunden bestimmt sind.
SELECT * FROM news
 WHERE publish_at <= @now::timestamptz
   AND (audience = 'all'
        OR (audience = 'group' AND groups && @groups::text[])
        OR (audience = 'members' AND @member_id::text = ANY(member_ids)))
 ORDER BY publish_at DESC, id;

-- name: MemListNotifications :many
SELECT kind, created_at, sent_at FROM notifications WHERE member_id = @member_id::text ORDER BY created_at, id;

-- Dashboard

-- name: MemDashCourses :many
SELECT id, start_time, title, trainer, spots FROM courses WHERE day = @weekday::smallint ORDER BY start_time, id;

-- name: MemDashCounts :many
SELECT course_id, count(*) FILTER (WHERE status = 'booked')::int AS booked,
       count(*) FILTER (WHERE status = 'waitlist')::int AS waitlist
  FROM bookings WHERE date = @day::date GROUP BY course_id;

-- name: MemDashOverrides :many
SELECT course_id, spots FROM slot_overrides WHERE date = @day::date;

-- name: MemDashOpenAppointments :many
SELECT * FROM appointments WHERE status = 'requested' ORDER BY created_at, id;

-- name: MemDashNewOrders :many
SELECT * FROM orders WHERE status = 'neu' ORDER BY created_at, id;

-- name: MemDashMeasurementsDue :many
SELECT id, name, next_measurement_due FROM members
 WHERE active AND next_measurement_due IS NOT NULL AND next_measurement_due <= @until::date
 ORDER BY next_measurement_due, name, id;
