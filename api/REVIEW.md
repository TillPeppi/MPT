# Code-Review MPT-API (Sicherheit + Korrektheit)

Stand: 04.12.2026. Geprüft wurden alle handgeschriebenen Pakete (`cmd/api`, `internal/httpapi`, `internal/auth`, `internal/config`, `internal/seed`), `db/queries/*.sql` und `db/migrations/*.sql`. Das generierte `internal/apigen` und `internal/store` wurden nur stichprobenartig gelesen. `go test ./...` läuft grün, `go vet ./...` ist sauber.

Mit eigenen Wegwerf-Tests gegen eine temporäre Datenbank (Kopie des Moduls im Scratchpad, nichts im Repo geändert) bestätigt sind: H2, M1, M2, H3 (Audit/Kontaktnachrichten bleiben), Link-Regex (M3) sowie die Gegenproben unter „Geprüft und in Ordnung“.

Die Befunde sind nach Schwere sortiert. Kritisch: keiner gefunden.

---

## Hoch

### H1. IP-basiertes Rate-Limit ist in beiden Konfigurationen unbrauchbar (Selbst-Aussperrung oder Umgehung)

Orte:
- `internal/httpapi/server.go:81` (`middleware.RealIP` nur bei `TRUST_PROXY`)
- `internal/httpapi/reqctx.go` (`ip: hostOnly(r.RemoteAddr)`)
- `internal/httpapi/auth_member.go:59-78`, `auth_admin.go:90-109`, `auth_member.go:129`/`155`, `content_contact.go:19-39`
- Gegenstück im Frontend: `web/lib/route.ts:33-36`, `web/lib/api.ts` (`createInquiry`)

Ablauf:
1. Der Next-Server ist der einzige direkte Client der API.
2. Mit `TRUST_PROXY=false` (Standard) sieht die API für alle Besucher dieselbe Adresse, nämlich die des Next-Servers. Der Schlüssel `member:<ip>` bzw. `admin:<ip>` ist dann global. Fünf Fehlversuche irgendeines Angreifers sperren für 5 Minuten alle Kunden- bzw. alle Admin-Logins. Das lässt sich beliebig wiederholen.
3. `createInquiry` (Kontaktformular) sendet nie einen `X-Forwarded-For`-Header. `contentContactLimit` zählt jede Anfrage, auch gültige, mit dem Schlüssel `contact:<next-ip>`. Fünf Requests in 10 Minuten blockieren das Kontaktformular der ganzen Website. Das gilt unabhängig von `TRUST_PROXY`.
4. Mit `TRUST_PROXY=true` übernimmt chi `RealIP` in dieser Reihenfolge `True-Client-IP`, `X-Real-IP`, den ersten (linken) Wert von `X-Forwarded-For`. Alle drei kann der Client selbst setzen (geprüft in `chi@v5.5.0/middleware/realip.go`). `clientIp()` im Frontend nimmt ebenfalls den linken `X-Forwarded-For`-Wert. Damit gilt:
   - Jeder Angreifer wählt pro Versuch eine neue „IP“, das IP-Limit ist wirkungslos.
   - Dieselbe gefälschte IP landet im Audit-Log (`audit_log.ip`). Das Protokoll ist dann fälschbar.
5. Wird die API später direkt für die Expo-App erreichbar, ist `TRUST_PROXY=true` dort erst recht unsicher.

Fix:
- Die API-Schicht muss eine vertrauenswürdige IP bekommen. Zum Beispiel setzt Next einen eigenen Header mit einem Shared Secret (`X-Internal-Client-IP`, geprüft in der API) und das Edge-System überschreibt `X-Forwarded-For`. Alternativ einen CIDR-Allowlist-Mechanismus für vertrauenswürdige Proxys und den rechten (zuletzt angehängten) `X-Forwarded-For`-Wert nehmen.
- `createInquiry` und alle weiteren Server-zu-Server-Aufrufe müssen die Client-IP weiterreichen.
- Nie `True-Client-IP` oder `X-Real-IP` ungeprüft vertrauen.
- Zusätzlich Limits, die nicht von der IP abhängen (siehe M5 und H2).

### H2. Login-Rate-Limit per paralleler Anfragen umgehbar, `argon2` ohne Parallelitätsgrenze (Speicher-DoS)

Orte: `internal/auth/ratelimit.go` (`Blocked` und `Fail` getrennt), `auth_member.go:60-78`, `auth_admin.go:91-109`, `auth/password.go:55`/`124`, `auth_member.go:166` (Hash vor Token-Prüfung)

