-- Website-Inhalte: Einstellungen, Seiten, Kurse, News, Sammlungen, Kontaktanfragen (WP1)

-- name: ContentLock :exec
SELECT pg_advisory_xact_lock(hashtext(sqlc.arg(name)::text));

-- name: GetSiteDoc :one
SELECT settings, forms, version FROM site_settings WHERE id = 1;

-- name: UpsertSiteDoc :exec
INSERT INTO site_settings (id, settings, forms, version) VALUES (1, $1, $2, $3)
ON CONFLICT (id) DO UPDATE SET settings = EXCLUDED.settings, forms = EXCLUDED.forms, version = EXCLUDED.version;

-- name: UpdateSiteDoc :exec
UPDATE site_settings SET settings = $1, forms = $2, version = version + 1 WHERE id = 1;

-- name: ListPages :many
SELECT * FROM pages ORDER BY sort, id;

-- name: GetPage :one
SELECT * FROM pages WHERE id = $1;

-- name: InsertPage :exec
INSERT INTO pages (id, slug, title, nav, seo, blocks, sort) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: UpdatePageBlocks :exec
UPDATE pages SET blocks = $2 WHERE id = $1;

-- name: UpdatePageSeoJSON :exec
UPDATE pages SET seo = $2 WHERE id = $1;

-- name: ListCourses :many
SELECT * FROM courses ORDER BY sort, created_at, id;

-- name: GetCourse :one
SELECT * FROM courses WHERE id = $1;

-- name: InsertCourse :one
INSERT INTO courses (id, day, start_time, end_time, title, trainer, category, spots,
                     allowed_tariffs, allowed_groups, allowed_member_ids, sort)
VALUES (COALESCE(NULLIF(sqlc.arg(id)::text, ''), new_id('co')), sqlc.arg(day)::smallint, sqlc.arg(start_time), sqlc.arg(end_time),
        sqlc.arg(title), sqlc.arg(trainer), sqlc.arg(category), sqlc.arg(spots)::integer,
        sqlc.arg(allowed_tariffs)::text[], sqlc.arg(allowed_groups)::text[], sqlc.arg(allowed_member_ids)::text[],
        COALESCE(sqlc.narg(sort)::integer, (SELECT COALESCE(MAX(c.sort), 0) + 1 FROM courses c)))
RETURNING *;

-- name: UpdateCourse :one
UPDATE courses SET day = sqlc.arg(day)::smallint, start_time = sqlc.arg(start_time), end_time = sqlc.arg(end_time),
       title = sqlc.arg(title), trainer = sqlc.arg(trainer), category = sqlc.arg(category), spots = sqlc.arg(spots)::integer,
       allowed_tariffs = sqlc.arg(allowed_tariffs)::text[], allowed_groups = sqlc.arg(allowed_groups)::text[],
       allowed_member_ids = sqlc.arg(allowed_member_ids)::text[]
 WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteCourse :execrows
DELETE FROM courses WHERE id = $1;

-- Kurs hat noch kommende, nicht stornierte Buchungen (Löschen sperren)
-- name: CourseHasFutureBookings :one
SELECT EXISTS (SELECT 1 FROM bookings WHERE course_id = $1 AND status <> 'cancelled' AND date >= $2);

-- name: ListNews :many
SELECT * FROM news ORDER BY publish_at DESC, id;

-- name: GetNews :one
SELECT * FROM news WHERE id = $1;

-- name: InsertNews :one
INSERT INTO news (id, title, text, image, link, publish_at, audience, groups, member_ids)
VALUES (COALESCE(NULLIF(sqlc.arg(id)::text, ''), new_id('nw')), sqlc.arg(title), sqlc.arg(text), sqlc.arg(image), sqlc.arg(link),
        sqlc.arg(publish_at), sqlc.arg(audience), sqlc.arg(groups)::text[], sqlc.arg(member_ids)::text[])
RETURNING *;

