-- Änderungsprotokoll (nur anfügen) und Benachrichtigungs-Outbox

-- name: InsertAudit :exec
INSERT INTO audit_log (actor_type, actor_id, actor_name, action, entity, entity_id, ip, details)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListAuditForEntity :many
SELECT * FROM audit_log WHERE entity = $1 AND entity_id = $2 ORDER BY at DESC LIMIT $3;

-- name: InsertNotification :exec
INSERT INTO notifications (member_id, kind, payload) VALUES ($1, $2, $3);

-- DSGVO: Kunde gelöscht → Name und IP in seinen eigenen Protokolleinträgen leeren (der Trigger erlaubt nur das).
-- name: AnonymizeMemberAudit :exec
UPDATE audit_log SET actor_name = '', ip = '' WHERE actor_type = 'member' AND actor_id = $1;

-- Auskunft (Art. 15): Einträge, in denen der Kunde handelt oder Gegenstand ist.
-- name: ListAuditForMemberExport :many
SELECT * FROM audit_log
WHERE (actor_type = 'member' AND actor_id = @id::text) OR (entity = 'member' AND entity_id = @id::text)
ORDER BY at, id LIMIT 5000;