Szenario: Der Ablauf ist „`Blocked?` prüfen, dann argon2 prüfen (~50-100 ms), dann `Fail()`“. Der Fehlversuch wird erst nach dem teuren Hash gezählt. Verifiziert: 40 parallele falsche Logins mit gleicher IP und gleichem Konto liefern 40 × 401 und kein einziges 429, obwohl das Limit 5 beträgt. Erst der 41. Request wird gesperrt. Angreifer können also pro Burst ein Vielfaches der erlaubten Versuche schicken und den Burst wiederholen, sobald das Fenster abläuft.

Zusätzlich:
- Jeder Login-Versuch, auch mit unbekanntem Konto (Dummy-Hash), kostet 64 MiB Speicher und zwei Threads. Es gibt keine globale Obergrenze für gleichzeitige argon2-Läufe. 100 parallele Requests brauchen rund 6,4 GB, das ist ein OOM-Kill-Risiko (unauthentifiziert). Wegen H1 hilft das IP-Limit nicht.
- `MemberActivate` hasht das Passwort (Zeile 166), bevor das Token gegen die DB geprüft wird. Jede Anfrage mit „plausiblem“ Token löst den vollen argon2-Lauf aus.
- Bei erfolgreichem Login wird der IP-Zähler zurückgesetzt (`Reset(ipKey)`). Ein Angreifer mit eigenem gültigen Kundenkonto kann nach je 4 Fehlversuchen einen echten Login einstreuen und das IP-Limit damit nie auslösen.

Fix:
- Zähler atomar „reservieren“ (Versuch vor der Prüfung zählen, bei Erfolg zurückbuchen) oder `Allow()` mit Mutex über Check und Increment.
- Globales Semaphor für argon2 (z. B. `golang.org/x/sync/semaphore`, 2 bis 4 Läufe gleichzeitig) und Warteschlangen-Timeout.
- Kein `Reset` des IP-Zählers bei Erfolg (nur den Konto-Zähler zurücksetzen).
- In `MemberActivate` zuerst Token-Hash in der DB prüfen (oder den Hash erst nach Treffer erzeugen).
- Argon2-Parameter eventuell auf OWASP-Minimum senken (m=19 MiB, t=2, p=1), wenn Speicher knapp ist.

### H3. DSGVO-Löschung ist unvollständig, Auskunft (Export) ebenso

Orte: `internal/httpapi/adminmembers_gdpr.go:54-89` (Kommentar „Das Protokoll enthält nur die ID“), `db/migrations/00007_security.sql:51` (Trigger `audit_log_no_update` verbietet UPDATE und DELETE), `db/migrations/00008_contact.sql`, `adminmembers_gdpr.go:101-184`

Verifiziert (Test: Kunde mit Profiländerung und Einladung, dann `DELETE /api/admin/members/{id}`):
1. `audit_log` behält nach der Löschung Zeilen mit `actor_name = "Kunde a@b.de"`, `ip = 192.0.2.10` und `entity_id = <Kunden-ID>`. Der Name steht bei jeder Kundenaktion in `actor_name`, dazu IP-Adresse und teils E-Mail-Fragmente im Namen. Weil der Append-only-Trigger auch Anonymisieren verhindert, kann man diese Daten nie entfernen. Das widerspricht Art. 17 DSGVO und dem Kommentar im Code. Bei Mitarbeitenden gilt dasselbe für `actor_name` der Admin-Konten.
2. `contact_messages` (Name, E-Mail, Telefon, Nachricht, IP) hat keinen Bezug zum Kunden und wird beim Löschen nicht angefasst (Zähler blieb bei 1). Es gibt auch keine Aufbewahrungsfrist oder Löschroutine, solange `sent_at IS NULL`.
3. `orders.internal_note` wird vom Anonymisierungs-Trigger nicht geleert (nur `customer_*`). Steht dort der Name, bleibt er stehen. `order_items` enthält keine Personendaten, ist unkritisch.
4. Der Export (Art. 15) enthält weder die zum Kunden gehörenden `audit_log`-Einträge noch passende `contact_messages` (Abgleich über E-Mail). Der Export ist also nicht „alle gespeicherten Daten“.
5. `bookings.name`/`email` und `appointments.name`/`email` sind Kopien. Eine Namens- oder E-Mail-Änderung (Art. 16) aktualisiert sie nicht.

