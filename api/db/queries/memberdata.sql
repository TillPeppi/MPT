-- Pläne, Trainingslogs, Messungen, Check-ups, Recaps (WP3). Präfix "Mem" wie in members.sql.

-- name: MemListPlans :many
SELECT * FROM plans WHERE member_id = @member_id::text ORDER BY created_at, id;

-- name: MemGetPlan :one
SELECT * FROM plans WHERE id = @id::text AND member_id = @member_id::text;

-- name: MemInsertPlan :one
INSERT INTO plans (member_id, title, status, start_date, end_date, goal, note, days)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- name: MemUpdatePlan :exec
UPDATE plans SET title = $3, status = $4, start_date = $5, end_date = $6, goal = $7, note = $8, days = $9
 WHERE id = $1 AND member_id = $2;

-- name: MemDeletePlan :execrows
DELETE FROM plans WHERE id = @id::text AND member_id = @member_id::text;

-- name: MemListLogs :many
SELECT l.* FROM training_logs l JOIN plans p ON p.id = l.plan_id
 WHERE p.member_id = @member_id::text
 ORDER BY l.date, l.created_at, l.id;

-- name: MemListLogSets :many
SELECT s.* FROM log_sets s
  JOIN training_logs l ON l.id = s.log_id
  JOIN plans p ON p.id = l.plan_id
 WHERE p.member_id = @member_id::text
 ORDER BY s.log_id, s.exercise_id, s.set_no;

-- name: MemGetLog :one
-- Log nur, wenn er zu diesem Plan gehört (Plan gehört zum Kunden: vorher mit MemGetPlan geprüft).
SELECT * FROM training_logs WHERE id = @id::text AND plan_id = @plan_id::text;

-- name: MemInsertLog :one
INSERT INTO training_logs (plan_id, day_id, date, note) VALUES ($1, $2, $3, $4) RETURNING id;

-- name: MemUpdateLog :exec
UPDATE training_logs SET day_id = $2, date = $3, note = $4 WHERE id = $1;

-- name: MemDeleteLogSets :exec
DELETE FROM log_sets WHERE log_id = $1;

-- name: MemInsertLogSets :exec
-- sets: [{exercise_id, set_no, reps, kg, sec, m, kcal}] als JSON (nur ausgefüllte Werte sind gesetzt).
INSERT INTO log_sets (log_id, exercise_id, set_no, reps, kg, sec, m, kcal)
SELECT @log_id::text, u.exercise_id, u.set_no, u.reps, u.kg, u.sec, u.m, u.kcal
  FROM jsonb_to_recordset(@sets::jsonb)
       AS u(exercise_id text, set_no smallint, reps numeric, kg numeric, sec numeric, m numeric, kcal numeric);

-- name: MemDeleteLog :execrows
DELETE FROM training_logs l USING plans p
 WHERE l.id = @id::text AND l.plan_id = @plan_id::text AND p.id = l.plan_id AND p.member_id = @member_id::text;

-- name: MemListMeasurements :many
SELECT * FROM measurements WHERE member_id = @member_id::text ORDER BY date, created_at, id;

-- name: MemGetMeasurement :one
SELECT * FROM measurements WHERE id = @id::text AND member_id = @member_id::text;

-- name: MemInsertMeasurement :one
INSERT INTO measurements (member_id, date, weight, lean_mass, bodyfat, skinfolds, girths, note)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- name: MemUpdateMeasurement :exec
UPDATE measurements SET date = $3, weight = $4, lean_mass = $5, bodyfat = $6, skinfolds = $7, girths = $8, note = $9
 WHERE id = $1 AND member_id = $2;

-- name: MemDeleteMeasurement :execrows
DELETE FROM measurements WHERE id = @id::text AND member_id = @member_id::text;

-- name: MemListCheckups :many
SELECT * FROM checkups WHERE member_id = @member_id::text ORDER BY date DESC, created_at DESC, id;

-- name: MemGetCheckup :one
SELECT * FROM checkups WHERE id = @id::text AND member_id = @member_id::text;

-- name: MemInsertCheckup :one
INSERT INTO checkups (member_id, date, measurement_id, plan_id, screen, note)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id;

-- name: MemUpdateCheckup :exec
UPDATE checkups SET date = $3, measurement_id = $4, plan_id = $5, screen = $6, note = $7
 WHERE id = $1 AND member_id = $2;

-- name: MemDeleteCheckup :execrows
DELETE FROM checkups WHERE id = @id::text AND member_id = @member_id::text;

-- name: MemListRecaps :many
SELECT * FROM recaps WHERE member_id = @member_id::text ORDER BY week_start DESC, id;

-- name: MemInsertRecap :one
-- Einmal je Kunde und ISO-Woche: bei Konflikt keine Zeile (→ 409).
INSERT INTO recaps (member_id, week, week_start, answers, sessions, components, score)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (member_id, week) DO NOTHING
RETURNING id;
