-- Check-in/Auschecken und Stationen.

-- name: CkStationByHash :one
SELECT * FROM checkin_stations WHERE token_hash = $1 AND active;

-- name: CkTouchStation :exec
UPDATE checkin_stations SET last_used_at = now() WHERE id = $1;

-- name: CkListStations :many
SELECT * FROM checkin_stations ORDER BY lower(name), id;

-- name: CkInsertStation :one
INSERT INTO checkin_stations (name, token_hash) VALUES ($1, $2) RETURNING *;

-- name: CkUpdateStation :one
UPDATE checkin_stations SET name = $2, active = $3, token_hash = $4 WHERE id = $1 RETURNING *;

-- name: CkGetStation :one
SELECT * FROM checkin_stations WHERE id = $1 FOR UPDATE;

-- name: CkOpenCheckin :one
-- Offener Check-in eines Kunden (gesperrt; abgelaufene schliesst der Aufrufer mit CkAutoClose).
SELECT * FROM checkins WHERE member_id = $1 AND checked_out_at IS NULL FOR UPDATE;

-- name: CkOpenCheckinRead :one
SELECT * FROM checkins WHERE member_id = $1 AND checked_out_at IS NULL;

-- name: CkInsertCheckin :one
-- Zeitpunkte kommen aus Go (Server-Uhr), damit Ablauf, Tagesliste und Tests dieselbe Uhr nutzen.
INSERT INTO checkins (member_id, station_id, source, checked_in_at)
VALUES (@member_id::text, sqlc.narg('station_id'), @source::text, @at::timestamptz) RETURNING *;

-- name: CkCheckout :exec
UPDATE checkins SET checked_out_at = @at::timestamptz, out_source = @out_source::text
 WHERE id = @id::text AND checked_out_at IS NULL;

-- name: CkAutoClose :exec
-- Abgelaufenen Check-in schliessen: Ende = Beginn + Hoechstdauer (nicht 'jetzt', sonst zaehlt die Zeit falsch).
UPDATE checkins SET checked_out_at = checked_in_at + make_interval(hours => @hours::int), out_source = 'auto'
 WHERE id = @id::text AND checked_out_at IS NULL;

-- name: CkCloseStale :execrows
-- Hintergrundjob: alle abgelaufenen offenen Check-ins schliessen.
UPDATE checkins SET checked_out_at = checked_in_at + make_interval(hours => @hours::int), out_source = 'auto'
 WHERE checked_out_at IS NULL AND checked_in_at + make_interval(hours => @hours::int) < @now::timestamptz;

-- name: CkListDay :many
-- Check-ins, die an einem Tag (Studio-Zeitzone, Grenzen vom Aufrufer) begonnen haben; offene zuerst.
SELECT c.*, m.name AS member_name, s.name AS station_name
  FROM checkins c
  JOIN members m ON m.id = c.member_id
  LEFT JOIN checkin_stations s ON s.id = c.station_id
 WHERE c.checked_in_at >= @from_ts::timestamptz AND c.checked_in_at < @to_ts::timestamptz
 ORDER BY (c.checked_out_at IS NULL) DESC, c.checked_in_at DESC;

-- name: CkDeleteOld :execrows
-- Datensparsamkeit: Check-ins nach 13 Monaten löschen.
DELETE FROM checkins WHERE checked_in_at < now() - interval '13 months';

-- name: MemSetSelfTracking :exec
UPDATE members SET self_tracking = $2 WHERE id = $1;

-- name: MemInsertMemberLog :one
INSERT INTO training_logs (plan_id, day_id, date, note, entered_by) VALUES ($1, $2, $3, $4, 'member') RETURNING id;

-- name: MemGetOwnLog :one
-- Log eines Kunden (über den Plan), für Ändern/Löschen im Kundenbereich.
SELECT l.* FROM training_logs l JOIN plans p ON p.id = l.plan_id WHERE l.id = $1 AND p.member_id = $2;