Fix:
- Audit-Log pseudonymisieren: `actor_name` nicht speichern (nur `actor_id`, Namen beim Lesen auflösen) und IP kürzen oder hashen. Für das Löschen einen ausdrücklich erlaubten Pfad im Trigger vorsehen (z. B. `SET LOCAL app.gdpr_erase = 'on'`, Trigger lässt dann `UPDATE ... actor_name='', ip=''` für `actor_id = X` zu) und im DeleteAdminMember aufrufen.
- `contact_messages`: Aufbewahrungsfrist (z. B. 90 Tage nach Versand) und ein Löschpfad nach E-Mail; im Export berücksichtigen.
- Trigger `anonymize_member_orders` auch `internal_note = ''` setzen lassen (oder Notiz bewusst dokumentieren).
- Export um Audit-Einträge zum Kunden und Kontaktanfragen mit gleicher E-Mail ergänzen.

---

## Mittel

### M1. Dashboard gibt Shop-Anfragen an Trainer ohne Recht „shop“ heraus

Ort: `internal/httpapi/dashboard.go:25` (`requireAdmin(ctx, permStaff)`) und `:94-99` (`memberOrdersToAPI(..., true)`)

Verifiziert: Ein Trainer ohne Zusatzrechte bekommt von `GET /api/admin/orders` 403, aber `GET /api/admin/dashboard` liefert `newOrders` mit Kundenname, E-Mail, Telefon, Positionen und `internalNote`. Das Konzept sieht „shop“ als Zusatzrecht vor (Konzept: Chef alles, Trainer Grundrechte plus freigegebene Zusatzrechte).

Fix: `newOrders` nur füllen, wenn `hasPerm(a, permShop)`. Sonst leere Liste (oder Feld weglassen) und das Frontend ausblenden. Die `internalNote` dort nicht mitliefern. Prüfen, ob die Mock-API hier identisch war und das Konzept bewusst abweicht.

### M2. Partielles Update eines Kurses setzt Wochentag und Plätze auf 0

Orte: `internal/httpapi/content_site.go:102` (`"day": c.Day`, `"spots": c.Spots` als `int16`/`int32`), `content_collections.go:185-186` (`int16(contentNum(item, "day"))`, `contentNum` erwartet `float64`)

Verifiziert: `POST /api/admin/collections/courses` mit `{"id": "<Kurs>", "title": "Kraft 2"}` (nur geänderte Felder, wie `strict=false` es erlaubt) liefert 200 und speichert `day: 0` (Sonntag) und `spots: 0`. Der Kurs erscheint danach sonntags, ist voll, und bestehende Buchungen laufen ins Leere. Das Admin-Frontend schickt vermutlich vollständige Formulare, der API-Vertrag erlaubt aber partielle Updates. Auch der bestehende Test prüft nur `end`.

Fix: In `contentLoadItem`/`contentCourseJSON` Zahlen als `float64` ausgeben (oder `contentNum` um `int16`, `int32`, `int` erweitern), oder beim Update direkt aus dem `store.Course` mergen. Test für Teil-Updates je Sammlung ergänzen.

### M3. Link-Prüfung lässt `/\host` durch (Open Redirect, Phishing-Link in Website-Inhalten)

Ort: `internal/httpapi/content_schema.go:65` (`cLinkRe`) und `:134` (`strings.HasPrefix(s, "//")`)

Verifiziert: `javascript:`, `data:`, `//host`, `JaVaScRiPt:` werden abgelehnt (gut). `/\evil.example` und `/%09/evil.example` bestehen die Regex (`/[^\s]*`). Browser behandeln `/\evil.example` in `href` wie `//evil.example`, also als Link auf eine fremde Domain, die in den CTA-Buttons, News-Links und Kachellinks wie ein interner Link aussieht. Betroffen sind alle `fLink`-Felder (Hero, CTA, Offers, News, Instagram, Social). Angreifer: ein Trainer mit „content“- oder „news“-Recht oder gestohlenes Konto.

Fix: Interne Links strenger prüfen: `^/[A-Za-z0-9._~!$&'()*+,;=:@%/-]*$` ohne Backslash, ohne `//` am Anfang und ohne `%09`/`%0a`/`%0d`. Alternativ den Link mit `net/url` parsen und prüfen, dass `u.Host == ""` bzw. das Schema in {http, https, mailto, tel} liegt. Gleiches im Frontend-Schema (`web/lib/admin-schema.ts`) angleichen. Externe `https`-Bilder in `cImageRe` erlauben Tracking-Pixel (Datenschutz). Besser nur `/assets` und `/uploads` zulassen.

### M4. Bild-Upload: Dateien landen nicht dort, wo Next sie ausliefert; WebP kaum geprüft

