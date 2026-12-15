-- PT- und Check-up-Termine (WP2). Namen mit Präfix Ap.

-- name: ApListForMember :many
SELECT * FROM appointments WHERE member_id = $1 ORDER BY created_at DESC, id;

-- name: ApListAll :many
SELECT * FROM appointments ORDER BY created_at DESC, id LIMIT 2000;

-- name: ApLockMember :exec
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: ApCountOpen :one
SELECT count(*)::int FROM appointments WHERE member_id = $1 AND status IN ('requested', 'counter');

-- name: ApInsert :one
INSERT INTO appointments (member_id, name, email, type, status, preferred_date, preferred_start,
                          alternative_date, alternative_start, note, confirmed_date, confirmed_start)
VALUES (@member_id, @name, @email, @type, @status, @preferred_date, @preferred_start,
        @alternative_date, @alternative_start, @note, @confirmed_date, @confirmed_start)
RETURNING *;

-- name: ApGetForUpdate :one
SELECT * FROM appointments WHERE id = $1 FOR UPDATE;

-- name: ApGetForMemberForUpdate :one
SELECT * FROM appointments WHERE id = $1 AND member_id = $2 FOR UPDATE;

-- name: ApConfirm :one
UPDATE appointments SET status = 'confirmed', confirmed_date = @confirmed_date, confirmed_start = @confirmed_start,
  proposal_date = NULL, proposal_start = NULL, proposal_note = '', declined_by = NULL,
  admin_note = CASE WHEN @admin_note::text <> '' THEN @admin_note::text ELSE admin_note END
WHERE id = @id RETURNING *;

-- name: ApCounter :one
UPDATE appointments SET status = 'counter', proposal_date = @proposal_date, proposal_start = @proposal_start,
  proposal_note = @proposal_note,
  admin_note = CASE WHEN @admin_note::text <> '' THEN @admin_note::text ELSE admin_note END
WHERE id = @id RETURNING *;

-- name: ApDecline :one
UPDATE appointments SET status = 'declined', declined_by = @declined_by,
  proposal_date = NULL, proposal_start = NULL, proposal_note = '',
  confirmed_date = NULL, confirmed_start = NULL,
  admin_note = CASE WHEN @admin_note::text <> '' THEN @admin_note::text ELSE admin_note END
WHERE id = @id RETURNING *;

-- name: ApMemberAccept :one
UPDATE appointments SET status = 'confirmed', confirmed_date = proposal_date, confirmed_start = proposal_start, declined_by = NULL
WHERE id = $1 AND status = 'counter' RETURNING *;
