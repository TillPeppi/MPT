-- Gemeinsam genutzt (Buchungsregeln, Recap-Fragen, Check-up-Punkte …). Weitere Inhalts-Abfragen: content.sql.

-- name: GetSiteSettingsJSON :one
SELECT settings FROM site_settings WHERE id = 1;