Orte: `internal/httpapi/content_upload.go:107-136`, `:43-49`; Gegenstück `web/app/uploads/[name]/route.ts`, `web/lib/data-paths.ts:24`

- Korrektheit: Die API schreibt nach `UPLOAD_DIR` (Standard `./uploads` auf dem API-Host) und antwortet mit `/uploads/<name>`. Next liefert `/uploads/:name` aber aus `public/uploads` bzw. `/tmp/mpt-uploads`. Ohne gemeinsames Dateisystem oder Proxy-Route ergibt das 404 für jedes hochgeladene Bild. Im Next-Mock liegt das Limit bei 5 MB, in Go bei 8 MB.
- Sicherheit (niedrig, solange die Dateien als Bild mit `nosniff` ausgeliefert werden): JPEG und PNG werden nur über `DecodeConfig` (Header) geprüft. WebP prüft nur `RIFF`, Länge und ersten Chunk-Namen, Rest der Datei beliebig (auch nach dem RIFF-Ende, weil nur `riff+8 <= len(b)` verlangt wird). Eine Datei mit gültigem Bildkopf und angehängtem Inhalt (Polyglot) wird gespeichert. Es gibt keine Quote, kein Aufräumen verwaister Dateien und keine Neukodierung.

Fix: Upload-Speicher festlegen (Objektspeicher oder gemeinsames Volume) und Auslieferung mit `Content-Type` aus Dateiendung, `X-Content-Type-Options: nosniff`, ohne Cookies (eigene Domain). Besser Bilder serverseitig neu kodieren (strippt Metadaten und Anhängsel, inkl. EXIF-GPS). Obergrenze für Gesamtgröße je Konto und Tag.

### M5. Gezielte Aussperrung einzelner Konten (auch des Chefs) ohne Authentifizierung

Orte: `auth_member.go:59-76`, `auth_admin.go:90-107` (`loginUserLimit`: 10 Fehlversuche in 15 Minuten je Benutzername/E-Mail)

Szenario: Wer den Admin-Benutzernamen (z. B. `chef`, steht oft im Impressum oder ist erratbar) oder die E-Mail eines Kunden kennt, schickt 10 falsche Anmeldungen und sperrt das Konto 15 Minuten. Wiederholt man das alle 15 Minuten, ist der Chef dauerhaft ausgesperrt. Es gibt keine Benachrichtigung und keinen Entsperr-Weg. Bei bekannter Benutzernamen-Liste lässt sich auch jeder Trainer sperren. Kombiniert mit H1 entfällt jede Eingrenzung über IP.

Fix: Sperre je Konto nur zusammen mit der IP-Kombination (Schlüssel `user+ip`) oder progressive Verzögerung statt harter Sperre (ab dem 5. Fehlversuch steigende Wartezeit nur für die Anfragen mit falschem Passwort, richtiges Passwort kommt weiter durch). Zusätzlich Captcha/Proof-of-Work nach Fehlversuchen und Mail bei Sperrung.

### M6. Kein sicherer Weg, den ersten Chef anzulegen; Seed bringt `admin`/`admin` mit

Orte: `cmd/api/main.go:60-77` (`seed -force` in production), `internal/seed/seed.go:122-138` (Seed-Admin mit scrypt-Hash des Mock-Passworts `admin`, `must_change_password = true`), `web/data/seed/admins.json`

Die API bietet keinen Befehl, um den ersten Chef anzulegen (z. B. `api admin create`). Wer produktiv starten will, hat nur den Demo-Seed (inkl. Demo-Kunden mit Passwort-Hashes aus dem Mock). Läuft er mit `-force`, existiert ein bekannter Chef-Zugang `admin`/`admin`. Auch im Dev-Betrieb ist das ein Admin mit Zugriff auf alle Daten, sobald die API erreichbar ist. Der erzwungene Passwortwechsel greift erst nach dem Login (und bis dahin nur die Passwort-Route).

Fix: CLI `api admin create --username --name` mit zufälligem Einmalpasswort (nur auf der Konsole) und `must_change_password = true`. Seed in production gar nicht erlauben (kein `-force`) und die Demo-Hashes nie in eine Produktiv-DB lassen. README um den Produktiv-Start ergänzen.

---

## Niedrig

### N1. Trainer kann Konten beliebiger Kunden übernehmen, Audit zeigt „member“

Ort: `internal/httpapi/adminmembers_gdpr.go:19-52` (`CreateMemberInvite`, `permStaff`), `auth_member.go:149-194` (`MemberActivate`)