-- name: UpdateNews :one
UPDATE news SET title = sqlc.arg(title), text = sqlc.arg(text), image = sqlc.arg(image), link = sqlc.arg(link),
       publish_at = sqlc.arg(publish_at), audience = sqlc.arg(audience), groups = sqlc.arg(groups)::text[],
       member_ids = sqlc.arg(member_ids)::text[]
 WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteNews :execrows
DELETE FROM news WHERE id = $1;

-- Gibt es alle diese Kunden? (Zielgruppe „einzelne Mitglieder“)
-- name: CountMembersByIDs :one
SELECT count(*) FROM members WHERE id = ANY(sqlc.arg(ids)::text[]);

-- name: ListProducts :many
SELECT * FROM products ORDER BY sort, name, id;

-- name: GetProduct :one
SELECT * FROM products WHERE id = $1;

-- name: InsertProduct :one
INSERT INTO products (id, name, category, price, unit, image, description, variants, badge, active, sold_out, sort)
VALUES (COALESCE(NULLIF(sqlc.arg(id)::text, ''), new_id('p')), sqlc.arg(name), sqlc.arg(category), sqlc.arg(price), sqlc.arg(unit),
        sqlc.arg(image), sqlc.arg(description), sqlc.arg(variants), sqlc.arg(badge), sqlc.arg(active), sqlc.arg(sold_out),
        COALESCE(sqlc.narg(sort)::integer, (SELECT COALESCE(MAX(p.sort), 0) + 1 FROM products p)))
RETURNING *;

-- name: UpdateProduct :one
UPDATE products SET name = sqlc.arg(name), category = sqlc.arg(category), price = sqlc.arg(price), unit = sqlc.arg(unit),
       image = sqlc.arg(image), description = sqlc.arg(description), variants = sqlc.arg(variants), badge = sqlc.arg(badge),
       active = sqlc.arg(active), sold_out = sqlc.arg(sold_out)
 WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteProduct :execrows
DELETE FROM products WHERE id = $1;

-- name: ListCollectionItems :many
SELECT * FROM collection_items ORDER BY collection, sort, created_at, id;

-- name: GetCollectionItem :one
SELECT * FROM collection_items WHERE collection = $1 AND id = $2;

-- name: InsertCollectionItem :one
INSERT INTO collection_items (collection, id, data, sort)
VALUES (sqlc.arg(collection), sqlc.arg(id), sqlc.arg(data), COALESCE(sqlc.narg(sort)::integer,
        (SELECT COALESCE(MAX(c.sort), 0) + 1 FROM collection_items c WHERE c.collection = sqlc.arg(collection))))
RETURNING *;

-- name: UpdateCollectionItem :one
UPDATE collection_items SET data = $3 WHERE collection = $1 AND id = $2 RETURNING *;

-- name: DeleteCollectionItem :execrows
DELETE FROM collection_items WHERE collection = $1 AND id = $2;

-- Blog-Slug schon vergeben (von einem anderen Beitrag)?
-- name: PostSlugTaken :one
SELECT EXISTS (SELECT 1 FROM collection_items WHERE collection = 'posts' AND data->>'slug' = sqlc.arg(slug)::text AND id <> sqlc.arg(except_id)::text);

-- name: InsertContactMessage :exec
INSERT INTO contact_messages (form_id, fields, ip) VALUES ($1, $2, $3);

-- Kontaktanfragen, deren Feldwerte die E-Mail-Adresse enthalten (ohne Beachtung der Groß-/Kleinschreibung).
-- name: ListContactMessagesByEmail :many
SELECT * FROM contact_messages m
WHERE EXISTS (SELECT 1 FROM jsonb_each_text(m.fields) v WHERE position(lower(@email::text) in lower(v.value)) > 0)
ORDER BY created_at, id;

-- name: DeleteContactMessagesByEmail :exec
DELETE FROM contact_messages m
WHERE EXISTS (SELECT 1 FROM jsonb_each_text(m.fields) v WHERE position(lower(@email::text) in lower(v.value)) > 0);

-- Aufbewahrung: Kontaktanfragen älter als 180 Tage werden gelöscht (stündlicher Aufräumjob).
-- name: DeleteOldContactMessages :exec
DELETE FROM contact_messages WHERE created_at < now() - interval '180 days';
