# MPT-API (Go)

REST-API für Website, Kundenbereich, Admin und später die App. Ersetzt die Mock-API in `web/` (gleiche Pfade unter `/api`, Fehler immer `{ "error": "…" }`). Plan: `docs/backend-plan.md`.

Stack: Go, [chi](https://github.com/go-chi/chi), PostgreSQL über [pgx](https://github.com/jackc/pgx), Abfragen mit [sqlc](https://sqlc.dev), Migrationen mit [goose](https://github.com/pressly/goose) (im Binary eingebettet).

## Starten

Voraussetzungen: Go, Docker.

```bash
cd api
make dev          # legt .env an, startet Postgres (Port 5433), startet die API auf :8080
```

```bash
curl localhost:8080/health          # {"status":"ok","version":"…"}
curl localhost:8080/health/ready    # {"database":"up","status":"ok"}
```

Weitere Ziele: `make help` (Tests, Migrationen, psql, sqlc, Codegen, Build).

## API-Vertrag (OpenAPI)

`openapi.yaml` ist die einzige Quelle für Pfade, Methoden und Datenformen (OpenAPI 3.0.3, weil oapi-codegen 3.1 noch nicht kann). Sie bildet die Mock-API in `web/app/api` exakt ab: 48 Pfade, 56 Operationen.

```bash
make gen          # Spec validieren, Go-Code und TS-Typen neu erzeugen
```

| Ziel | Ergebnis |
| --- | --- |
| `make spec-check` | Validierung mit kin-openapi (`openapi_test.go`) |
| `make gen-go` | `internal/apigen/api.gen.go`: Modelle, chi-Routen, `StrictServerInterface` (oapi-codegen, `oapi-codegen.yaml`) |
| `make gen-ts` | `web/types/api.gen.ts` (openapi-typescript); `web/types/*.ts` sind Aliase darauf |

Ablauf bei Änderungen: erst `openapi.yaml` ändern, dann `make gen`. Weicht das Frontend vom Vertrag ab, schlägt `tsc` bzw. `next build` fehl. Fehlt eine Methode in Go, baut die API nicht.

Umsetzungsstand: `internal/httpapi/unimplemented.go` antwortet für jeden Endpunkt mit 501. Wird ein Endpunkt umgesetzt, wandert die Methode in eine eigene Datei und wird dort gelöscht.

Hinweise:
- oapi-codegen prüft nur JSON-Syntax und Typen (sonst 400 `Ungültige Anfrage.`), keine Enums, Muster oder Pflichtfelder. Diese Prüfung kommt in den Handlern bzw. per Validierungs-Middleware (Schritt 5).
- `PUT /admin/settings/{section}` liefert wie die Mock-Route `{ ok: true }`; `web/lib/remote-admin-backend.ts` erwartet dort `SiteData`, nutzt das Ergebnis aber nicht.

## Datenbank

Migrationen in `db/migrations/` (goose, im Binary eingebettet; `MIGRATE_ON_START=true` oder `make migrate-up`):

| Datei | Inhalt |
| --- | --- |
| `00001_init` | `citext`, Trigger-Funktion `set_updated_at()` |
| `00002_accounts` | `new_id(prefix)`, `members`, `admins`, `member_sessions`, `admin_sessions` |
| `00003_content` | `site_settings` (JSONB), `pages` (Blöcke als JSONB), `courses`, `products`, `news`, `collection_items` (Team, Reviews, Stories, Blog, Events, Challenges als JSONB) |
| `00004_booking` | `slot_overrides`, `bookings` (inkl. Warteliste, Anwesenheit), `appointments` (PT/Check-up) |
| `00005_training` | `plans` (Tage/Übungen als JSONB), `training_logs`, `log_sets` (ein Satz pro Zeile) |
| `00006_member_data` | `measurements`, `checkups`, `recaps` (einmal je ISO-Woche), `orders` + `order_items` |
| `00007_security` | Rollen/Rechte (`admins.role`, `permissions`), `audit_log` (nur anfügbar), `notifications` (Outbox), späte Absage |
| `00008_contact` | `contact_messages` (Kontaktformular, Versand folgt in Schritt 12) |
| `00009_privacy` | Trigger `audit_log`: nur Leeren von `actor_name`/`ip` erlaubt (DSGVO), Anonymisierung leert auch `orders.internal_note`, Index `bookings(date)` |

Regeln in der Datenbank:
- IDs: Text mit Präfix (`m_`, `bk_`, `pl_` …) + 16 Hex; Seed-IDs aus der Mock-API bleiben gültig.
- Ein Kunde hat pro Kurstermin höchstens eine aktive Buchung (Unique-Index ohne stornierte).
- Kunde löschen (DSGVO): Buchungen, Termine, Pläne, Logs, Messungen, Check-ups, Recaps und Sitzungen werden kaskadierend gelöscht; Shop-Anfragen bleiben anonymisiert („Gelöschter Kunde“, Trigger).
- Buchungen und Anfrage-Positionen speichern Titel/Preis als Kopie (kein Fremdschlüssel auf Kurs/Produkt), damit die Historie lesbar bleibt.
- Anfrage-Nummern `MPT-1001`, `MPT-1002` … aus einer Sequenz.
- Zeitstempel als `timestamptz`; Datum/Uhrzeit von Terminen als `date`/`time` (Studio-Zeit Europe/Berlin).
- Login-Rate-Limit liegt im Speicher der API (ein Server), nicht in der Datenbank.

Abfragen: `db/queries/*.sql` → `make sqlc` → `internal/store` (sqlc per Docker, Image `sqlc/sqlc:1.29.0`).

Tests (`make test`, brauchen `make db-up`): `internal/database/schema_test.go` legt je Lauf eine temporäre Datenbank an und prüft Migrationen hoch/runter, die Regeln oben und dass die CHECK-Werte (Status, Typen, Sammlungen) mit den Enums in `openapi.yaml` übereinstimmen. Ohne `DATABASE_URL` werden sie übersprungen.

## Mit dem Frontend testen

```bash
make db-up && make seed                     # Demo-Daten (Admin: admin / admin → Startpasswort ändern)
TRUST_PROXY=true ALLOWED_ORIGINS=http://localhost:3001 make run
cd ../web && API_URL=http://localhost:8080/api npx next dev -p 3001
```

Erster Chef-Zugang in Produktion ohne Seed: `api create-owner -username chef -name "Vor Nachname"` (Passwort aus
`MPT_OWNER_PASSWORD` oder stdin, mind. 12 Zeichen, muss beim ersten Login geändert werden).

## Struktur

```
openapi.yaml          API-Vertrag
cmd/api/              Einstieg: Server starten oder `api migrate <cmd>`
internal/apigen/      aus openapi.yaml generiert (nicht von Hand ändern)
internal/config/      Konfiguration aus ENV (siehe .env.example)
internal/database/    pgx-Pool, goose-Migrationen
internal/httpapi/     chi-Router, Middleware (Request-ID, Logging, Panic → 500, Timeout), Fehler, Handler
internal/store/       von sqlc erzeugter Code (nicht von Hand ändern)
db/migrations/        SQL-Migrationen (goose), eingebettet ins Binary
db/queries/           SQL-Abfragen für sqlc
```

## Konfiguration

| Variable | Standard | Bedeutung |
| --- | --- | --- |
| `APP_ENV` | `development` | `production` → JSON-Logs |
| `ADDR` | `:8080` | Listen-Adresse |
| `DATABASE_URL` | – (Pflicht) | Postgres-Verbindung |
| `MIGRATE_ON_START` | `false` | Migrationen beim Start ausführen |
| `TRUST_PROXY` | `false` | `X-Forwarded-For` übernehmen. Nur hinter Next.js/Proxy einschalten |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `REQUEST_TIMEOUT` | `15s` | max. Dauer eines Requests |
| `SHUTDOWN_TIMEOUT` | `10s` | Wartezeit beim Beenden |

## Sicherheit

- **Rollen und Rechte:** Chef (`owner`) darf alles. Trainer (`trainer`) haben die Grundrechte (Kunden, Buchungen, Termine) plus
  freigegebene Zusatzrechte `content`, `news`, `shop`. Konten, Löschen und Export von Kunden sind nur dem Chef erlaubt. Jeder Endpunkt
  prüft zuerst das Recht (`requireMember` / `requireAdmin`); Rechte werden pro Request aus der Datenbank gelesen. Das Dashboard liefert
  Shop-Anfragen nur mit Recht `shop`.
- **Änderungsprotokoll (`audit_log`):** jede Änderung schreibt in derselben Transaktion einen Eintrag (Akteur, Aktion, Objekt, nur
  Feldnamen, nie Gesundheitswerte). Die Tabelle ist nur anfügbar (Trigger): kein DELETE, UPDATE nur zum Leeren von `actor_name` und `ip`.
- **DSGVO-Löschen (`DELETE /api/admin/members/{id}`, nur Chef):** Kaskade für alle Kundendaten, Shop-Anfragen werden anonymisiert
  (Name, Kontakt, Notizen), Protokolleinträge des Kunden verlieren Name und IP, Kontaktanfragen mit seiner E-Mail-Adresse werden gelöscht.
  Der Export (`GET .../export`) enthält zusätzlich Protokolleinträge und passende Kontaktanfragen. Kontaktanfragen werden nach 180 Tagen
  gelöscht (`DeleteOldContactMessages`, stündlicher Aufräumjob).
- **Links in Inhalten:** erlaubt sind relative Pfade mit genau einem führenden `/`, `#anker`, `mailto:`, `tel:`, `http(s)://`
  (kein `/\host`, keine Steuerzeichen oder Leerzeichen am Anfang).
- **Upload-Auslieferung:** Die API prüft Bilder (JPEG/PNG per `image.DecodeConfig`, WebP über Container und Chunk, höchstens
  12000 × 12000 Pixel, max. 8 MiB), speichert sie mit zufälligem Namen in `UPLOAD_DIR` und liefert sie selbst aus:
  `GET /uploads/<32 hex>.<jpg|png|webp>` (öffentlich, nur dieses Namensmuster, `nosniff`, CSP `sandbox`, lange Cache-Zeit).
  Next.js leitet `/uploads/:name` per Rewrite an die API weiter, sobald `API_URL` gesetzt ist (`web/next.config.ts`);
  die Bildauswahl im Admin liest `GET /api/admin/images`. `UPLOAD_DIR` braucht in Produktion ein persistentes Volume (+ Backup).
- **Startpasswort / Rechte im Frontend:** Mit Startpasswort leitet jede Admin-Seite auf `/admin/passwort` um (die API erlaubt
  dann nur den Wechsel). Trainer sehen nur Bereiche mit passendem Recht; gesperrte Seiten zeigen einen Hinweis statt eines Fehlers.
- **Check-in & Selbst-Eintragen:** Stationen (NFC-Tag/QR-Code) legt nur der Chef an (`/api/admin/checkin-stations`); das Token
  wird einmal angezeigt, gespeichert ist nur sein SHA-256-Hash (neu erzeugen oder deaktivieren macht alte Tags sofort ungültig).
  Falsche Codes: höchstens 10 je Kunde in 10 Minuten. Kunden tragen über `POST /api/member/logs` ein; der Server sperrt, solange
  der Kunde eingecheckt ist (Schalter `settings.training.allowLogDuringSession`, Standard aus) oder wenn `selfTracking` für ihn aus
  ist. Einträge des Trainers (`entered_by = 'admin'`) sind für Kunden nicht änderbar. Vergessenes Auschecken: nach
  `autoCheckoutHours` (Standard 3) gilt der Check-in als beendet, der Aufräumjob schließt ihn; Check-ins werden nach 13 Monaten gelöscht.
- **sqlc:** `emit_json_tags: false`, die `store`-Structs (z. B. mit `password_hash`) lassen sich nicht versehentlich als JSON ausgeben.
  Antworten laufen immer über explizite Typen (`internal/apigen`) oder Maps.

## Go-Proxy

Die globale `GOPROXY`-Einstellung dieses Rechners zeigt zuerst auf einen Firmen-Proxy, der von hier nicht erreichbar ist. Das Makefile setzt deshalb `GOPROXY=https://proxy.golang.org,direct`. Bei `go`-Befehlen außerhalb von `make` gegebenenfalls selbst setzen.