Jeder Trainer bekommt im Klartext einen Einladungs-/Reset-Token für jeden Kunden (auch aktive mit Passwort), setzt darüber ein neues Passwort und ist als Kunde angemeldet. Laut Code-Kommentar und Konzept (Reset durch Trainer) gewollt. Die Aktivierung steht im Audit aber als `actor_type=member`, der Trainer erscheint nur bei `member.invite`. Kunden-Aktionen nach der Übernahme (Buchungen, Recap, Bestellungen, Passwortwechsel) sind nicht mehr vom Kunden zu unterscheiden.

Fix: Token nicht an den Trainer zurückgeben, sondern nur per Mail an die hinterlegte Adresse (Schritt 12). Mindestens die Aktivierung mit dem Verweis auf den Auslöser protokollieren (`details.invitedBy`). Einladungsgültigkeit für Resets kürzen (z. B. 1 bis 24 Stunden statt 7 Tage). Ein Reset sollte zusätzlich alle Sitzungen sofort beenden, nicht erst bei Aktivierung.

### N2. Lesezugriffe auf Gesundheitsdaten werden nicht protokolliert, kein MFA für Admin-Konten

Orte: `adminmembers_crud.go:56` (`GetAdminMember`), `ExportAdminMember` protokolliert (gut), `authz.go`

Das Änderungsprotokoll deckt nur Schreibzugriffe ab (plus Export). Für Art.-9-Daten ist Nachvollziehbarkeit von Lesezugriffen (wer hat wann welche Akte geöffnet) üblich und bei Verdacht auf Missbrauch durch Mitarbeitende entscheidend. Admin-Konten (Chef/Trainer mit Zugriff auf alle Akten) haben nur Passwort, Mindestlänge 8, kein MFA und keine Passwort-Blocklist.

Fix: `member.view` ins Audit (mit Rate-Begrenzung, damit die Tabelle nicht explodiert), MFA (TOTP) für Admin-Konten, Mindestlänge für Admin 12 Zeichen.

### N3. Öffentliche Endpunkte ohne Cache und ohne Obergrenze (Verstärkungs-DoS)

Orte: `content_site.go:139-231` (`contentSiteJSON`, alle Seiten, Produkte, Sammlungen, Blogbeiträge bis 60 000 Zeichen, unpaginiert), `booking_slots.go` (`GetSlots`), `middleware.go` (`Cache-Control: no-store` für alles)

Jede anonyme Anfrage an `GET /api/site` lädt den gesamten Inhalt aus der DB und serialisiert ihn. Mit vielen Blogbeiträgen sind das MB je Request. `GET /api/slots` macht fünf Abfragen. Es gibt kein Rate-Limit und kein Antwort-Caching. Der Pool hat nur 10 Verbindungen (`database.Connect`), eine Flut öffentlicher Anfragen verdrängt dann Logins und Buchungen.

Fix: Antwort für `/site` im Prozess cachen (ETag, Invalidierung bei jedem Content-Write, z. B. über `site_settings.version`), Blogbeiträge getrennt paginieren, Rate-Limit je IP (nach Behebung von H1) und größeren Pool oder getrennte Pools.

### N4. Kurs-Bearbeitung ohne Schutz bei künftigen Buchungen, Löschen mit TOCTOU

Orte: `content_collections.go:176-199` (`contentPersist`, `courses`), `:369-383` (`DeleteCollectionItem`)

- Bearbeiten von `start`, `day` oder `end` ändert nur den Kurs. Bestehende Buchungen speichern Titel und Uhrzeit als Kopie. Die Kundenansicht (`/member/me`) zeigt dann die alte Zeit, die Slot-Liste die neue; die Absagefrist der Buchung rechnet mit der alten Uhrzeit. Bei Wochentagswechsel hängen Buchungen an Tagen, an denen der Kurs nicht mehr stattfindet. Keine Benachrichtigung, keine Sperre (Löschen ist gesperrt, Bearbeiten nicht).
- Das Löschen prüft `CourseHasFutureBookings` unter `ContentLock("content:courses")`, Buchungen nehmen aber nur den Slot-Advisory-Lock. Eine parallele Buchung kann nach der Prüfung und vor dem Löschen eine Buchung für einen gelöschten Kurs anlegen (kein FK).
- Die Verringerung der Plätze (`spots`) löst kein Nachrücken oder Hinweis aus (nur `SetSlotSpots` tut das).

Fix: Beim Ändern von Tag/Zeit mit künftigen Buchungen verweigern (409) oder die Buchungen mitziehen und benachrichtigen. Beim Löschen zusätzlich die Slot-Sperre bzw. `SELECT ... FOR UPDATE` auf dem Kurs in der Buchungstransaktion nutzen.

