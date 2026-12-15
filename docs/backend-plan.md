# MPT – Backend-Implementierungsplan (Go + PostgreSQL)

Stand 23.11.2026. Grundlage: `docs/requirements.md` (Teil C/D) und die Mock-API in `web/`.

**Ausgangslage:** Website, Kundenbereich und Admin laufen in Next.js gegen eine Mock-API (`web/lib/mock-backend.ts`, `web/lib/mock-admin-backend.ts`, JSON-Dateien). Der Vertrag steht in `web/lib/backend.ts` (Interfaces `Backend` und `AdminBackend`), die Typen in `web/types/*.ts`, die Pfade in `web/README.md`. `lib/remote-backend.ts` und `lib/remote-admin-backend.ts` rufen schon REST-Pfade auf, sobald `API_URL` gesetzt ist.

**Ziel:** Go-API mit gleichen Pfaden und Regeln wie der Mock. Danach nur `API_URL` umstellen. Die App (Expo) nutzt später dieselbe API.

**Arbeitsweise:** Vor jedem Schritt: kurze Erklärung + offene Fragen → Antworten → Umsetzung → Test → Commit.

---

## Schritte

| # | Schritt | Was passiert (kurz) | Ergebnis |
|---|---|---|---|
| 1 ✅ | **Grundgerüst & Tech-Entscheidungen** | Ordner `api/`, Go-Modul, Router, DB-Zugriff, Migrationstool, Config über ENV, lokales Postgres per Docker Compose, Health-Endpoint, Makefile | `make dev` startet API + DB, `GET /health` antwortet |
| 2 ✅ | **OpenAPI-Vertrag** | Spezifikation `api/openapi.yaml` aus `web/types/*.ts` und den Mock-Routen ableiten; Go-Server-Interfaces und TS-Typen daraus generieren | Ein Vertrag für Next.js, Go und später die App |
| 3 ✅ | **Datenmodell & Migrationen** | Tabellen für Mitglieder, Admins, Sessions, Kurse/Slots, Buchungen, Warteliste, Termine, Pläne/Logs, Messungen, Check-ups, Recaps, Produkte, Anfragen, Seiteninhalte (JSONB) | Schema in Postgres, Migrationen versioniert |
| 4 ✅ | **Seed / Datenübernahme** | Import-Kommando liest `web/data/site.json` und `web/data/seed/*.json` in die DB | Gleiche Demo-Daten wie im Mock |
| 5 ✅ | **Auth & Sessions** | Login Kunde + Admin (getrennte Cookies `mpt_member`/`mpt_admin`), Passwort-Hash (argon2id), Einladung/Aktivierung, Rate-Limit, Rollenprüfung als Middleware | Login/Logout/Session/Invite/Activate wie im Mock |
| 6 ✅ | **Öffentliche Inhalte** | `GET /site`, Seiten, Blog, `POST /contact`, Bild-Upload (lokal, später S3) | Website läuft komplett gegen Go |
| 7 ✅ | **Kundenbereich** | `me`, Profil, Passwort, Shop-Preisliste, Shop-Anfragen | Kundenbereich ohne Buchung läuft |
| 8 ✅ | **Buchung** | Slots, Einzel-/Serienbuchung, Storno, Warteliste mit automatischem Nachrücken, Teilnehmer-Beschränkung (B-7), PT/Check-up-Anfragen mit Gegenvorschlag. Regeln 1:1 aus `mock-backend.ts`, mit Tests (Transaktionen/Locks gegen Doppelbuchung) | Buchen wie im Mock, nebenläufig sicher |
| 9 ✅ | **Wochenrecap & Score** | Fragen aus Settings, einmal je ISO-Woche, Score-Formel aus `web/lib/recap.ts` | Recap + Score im Backend |
| 10 ✅ | **Admin-API** | Dashboard, Inhalte/Collections/Settings, Kunden inkl. Pläne/Messungen/Check-up/Notizen, Buchungskalender, Anwesenheit, Plätze freigeben, Termine entscheiden, Anfragen-Status, Admin-Konten, DSGVO-Export/Löschen | Admin läuft gegen Go |
| 11 ✅ | **Umstellung Next.js** | `API_URL` setzen, Remote-Backends gegen Go testen, Mock-Route-Handler zu Proxys oder entfernen; gleiche Testszenarien gegen Mock und Go | Web läuft vollständig auf Go |
| 11b ✅ | **Check-in & Selbst-Eintragen** | NFC/QR-Stationen (nur Token-Hash gespeichert), Ein-/Auschecken (Kunde oder Trainer), automatisches Auschecken, Kunden tragen eigenes Training ein; Sperre während des Trainings per Schalter | Phase-1-Regel „erst nach dem Auschecken eintragen“ prüft der Server |
| 12 | **Mails & Hintergrundjobs** | Transaktionsmails (Brevo o. ä.): Einladung, Buchung, Nachrücken, Terminvorschlag, Anfrage; Cron-Jobs (Warteliste-Frist, Messung fällig) | Benachrichtigungen per Mail |
| 13 | **Betrieb** | Dockerfile, Coolify auf Hetzner, Postgres-Backups, Logs/Monitoring, Secrets, CORS/Cookies für Domain | Produktiv lauffähig |
| 14 | **Datenschutz & Sicherheit** | Änderungsprotokoll (AD-0.3), Zugriffsregeln für Gesundheitsdaten prüfen, Security-Review | DSGVO-Anforderungen abgedeckt |

### Danach (P2/P3, eigene Pläne)

Push (Expo) inkl. Vorlagen, News/Glocke, Gamification, Supplements, Umfragen, Auslastungsanalyse, Inaktivitäts-Tracker, AI-Foto-Scan, Buchung für mehrere Personen.

---

## Entscheidungen (wird pro Schritt ergänzt)

