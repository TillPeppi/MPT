-- Konten und Sitzungen (Grundlage für Schritt 5: Login, Einladung, Sitzungsprüfung)

-- name: GetMemberByEmail :one
SELECT * FROM members WHERE email = $1;

-- name: GetMemberByID :one
SELECT * FROM members WHERE id = $1;

-- name: GetMemberByInviteHash :one
SELECT * FROM members
 WHERE invite_hash = $1 AND invite_expires_at > now();

-- name: CreateMemberSession :exec
INSERT INTO member_sessions (token_hash, member_id, expires_at)
VALUES ($1, $2, $3);

-- Gültige Sitzung inkl. Kunde (nur aktive Kunden)
-- name: GetMemberSession :one
SELECT sqlc.embed(m), s.expires_at
  FROM member_sessions s
  JOIN members m ON m.id = s.member_id
 WHERE s.token_hash = $1 AND s.expires_at > now() AND m.active;

-- name: DeleteMemberSession :exec
DELETE FROM member_sessions WHERE token_hash = $1;

-- name: DeleteMemberSessionsForMember :exec
DELETE FROM member_sessions WHERE member_id = $1;

-- name: GetAdminByUsername :one
SELECT * FROM admins WHERE username = $1;

-- name: CreateAdminSession :exec
INSERT INTO admin_sessions (token_hash, admin_id, expires_at)
VALUES ($1, $2, $3);

-- Gültige Admin-Sitzung inkl. Konto (nur aktive Konten)
-- name: GetAdminSession :one
SELECT sqlc.embed(a), s.expires_at
  FROM admin_sessions s
  JOIN admins a ON a.id = s.admin_id
 WHERE s.token_hash = $1 AND s.expires_at > now() AND a.active;

-- name: DeleteAdminSession :exec
DELETE FROM admin_sessions WHERE token_hash = $1;

-- Aufräumen abgelaufener Sitzungen (Cron)
-- name: DeleteExpiredSessions :exec
WITH m AS (DELETE FROM member_sessions WHERE member_sessions.expires_at <= now())
DELETE FROM admin_sessions WHERE admin_sessions.expires_at <= now();

-- name: SetMemberPassword :exec
-- Passwort setzen und eine offene Einladung verbrauchen.
UPDATE members SET password_hash = $2, invite_hash = NULL, invite_expires_at = NULL WHERE id = $1;

-- name: ActivateMemberByInvite :one
-- Einladung atomar einlösen: nur gültige, nicht abgelaufene Einladung eines aktiven Kunden.
UPDATE members
   SET password_hash = $2, invite_hash = NULL, invite_expires_at = NULL, last_login_at = now()
 WHERE invite_hash = $1 AND invite_expires_at > now() AND active
RETURNING id;

-- name: SetMemberInvite :exec
UPDATE members SET invite_hash = $2, invite_expires_at = $3 WHERE id = $1;

-- name: TouchMemberLogin :exec
UPDATE members SET last_login_at = now() WHERE id = $1;

-- name: UpdateMemberPhone :exec
UPDATE members SET phone = $2 WHERE id = $1;

-- name: DeleteOtherMemberSessions :exec
-- Andere Geräte abmelden, aktuelle Sitzung behalten.
DELETE FROM member_sessions WHERE member_id = $1 AND token_hash <> $2;

-- name: ListAdmins :many
SELECT * FROM admins ORDER BY created_at, id;

-- name: GetAdminByID :one
SELECT * FROM admins WHERE id = $1;

-- name: GetAdminByIDForUpdate :one
SELECT * FROM admins WHERE id = $1 FOR UPDATE;

-- name: LockAdmins :exec
-- Serialisiert Konto-Änderungen (Regel „mindestens ein aktiver Chef“).
LOCK TABLE admins IN SHARE ROW EXCLUSIVE MODE;

-- name: CreateAdmin :one
INSERT INTO admins (username, name, password_hash, role, permissions, must_change_password)
VALUES ($1, $2, $3, $4, $5, true)
RETURNING *;

-- name: UpdateAdmin :one
UPDATE admins
   SET name = $2, active = $3, role = $4, permissions = $5
 WHERE id = $1
RETURNING *;

-- name: SetAdminPassword :exec
UPDATE admins SET password_hash = $2, must_change_password = $3 WHERE id = $1;

-- name: TouchAdminLogin :exec
UPDATE admins SET last_login_at = now() WHERE id = $1;

-- name: CountActiveOwnersExcept :one
SELECT count(*) FROM admins WHERE active AND role = 'owner' AND id <> $1;

-- name: DeleteAdminSessions :exec
DELETE FROM admin_sessions WHERE admin_id = $1;

-- name: DeleteOtherAdminSessions :exec
DELETE FROM admin_sessions WHERE admin_id = $1 AND token_hash <> $2;