### N5. Bestellungen und Terminanfragen: keine Frequenzbegrenzung, Gegenvorschlag kann in der Vergangenheit angenommen werden

Orte: `shop_member.go:96-224` (`PostOrder`), `appointments_member.go:104-131` (`RespondMemberAppointment`, `ApMemberAccept`)

- Ein angemeldeter Kunde kann unbegrenzt viele Bestellungen anlegen (nur 50 Positionen je Anfrage). Das füllt die Admin-Liste (`LIMIT 1000`, ältere fallen still heraus). Kein Idempotenz-Schlüssel, Doppelklick erzeugt zwei Anfragen.
- Nimmt ein Kunde einen Gegenvorschlag an, wird nicht geprüft, ob `proposal_date/start` noch in der Zukunft liegt.
- `ListAdminAppointments` (`LIMIT 2000`) und `ListOrders` (`LIMIT 1000`) schneiden ältere Datensätze ohne Hinweis ab.

Fix: Limit offener Bestellungen je Kunde (z. B. 5 `neu`), Idempotenz über Client-Token, Prüfung der Zukunft beim Annehmen, Pagination für Admin-Listen.

### N6. Vorbereitende Hinweise für den Mailversand (Schritt 12)

Orte: `content_contact.go:22-25` (Felder `Betreff`, `Name` erlauben `\n`, da `cleanText` Zeilenumbrüche behält), `content_settings.go` (`forms[].recipients`, `settings.*.recipients` änderbar mit Recht „content“)

- Sobald die Outbox Mails verschickt, ist Header-Injection über Betreff/Name möglich (`\n` in `Betreff`). Vor dem Versand Zeilenumbrüche aus allen Header-relevanten Feldern entfernen.
- Wer „content“ hat, kann die Empfängeradressen für Kontakt-, Buchungs- und Shop-Mails auf eine fremde Adresse umstellen und so Kundendaten abgreifen. Empfänger-Änderungen nur für den Chef oder mit Hinweismail an den Chef.
- Der Einladungs-Token darf nie in die Outbox (aktuell korrekt, nur Ablaufzeit).

### N7. Datenmodell: Schwachstellen ohne akute Wirkung

- `bookings` hat keinen Index auf `date` allein. `BkSlotCounts`, `BkListWeekBookings`, `MemDashCounts` filtern auf `date`, der Index `bookings_slot_idx` führt mit `course_id` (db/migrations/00004_booking.sql). Bei wachsender Tabelle Sequenzscan. Index `(date)` ergänzen.
- `slot_overrides.spots` und `courses.spots` haben in der DB keine Obergrenze (nur im Handler 0 bis 100). `bookings.participants` hat nur `jsonb_typeof = 'array'`, keine Strukturprüfung. In `participants` stehen `memberId`s anderer Kunden. Es gibt aktuell keinen Schreibpfad, aber `toAPIBooking` gibt das Feld an Kunden aus. Vor einem künftigen Schreibpfad `memberId` aus der Kundenausgabe entfernen.
- `audit_log`, `notifications` und `contact_messages` wachsen unbegrenzt (keine Aufbewahrungsfrist).
- Postgres-Verbindung: `sslmode=disable` in `.env.example`. In Produktion `verify-full` erzwingen. Daten ruhen unverschlüsselt in Postgres (Disk-Verschlüsselung/verschlüsselte Backups notwendig, Art. 32).

### N8. Weitere Kleinigkeiten mit Wirkung