| Schritt | Frage | Entscheidung |
|---|---|---|
| 1 | Repo-Ort | Ordner `api/` im selben Repo (Monorepo neben `web/`) |
| 1 | Router | chi |
| 1 | DB-Zugriff | sqlc + pgx |
| 1 | Migrationen | goose als Bibliothek, SQL-Dateien unter `api/db/migrations/` ins Binary eingebettet; `api migrate <cmd>` bzw. `MIGRATE_ON_START` |
| 1 | sqlc | per Docker-Image im Makefile (`make sqlc`), keine lokale Installation |
| 1 | Lokale DB | Postgres 18 per Docker Compose auf Port 5433 (5432 ist lokal belegt) |
| 1 | Health | `/health` (Liveness), `/health/ready` (DB-Ping); Fach-Endpunkte unter `/api` |
| 2 | Umfang | Komplette Spec für alle bestehenden Mock-Endpunkte (öffentlich, Kunde, Admin) jetzt |
| 2 | TS-Typen | openapi-typescript → `web/types/api.gen.ts`; `web/types/*.ts` werden zu Aliasen darauf |
| 2 | Go-Codegen | oapi-codegen Strict Server (chi), Handler implementieren ein Interface |
| 2 | Kompatibilität | Pfade, Methoden und Felder exakt wie die Mock-API; Aufräumen später mit Versionierung |
| 2 | Spec-Version | OpenAPI 3.0.3 (oapi-codegen unterstützt 3.1 nicht); 48 Pfade, 56 Operationen; Validierung per kin-openapi-Test |
| 2 | Rohe Eingaben | `MemberInput` bleibt in TS als `unknown`-Felder (Mock validiert selbst); Collection-/Settings-/Member-Item-Bodies im Vertrag als freies Objekt |
| 3 | Inhalte | Hybrid: Einstellungen und Seiten/Blöcke als JSONB; Kurse, Produkte, News als Tabellen; Team, Reviews, Stories, Blog, Events, Challenges als JSONB-Einträge in einer gemeinsamen Tabelle |
| 3 | Training | Plan-Struktur (Tage, Übungen) als JSONB im Plan; Trainingslogs und Sätze als eigene Zeilen |
| 3 | IDs | Text mit Präfix (`m_…`, `bk_…`); Seed-IDs bleiben, neue werden als Präfix + Zufall erzeugt |
| 3 | Gesundheitsdaten | Zugriff nur über die API (Rollen), verschlüsselte Volumes/Backups, TLS; keine Spaltenverschlüsselung |
| 3 | Umsetzung | 5 Migrationen, 21 Tabellen; Kunde löschen kaskadiert, Shop-Anfragen werden per Trigger anonymisiert; Buchungen/Anfrage-Positionen als Kopie ohne FK auf Kurs/Produkt; Login-Rate-Limit im Speicher |
| 3 | Offen für Schritt 4/5 | sqlc-Typen-Overrides (`pgtype.Date`/`Time`/`Numeric` → eigene Typen oder string/float64), Mapping DB ↔ API-Strukturen |
| 2 | Offen für Schritt 5 | Request-Validierung (Enums, Muster, Pflichtfelder) per Middleware oder in Handlern; oapi-codegen prüft nur JSON-Typen |
| 1/2 | OpenAPI | Spec zuerst (`api/openapi.yaml`), Go-Code per oapi-codegen, TS-Typen per openapi-typescript |
| 4–10 | Umsetzung 04.12.2026 | Alle 56 Endpunkte in Go, Seed `api seed -reset`, Tests mit echter DB (`make test`, auch `-race`). Review: `api/REVIEW.md`, Live-Test: `api/LIVETEST.md` |
| 5 | Rollen | Konzept 04.12.: `owner` (Chef, alles) / `trainer` (Grundrechte + `content`/`news`/`shop`); Konten, DSGVO-Export/-Löschen nur Chef; Startpasswort muss zuerst geändert werden |
| 5 | Auth-Härtung | argon2id (Mock-scrypt wird beim Login umgehasht), max. 4 parallele Hashes, Limits atomar je IP / Konto+Netz / Konto gesamt, X-Forwarded-For nur von `TRUSTED_PROXIES`, CSRF per Origin-Check, `api create-owner` für den ersten Chef |
| 8 | Buchungsregeln | Absagefrist Standard 6 h; späte Absage vor Beginn erlaubt (`late_cancel`, zählt als teilgenommen); Warteliste: `waitlistAutoPromote=false`/fehlt → Wartende benachrichtigt, wer zuerst erneut bucht, bekommt den Platz; PT-Absage bis 24 h |
| 14 | Protokoll & DSGVO | `audit_log` nur anfügbar (nur Name/IP anonymisierbar), Outbox `notifications` für Schritt 12, Kontaktanfragen 180 Tage |
| 11 | Umstellung | Next.js läuft mit `API_URL` vollständig gegen Go (Live-Test). Route-Handler unter `web/app/api` bleiben als dünne Proxys (Cookies, IP). Uploads liefert die API (`/uploads/…`, Rewrite in `next.config.ts`), Bildliste `GET /admin/images`. Admin-Frontend: Startpasswort → `/admin/passwort`, Bereiche nach Rechten |
| 11b | Check-in | Sperre im Backend, nicht in der App (Website-Zwilling und direkte API-Aufrufe sonst ungeschützt; Umschalten ohne App-Update). Schalter `settings.training.allowLogDuringSession` (Standard aus), `autoCheckoutHours` (Standard 3). Pro Kunde `selfTracking` (aus = nur Trainer trägt ein). Kunden ändern/löschen nur eigene Einträge (`entered_by`), Datum heute bis 14 Tage zurück. Check-ins werden nach 13 Monaten gelöscht |
