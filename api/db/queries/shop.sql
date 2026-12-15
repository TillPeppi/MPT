-- Shop-Anfragen (WP1). Produkte: siehe content.sql

-- Produkte für eine Anfrage; FOR SHARE hält den Preis bis zum Ende der Transaktion fest
-- name: GetProductsForOrder :many
SELECT * FROM products WHERE id = ANY(sqlc.arg(ids)::text[]) ORDER BY id FOR SHARE;

-- name: InsertOrder :one
INSERT INTO orders (member_id, customer_name, customer_email, customer_phone, customer_note, total)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: InsertOrderItem :exec
INSERT INTO order_items (order_id, pos, product_id, name, variant, qty, price, sum)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListOrdersByMember :many
SELECT * FROM orders WHERE member_id = $1 ORDER BY created_at DESC, id LIMIT 200;

-- name: ListOrders :many
SELECT * FROM orders ORDER BY created_at DESC, id LIMIT 1000;

-- name: GetOrderForUpdate :one
SELECT * FROM orders WHERE id = $1 FOR UPDATE;

-- name: ListOrderItems :many
SELECT * FROM order_items WHERE order_id = ANY(sqlc.arg(ids)::text[]) ORDER BY order_id, pos;

-- name: UpdateOrderAdmin :one
UPDATE orders SET status = $2, internal_note = $3 WHERE id = $1 RETURNING *;

-- Offene Anfragen eines Kunden (Begrenzung je Kunde)
-- name: CountOpenOrdersByMember :one
SELECT count(*) FROM orders WHERE member_id = $1 AND status IN ('neu', 'bestaetigt', 'bereit');