- `/health` liefert die Build-Version (`s.version`, Git-Hash) ohne Authentifizierung. Für Produktion nur intern erreichbar machen oder Version weglassen.
- Session-Cookies ohne `__Host-`-Präfix und ohne Leerlauf-Timeout (Chef 12 h, Kunde 14 Tage absolut). Es gibt keine Sitzungsübersicht und kein „überall abmelden“ für Kunden.
- Späte Absage zählt als „teilgenommen“ (laut Konzept gewollt): Wer kurz vor Kursbeginn bucht und sofort „spät“ absagt, bekommt eine Einheit gutgeschrieben (Score, Recap-Sitzungen, `attendedCount30d`). Gegenmaßnahme: Buchung nicht später als X Stunden vor Beginn zulassen oder „späte Absage zählt nur, wenn Buchung älter als Frist“.
- `MemberBook` prüft das Buchungsfenster (`weeksAhead`) nur für das erste Datum. Bei Serien ist das letzte Datum bis `maxSeries` Wochen weiter (wie in der Mock-API, aber vermutlich nicht gewollt).
- Abweichung zur Mock-API: `waitlistAutoPromote` ist in Go standardmäßig aus (Mock: an). Passt zum Konzept („Warteliste mit Bestätigung“), die Mock-Seeds und das Verhalten sollten angeglichen werden, sonst Überraschungen beim Umstieg.
- Öffentliche `GET /api/site` enthält komplette `settings.recap`, `settings.checkup`, `settings.measure`, `settings.appointments`. Kein Personenbezug, aber interne Methodik (Check-up-Punkte) ist so für jeden lesbar. Falls nicht gewünscht, in `contentSiteJSON(public=true)` entfernen.
- `.gitignore` enthält nur `.env` und `bin/`. Das 20-MB-Binary `api/api` und `uploads/` (Kundenfotos aus dem Upload) sind nicht ignoriert und liegen als untracked im Repo-Baum. `/api`-Binary und `uploads/` eintragen.
- `store`-Structs tragen `json:"password_hash"`/`invite_hash`-Tags (`emit_json_tags: true`). Aktuell serialisiert kein Handler sie direkt, aber ein künftiger `json.Marshal(member)` würde Hashes ausgeben. `emit_json_tags: false` setzen.

---

## Geprüft und in Ordnung

- **Autorisierung je Endpunkt:** Alle 56 Operationen haben einen Handler. Die Prüfung der ersten Zeilen aller Handler (skriptgestützt) zeigt: nur Login, Logout, Invite/Activate, `GET /site`, `POST /contact` und die beiden Session-Abfragen arbeiten ohne `requireMember`/`requireAdmin` (gewollt, öffentlich). Rechte stimmen mit dem Konzept überein: Konten, Löschen und Export nur `permOwner`; Inhalte/Einstellungen/Seiten `content`; Sammlungen nach `contentCollections[...].perm`; News `news`; Shop-Admin `shop`.
- **Kein IDOR bei Kunden-Endpunkten:** `MemberCancel`, `RespondMemberAppointment`, `GetMemberOrders`, Serien-Absage (`BkListSeriesForMember`) arbeiten mit `member_id` aus der Sitzung. Die SQL-Abfragen sind auf `member_id` gescoped (`BkGetBookingForMember`, `ApGetForMemberForUpdate`, `ListOrdersByMember`). Admin-Unterressourcen (`SaveMemberItem`/`DeleteMemberItem`) prüfen immer die Zugehörigkeit zum Kunden (`MemGetPlan/Measurement/Checkup` mit `member_id`, `MemGetLog` mit `plan_id`, Check-up-Verknüpfungen zu Messung/Plan).
- **Rechte-Eskalation:** Trainer können sich keine Rechte geben (`UpdateAdminAccount` nur Chef, Test: Selbstbeförderung ergibt 403). Chef kann sich weder deaktivieren noch die Rolle entziehen; „mindestens ein aktiver Chef“ per `LOCK TABLE` serialisiert. Rechteänderung, Deaktivierung und fremder Passwort-Reset beenden Sitzungen; Rechte werden ohnehin pro Request aus der DB gelesen. Startpasswort-Wechsel wird in `requireAdmin` für alle Routen außer Session/Logout/Passwort erzwungen.
- **Passwort-Hashing und Timing:** argon2id (m=64 MiB, t=2, p=2), Salt je Hash, Konstantzeit-Vergleich, Dummy-Hash bei unbekanntem Konto, Parameter-Obergrenzen gegen manipulierte Hashes, Rehash von Legacy-scrypt. Gleiche Fehlermeldung für unbekanntes Konto, falsches Passwort und inaktives Konto. Rate-Limit-Sperre hängt nicht von der Existenz des Kontos ab (kein Orakel).
- **Sitzungen und Tokens:** 256-Bit-Zufall, nur SHA-256 gespeichert, Plausibilitätsprüfung vor DB-Zugriff, HttpOnly, SameSite=Lax, Secure in production erzwungen (`config.Load`). Logout löscht serverseitig. Passwortwechsel beendet andere Sitzungen. Einladungs-Token einmalig, atomar eingelöst (`ActivateMemberByInvite`), Ablauf geprüft, danach alle alten Sitzungen gelöscht.
- **Datenlecks (verifiziert per Test):** `GET /api/site` enthält keine `recipients`, `autoReply`, Kunden-IDs der Kursbeschränkung (Platzhalter `*`), keine Preise, keine News, keine Entwürfe. `GET /api/member/me` enthält weder `notes`, `internalNote`, `adminNote` noch `memberIds`. Check-up aus Kundensicht nur Flags und Kundennotiz. `ExportAdminMember` enthält keine Hashes. Fehlerantworten für 5xx sind generisch, Details nur im Log. Das Request-Log enthält keinen Query-String und keine Bodies; keine Passwörter oder Tokens in Logs. Audit-Details enthalten nur Feldnamen und Status, keine Gesundheitswerte.
- **Eingabevalidierung:** `contentSanitize` gibt nur bekannte Schlüssel weiter (Whitelist), Listen und Zahlen begrenzt; `javascript:`-Links werden abgelehnt; Datei-Upload nur über Magic Bytes, serverseitiger Zufallsname, `O_EXCL`, 0640, Pixel- und Größenlimit, kein SVG, kein Pfad aus dem Request. Messwerte, Plan-, Satz-, Check-up-Daten mit Bereichen und Größen begrenzt. Enums für Rolle, Rechte, Status, Aktion werden geprüft. Datum/Uhrzeit per Regex plus `time.Parse`. Kein String-SQL (`.Exec/.Query` nur in Seed/DB-Paketen), alles über sqlc.
- **Nebenläufigkeit (verifiziert per Last-Test):** 25 Kunden buchen gleichzeitig einen 5-Plätze-Termin (teils als 3-Wochen-Serie): genau 5 gebucht, 20 Warteliste, keine Fehler. Danach parallele Absagen und Buchungen: keine 500er, keine Überbuchung, keine Deadlocks (Slot-Sperren sortiert). Recap einmal je ISO-Woche (Unique plus Kundensperre), Einladung atomar, letzter Chef gesichert, Terminanfragen mit Advisory-Lock begrenzt.
- **CSRF/Header/Limits:** Origin-Prüfung für ändernde Methoden (fremde Origin und `Sec-Fetch-Site: cross-site` ergeben 403, `Origin: null` ebenfalls), Body-Limit 1 MiB (Upload 10 MiB) über `MaxBytesReader`, Server-Timeouts gesetzt, Sicherheits-Header vorhanden, `Cache-Control: no-store`. 900-KB-Passwort führt nicht zu Fehlern.
- **Zeit und Fristen:** Europe/Berlin durchgängig über `time.Date(..., loc)` und `AT TIME ZONE`; Absagefrist (Standard 6 h), späte Absage (`late_cancel`, zählt als teilgenommen, nur einzeln), Serien-Absage nur fristgerecht, PT-Absage 24 h, Admin-Absage ohne „spät“-Wirkung, Warteliste mit Bestätigung (Benachrichtigung statt Auto-Nachrücken) stimmen mit dem Konzept überein. Randdaten (`from=0000-01-01`, `9999-12-31`, `days=-3`) liefern 200 statt 500.
- **DSGVO-Löschung:** Kaskaden für Buchungen, Termine, Pläne, Logs, Sätze, Messungen, Check-ups, Recaps, Sitzungen, Benachrichtigungen; Shop-Anfragen anonymisiert (Trigger); Zielgruppen und Teilnehmerlisten werden bereinigt. Nur der Chef darf löschen und exportieren, beides wird protokolliert (Lücken siehe H3).
- **Abhängigkeiten:** Versionen (chi 5.5.0, pgx 5.13.0, x/crypto 0.59.0, goose 3.30.1) gelesen, `go vet` sauber. Eine Schwachstellen-Datenbank-Abfrage (govulncheck) wurde nicht ausgeführt.

## Nicht geprüft / offene Punkte

- Generierter Code (`internal/apigen`, `internal/store`) nur stichprobenartig. Das Verhalten von `oapi-codegen` bei falschem `Content-Type` und mehrfachen Multipart-Teilen wurde indirekt über Tests gesehen, nicht im Detail.
- Keine Schwachstellenprüfung der Abhängigkeiten gegen eine Datenbank (kein Netz-Tool im Review erlaubt). Vor Livegang `govulncheck ./...` ausführen.
- Verhalten hinter echtem Reverse Proxy, TLS-Konfiguration, Postgres-Härtung, Backups und Verschlüsselung ruhender Daten (Art. 32) liegen außerhalb des Repos.
- Das Rendering gespeicherter Texte im Frontend (Markdown in Blog/Legal, `mini-markdown.tsx` erzeugt keine Links, JSON-LD escaped `<`) wurde nur oberflächlich geprüft. Eine XSS-Prüfung der Next-Seiten war nicht Teil des Auftrags.
- Mailversand, Push und Outbox-Verarbeitung (Schritt 12) existieren noch nicht (siehe N6 für Voraussetzungen).
