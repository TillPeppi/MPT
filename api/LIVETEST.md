# Live-Mock-Test der MPT Go-API

Stand: 04.12.2026, ca. 18:00 bis 18:20 Uhr. Getestet wurde nur lesend und über HTTP bzw. SQL. Quellcode, Konfiguration und Seed-Dateien wurden nicht verändert. Testskripte und Logs liegen unter `/private/tmp/claude-501/-Users-tillpeppmoller-Documents-Privat-Websites-MPT/8e503118-2b03-4228-9e5b-3a4563e8a6e7/scratchpad/livetest/` (`lt.py`, `s*.py`, `res*.json`, `api.log`, `next.log`).

## 1. Aufbau

| Baustein | Einstellung |
| --- | --- |
| Postgres | Docker `api-db-1`, Port 5433, `go run ./cmd/api seed -reset`. Danach 2 Kunden, 1 Admin, 17 Kurse, 70 Buchungen, 1 Shop-Anfrage |
| Go-API | Binary aus `./cmd/api`, `ADDR=:8080`, `ALLOWED_ORIGINS=http://localhost:3000`, `TRUST_PROXY=true`, `APP_ENV=development`, `UPLOAD_DIR` im Scratchpad |
| Next.js | `API_URL=http://localhost:8080/api npx next dev -p 3000` (Frontend läuft damit gegen die Go-API) |
| Clients | Python-Harness (`urllib`, eigene Cookie-Verwaltung, `Origin: http://localhost:3000`), curl, psql |
| Uhrzeit | Fr 04.12.2026 ca. 18:00 Studio-Zeit. Spätabsage über einen angelegten Kurs heute 20:00 getestet |

Beide Server und Next wurden am Ende gestoppt (Ports 8080/3000 frei). `git status` unverändert gegenüber dem Start. Keine HTTP-5xx und keine Panics im API-Log (752 x 200, 43 x 201, 100 x 400, 177 x 401, 95 x 403, 59 x 404, 19 x 409, 5 x 413, 3 x 415, 33 x 429, 2 x 405).

### Benutzer und Rollen

| Benutzer | Rolle / Rechte | Zweck |
| --- | --- | --- |
| `admin` (adm_seed01) | Chef, Seed `admin/admin`, Passwort danach geändert | Szenario A, Hauptadmin |
| `chef2` | Chef (zweiter) | Gegenprobe Chef, DSGVO, Chef-gegen-Chef-Race |
| `trainer1` | Trainer ohne Zusatzrechte | Szenario B |
| `trainer2` | Trainer mit `news` | Szenario B, Deaktivierung |
| `trainer3` | Trainer mit `content`, `shop` | Positivprobe B |
| `fe1`, `zz1` | Trainer bzw. Chef (Hilfskonten, zz1 danach deaktiviert) | Frontend mit Startpasswort bzw. Mehrfach-Rechte-Test |
| `kunde1` bis `kunde5` (`@test.example`) | Kunden, per Admin angelegt, Einladung angenommen | Flows C, D, E, G (kunde5 = Tarif `pt`) |
| `race1` bis `race10` | Kunden | 10 parallele Buchungen |
| `demo@mpt.de` | Seed-Kunde mit Plänen und Messungen | Frontend-Seiten |

Hinweis: `lena@mpt.de` (Seed, offene Einladung) wurde nicht benutzt.

## 2. Ergebnis je Szenario

Die Zahlen sind automatisierte Einzelprüfungen (Statuscode plus Antwortinhalt). Fehlalarme des Testskripts (falsche Erwartung, Tippfehler, mein eigenes Rate-Limit) sind nachverfolgt und nicht mitgezählt.

| Szenario | Ergebnis | Prüfungen | Anmerkung |
| --- | --- | --- | --- |
| A Admin-Erstanmeldung, Konten, Rechte, Deaktivierung, letzter Chef | bestanden | ca. 75 | Startpasswort-Zwang (403 auf allen Endpunkten außer Session/Logout/Passwort), PW-Wechsel, Konten-CRUD, sofortige Sitzungsinvalidierung, letzter Chef nicht entfernbar. Gleichzeitiges gegenseitiges Deaktivieren (Race): immer 1 aktiver Chef |
| B Rollen und Rechte | bestanden | ca. 195 | Matrix 35 Endpunkte x 5 Rollen (trainer1, trainer2, trainer3, Kunde, anonym). Dashboard blendet Shop-Anfragen für Trainer ohne `shop` aus |
| C Kunden-Flow | bestanden (1 Befund, siehe F-02) | ca. 90 | Einladung, Login, Slots, Einzel-/Serienbuchung, Absage, Spätabsage, Recap, Shop, PT-Termin. Sitzungsende bei Deaktivierung, PW-Wechsel, Reset |
| D Warteliste und Parallelität | bestanden | ca. 23 | 2 Plätze/4 Kunden: 2 booked/2 waitlist. 10 parallele Buchungen auf letzten Platz: genau 5 von 5 belegt, 9 Warteliste. Gleicher Kunde 10 x parallel: 1 Buchung |
| E Isolation, IDOR, kaputte Eingaben | bestanden | ca. 53 | Fremde Buchung/Termin/Bestellung 404, Origin-Prüfung (6 Varianten), Enums, Injection-IDs, kaputtes JSON |
| F Sicherheit live | bestanden (Befunde F-06, F-07, F-08 sind Hinweise) | ca. 55 | Rate-Limit, Cookie-Flags, Security-Header, Leak-Grep. Nur 10 Prüfungen sind in `res*.json` abgelegt |
| G DSGVO | bestanden | 24 | Export, Löschkaskade, Anonymisierung, audit_log |
| H Frontend gegen Go | fehlgeschlagen (2 Befunde) | ca. 120 bestanden, 11 fehlgeschlagen | Alle öffentlichen, Mitglieder- und Admin-Seiten für Chef 200. Admin mit Startpasswort und Direktaufrufe von Trainern liefern 500 (F-01, F-04) |

### Kurzdetail je Szenario

**A.** `admin/admin` → Login 200, `mustChangePassword=true`. Dashboard, Site, Members, Accounts, Bookings, Orders, Appointments, POST Accounts: alle 403 „Bitte ändere zuerst dein Startpasswort.“ `/admin/session` und `/admin/password` erlaubt. Falsches aktuelles PW 400, zu kurz 400, Wechsel 200, danach volle Rechte; altes PW 401. Neue Konten starten alle mit `mustChangePassword=true` (auch Trainer). Doppelter Benutzername, Groß-/Kleinschreibung 409, falsche Rolle/Recht 400. Rechte vergeben/entziehen und PW-Reset beenden die Sitzung des Zielkontos sofort (401). Eigenes PW ändern beendet die anderen Sitzungen desselben Kontos. Deaktivierter Trainer: Sitzung 401, Login 401, nach Reaktivierung wieder möglich. Letzter Chef: `Du kannst dir die Chef-Rolle nicht selbst entziehen.` und `Du kannst dein eigenes Konto nicht deaktivieren.` Zwei Chefs gleichzeitig: ein Request 200, der andere 400.

**B.** Trainer ohne Rechte: 200/erlaubt für Dashboard, Site, Kunden (Liste, Akte, Messungen, Einladung), Buchungen, Plätze, Termine. 403 für Konten, Export, Löschen, Bestellungen, Settings, Seiten, alle Sammlungen (courses, team, events, products, news), Upload. `news`-Trainer darf nur `news`-Sammlung und Upload, sonst nichts Zusätzliches. `content`+`shop`-Trainer darf Settings/Seiten/Produkte/Bestellungen, nicht Konten/Export/Löschen. Kunden-Cookie und anonym: alle Admin-Endpunkte 401/403. Admin-Buchung ohne `force` bei vollem Termin: waitlist, mit `force`: booked über Kapazität. Cross-Member-Löschung einer Messung über fremden Pfad: 404.

**C.** Details siehe Protokoll in `res*.json`. Wichtige Ergebnisse: Doppelbuchung gleicher Termin liefert 200 mit `skipped: bereits gebucht`. Falscher Wochentag, Vergangenheit, > weeksAhead, ungültiges Datum, Serie > 12, weeks=0: 400. Tarif-/Gruppen-Beschränkung (`co11` nur `pt`, `co6` nur `golf`) greift. Absage vor Frist: Status `cancelled`; Serienabsage: 3 storniert. Spätabsage (Kurs heute 20:00, Absage um 18:03): 200, Buchung `cancelled` mit `lateCancel=true`, Platz sofort wieder frei (booked 0/6), `attendedCount30d` steigt um 1 (zählt als teilgenommen), Outbox `booking_cancelled` mit `late:true`. Recap: Skala 0/7, String, fehlende Pflichtfrage: 400. Server berechnet den Score selbst (übergebenes `score`, `scores`, `week` wird ignoriert; unbekannte Antwort-ID verworfen). Zweiter Recap in derselben Woche 409, 6 parallele: genau 1 Erfolg. Shop: Preis kam vom Server (2 x 34,90 = 69,80 trotz manipuliertem `price`/`total`), negative/0/Bruch-Menge, 100000, unbekanntes Produkt, ungültige Variante, ohne Einwilligung, anonym: 400/401. PT: < 24 h Vorlauf, falscher Typ, ungültige Uhrzeit, Vergangenheit 400. Gegenvorschlag → `counter` → Kunde `accept` → `confirmed`. Fremder Kunde antwortet auf den Termin: 404. Bestätigter PT-Termin: Absage durch Kunden bis 24 h vorher möglich, danach 409 mit Hinweis.

**D.** Siehe oben. Mit `waitlistAutoPromote=true` (Seed): Storno → erster Wartender wird sofort `booked` (Outbox `booking_promoted`). Mit `false`: alle Wartenden erhalten `waitlist_spot_free`, keiner rückt automatisch nach, der Wartende bestätigt per erneutem `POST /member/book` → `booked`; wer zu spät bestätigt, bleibt auf der Warteliste. Plätze erhöhen löst für die Wartenden `waitlist_spot_free` aus.

**E.** Alle Fremdzugriffe 404, Kunde B sieht keine Daten von Kunde A. Kunden-Cookie auf Admin und Admin-Cookie auf Member-Endpunkten 401/403. Mass-Assignment `POST /member/profile` (email, tariff, active, role, name, id) ändert nur das Telefon. Kaputtes JSON, leerer Body, Array, falsche Typen: 400. Body 2 MB: 413. Fremde Origin (`http://evil.example`, `null`, Präfix-Trick, anderer Port) auf Member- und Admin-POST/PUT/PATCH/DELETE, Login und Kontaktformular: 403. Falsche Enums (Anwesenheit, Termin-Aktion, Order-Status, Settings-Sektion, Sammlung, Ressource): 400/404. IDs mit SQL-Fragmenten, `../`, `%00`, 5000 Zeichen, Umlaute: 404/400, Datenbank intakt.

**F.** Siehe Abschnitt 4 (Verhalten) und die Befunde. Kunden- und öffentliche Antworten enthalten keine Felder `adminNote`, `internalNote`, `notes`, Check-up-Interna (`note`, Screen-Befunde), Passwort-/Einladungs-Hashes. `GET /api/site` (öffentlich): Entwürfe, News, Preise, `recipients` fehlen. Kunde sieht nur `customerNote` des Check-ups und weder interne Bestellnotiz noch `adminNote` seines Termins noch den Notizblock.

**G.** Chef-Export von kunde5 enthält Stammdaten inkl. Notizblock, Buchungen, Termine, Pläne, Messungen, Check-ups, Recaps, Shop-Anfragen (inkl. interner Notiz), Mitteilungen, Protokoll, passende Kontaktanfrage (die fremde nicht), `Content-Disposition: attachment`, kein Passwort-/Sitzungs-/Einladungs-Hash. Trainer: 403 auf Export und Löschen. Chef-Löschen: Buchungen, Termine, Pläne, Messungen, Check-ups, Recaps, Sitzungen, Outbox weg; Sitzung des Kunden sofort 401, Login 401. Bestellung bleibt als „Gelöschter Kunde“ (Name, E-Mail, Telefon, Notiz, interne Notiz leer, `member_id` NULL, Positionen erhalten). `contact_messages` mit seiner E-Mail gelöscht, fremde bleibt, Honeypot nie gespeichert. `audit_log`: Einträge, deren Akteur der Kunde war, haben leeren Namen und leere IP, kein Name/E-Mail des Kunden in `details`. Admin-Einträge zum Kunden behalten Admin-Name und Admin-IP (bewusst). SQL-DELETE und -UPDATE auf `audit_log` werden vom Trigger blockiert.

**H.** Öffentlich 200: `/`, `/kurse` (zeigt den per Go angelegten Kurs „LiveTest Spät“), `/shop`, `/team`, `/golf`, `/firmen`, `/training`, `/blog`, `/impressum`, `/datenschutz`, `/agb`, `/widerruf`, Login-Seiten. Ohne Login Redirect (307) von `/mitglieder` und `/admin`. Kunde (`demo@mpt.de` und kunde2): `/mitglieder`, `/buchen`, `/training`, `/recap`, `/historie`, `/messungen`, `/anfragen`, `/profil` je 200 mit Daten, ICS-Kalender korrekt, fremde Termin-/Buchungs-IDs im Kalender 404, CRLF-ID ohne Injection. Chef: `/admin`, `/kunden`, `/kunden/{id}`, `/buchungen`, `/termine`, `/inhalte`, `/inhalte/home`, `/sammlungen` (+ team, courses, products, news), `/anfragen`, `/einstellungen?tab=` mit allen 11 Tabs: je 200, keine Fehlertexte. Weitere Befunde siehe F-01 und F-04.

## 3. Befunde

Schwere: Hoch = blockiert den Livegang oder ist sicherheitsrelevant, Mittel = fachlich spürbar, Niedrig = Politur/Hinweis.

### F-01 Hoch: Admin mit Startpasswort kann das Frontend nicht benutzen (alle Seiten 500, auch die Passwort-Seite)

Betrifft jedes neue Konto (auch Trainer) und den Seed-Admin `admin/admin` bei der Erstanmeldung. Die Go-API verhält sich wie vorgesehen (403), aber das Frontend fängt es nicht ab: die Seiten rufen Backend-Daten ab, bevor sie das Passwort-Panel zeigen.

Reproduktion (Next läuft gegen Go, Chef eingeloggt in `adm.jar`):

```bash
curl -s -b adm.jar -H 'Origin: http://localhost:3000' -H 'content-type: application/json' \
  -d '{"username":"fe9","name":"Test","password":"Startpasswort-1!","role":"trainer","permissions":[]}' localhost:8080/api/admin/accounts
curl -s -c fe.jar -H 'Origin: http://localhost:3000' -H 'content-type: application/json' \
  -d '{"username":"fe9","pass":"Startpasswort-1!"}' localhost:3000/api/admin/login      # {"ok":true}
curl -s -o /dev/null -w '%{http_code}\n' -b fe.jar localhost:3000/admin                  # 500
curl -s -o /dev/null -w '%{http_code}\n' -b fe.jar 'localhost:3000/admin/einstellungen?tab=passwort'   # 500
```

Erwartet: Umleitung auf oder Anzeige des Passwort-Panels (`PasswordPanel`), alle anderen Seiten Hinweis/Redirect. Tatsächlich: HTTP 500 auf `/admin`, `/admin/einstellungen?tab=passwort`, `/admin/kunden`, `/admin/buchungen`, `/admin/termine`, `/admin/inhalte`, `/admin/anfragen`.

Server-Log (`next.log`): `ApiError: Bitte ändere zuerst dein Startpasswort.` (403) in `lib/remote-admin-backend.ts:22` aus `app/admin/(panel)/page.tsx:12` (`adminBackend.dashboard`) und `app/admin/(panel)/einstellungen/page.tsx:17` (`adminBackend.site`, läuft vor `PasswordPanel`). Der Passwortwechsel selbst funktioniert über `POST /api/admin/password` (200) und danach laufen alle Seiten.

Ursache: `app/admin/(panel)/layout.tsx:16` zeigt nur eine Warnleiste, die Seiten rufen trotzdem `adminBackend.*` auf. Der Mock hat den Zwang nicht erzwungen. Mögliche Abhilfe: Wenn `admin.mustChangePassword`, im Panel-Layout/Seiten nur das Passwort-Panel rendern (ohne `site`/`dashboard`) bzw. auf `/admin/einstellungen?tab=passwort` umleiten, und dort `adminBackend.site` überspringen.

### F-02 Mittel: Erfolgreiche Einladungsaktivierungen zählen gegen das Rate-Limit (5 pro 5 min und IP)

`MemberActivate` reserviert mit `inviteLimit.Allow(key)` und gibt die Reservierung bei Erfolg nicht frei (`api/internal/httpapi/auth_member.go:203`; `GetMemberInvite` ruft dagegen `Undo` auf, Zeile 189). Die 6. erfolgreiche Aktivierung innerhalb von 5 Minuten von derselben IP bekommt 429 „Zu viele Fehlversuche“. Wenn viele Kunden gleichzeitig (z. B. im Studio-WLAN, hinter demselben NAT) ihre Einladung annehmen, werden Unbeteiligte ausgesperrt.

Reproduktion: Auf frisch gestarteter API 6 Kunden per `POST /api/admin/members` anlegen, je `POST /api/admin/members/{id}/invite`, dann nacheinander `POST /api/member/activate {"token":…,"pass":"Passwort-lang-1!"}` von derselben IP. Aktivierung 1 bis 5: 200, Aktivierung 6: 429. (Im Test beobachtet: nach einem API-Neustart 2 + 3 erfolgreiche Aktivierungen, dann 7 x 429.) Zusätzlich zählt jeder abgelehnte Versuch (abgelaufenes oder verbrauchtes Token) einmal; das ist gewollt.

### F-03 Mittel: Hochgeladene Bilder werden nicht ausgeliefert (404)

Upload klappt (`POST /api/admin/upload` → `{"path":"/uploads/<name>.png"}`, 200), die Datei liegt im `UPLOAD_DIR` der API. Aber `GET /uploads/<name>.png` liefert 404, sowohl an der Go-API (`:8080/uploads/…`, `:8080/api/uploads/…`) als auch am Frontend (`:3000/uploads/…`). Auch der Upload über die Next-Route (`POST :3000/api/admin/upload`) liefert einen Pfad, der anschließend 404 ergibt (Next schreibt nichts; Go schreibt in sein eigenes Verzeichnis).

Reproduktion: `curl -b adm.jar -H 'Origin: http://localhost:3000' -F 'file=@t.png;type=image/png' localhost:8080/api/admin/upload`, dann `curl -I localhost:3000/uploads/<name>.png` → 404.

Erwartet: Bild erreichbar. Ursache: bekannte, im README („Upload-Auslieferung“) dokumentierte Lücke (gemeinsames Volume oder Proxy-Route fehlt). Vor Livegang entscheiden. Positiv: Typ-Prüfung greift (SVG/Skript als `image/png` oder `image/svg+xml` 415, 9 MB 413, ohne Datei 400, fremde Origin 403, Trainer ohne Rechte 403). Die Pixel-Dimensions-Grenze (12000 x 12000) wurde nicht aussagekräftig getestet, weil mein Testbild schon an der Header-Prüfung scheiterte.

### F-04 Niedrig: Direktaufruf gesperrter Admin-Seiten liefert 500 statt Hinweis

Trainer ohne Recht `shop` (Anfragen) bzw. ohne Chef-Rolle (Konten) rufen `/admin/anfragen` oder `/admin/einstellungen?tab=konten` direkt auf: Go antwortet korrekt 403 „Dafür fehlt dir die Berechtigung.“, Next zeigt HTTP 500. Stellen: `app/admin/(panel)/anfragen/page.tsx:10` (`adminBackend.orders`), `app/admin/(panel)/einstellungen/page.tsx:28` (`adminBackend.accounts`), beide über `lib/remote-admin-backend.ts:22`. Betroffen im Test: `trainer1` und `trainer2` (je 2 von 16 Seiten). Über das Menü vermutlich nicht erreichbar, ob die Links ausgeblendet sind, wurde nicht geprüft.

Reproduktion: Login als `trainer1` über `:3000/api/admin/login`, dann `GET :3000/admin/anfragen` → 500.

### F-05 Niedrig (Konfiguration): Seed-Werte weichen vom Konzept ab

- `web/data/site.json:88`: `booking.cancelHours = 12`. Konzept: Kleingruppe 6 Stunden (Code-Default in `booking_common.go`: 6). Ein Kurs, der in 6 bis 12 Stunden beginnt, wird bei Absage als „späte Absage“ gewertet (aus der Konfiguration abgeleitet, der Grenzfall wurde nicht separat getestet).
- `booking.waitlistAutoPromote = true`: Wartende rücken sofort nach, nur der Erste wird informiert (`booking_promoted`). Konzept: Warteliste „mit Bestätigung“ (`waitlist_spot_free`, Bestätigung per erneutem Buchen). Der Bestätigungsmodus funktioniert (`false`), ist aber nicht der Seed-Standard.
- Das PT-Fenster von 24 h ist korrekt umgesetzt (409 mit Hinweis innerhalb von 24 h).

### F-06 Niedrig: Keine Längenbegrenzung bei freien Texten

Eine Shop-Anfrage mit 10 000 Zeichen in `customer.note` wird angenommen (200, `MPT-1003`) und gespeichert; ebenso eine Recap-Notiz mit 5000 Zeichen (201). Nur das allgemeine Body-Limit (2 MB → 413) greift. Mögliche Folge: unnötig große Zeilen. Reproduktion: `POST /api/order` mit `customer.note` aus 10 000 Zeichen, `variant` gültig.

### F-07 Niedrig: Tarif eines Kunden wird nicht gegen bekannte Tarife geprüft

`POST /api/admin/members {"name":"T","email":"e@x.de","tariff":"gold"}` → 201. Es gibt nur `kleingruppe` und `pt`. Folge: Kunde mit unbekanntem Tarif sieht vermutlich keine tarifgebundenen Kurse.

### F-08 Niedrig: Kleinigkeiten der Eingabeprüfung

- Nachgestellte JSON-Werte (`{"…"}{"x":1}`) und unbekannte Felder werden stillschweigend akzeptiert (erster Wert gilt).
- `POST` mit `Content-Type: text/plain` wird wie JSON verarbeitet. Der CSRF-Schutz hängt damit allein an der Origin-Prüfung und `SameSite=Lax`.
- JSON `null` als Body ergibt `404 Kurs unbekannt.` statt `400 Ungültige Anfrage.`
- Fehlt der Origin-Header ganz (curl), wird die Anfrage akzeptiert. Das ist für Server-zu-Server-Aufrufe gewollt, schützt aber nur Browser.
- `PUT /api/admin/settings/{section}` ignoriert flache Bodies stillschweigend (200, nichts gespeichert): erwartet wird die verschachtelte Form `{"settings":{"booking":{…}}}`. Das Mock-Verhalten ist identisch, aber ein unbekannter Schlüssel liefert weder Fehler noch Hinweis.
- Admin darf Buchungen und Platzänderungen in der Vergangenheit anlegen (200/201). Vermutlich beabsichtigt (Nachtragen), nur dokumentiert.

### F-09 Hinweis: Cookies, Header, Spätabsage-Rückmeldung

- Cookies: `mpt_member` (14 Tage) und `mpt_admin` (12 h): `Path=/; HttpOnly; SameSite=Lax`. `Secure` fehlt in `APP_ENV=development` (Produktion nicht testbar). Der Next-Mock dokumentierte für den Admin `SameSite=Strict`, die Go-API setzt `Lax`. Logout löscht per `Max-Age=0`.
- Header jeder Antwort: `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Cross-Origin-Resource-Policy: same-site`, `Cache-Control: no-store`. Kein `Server`/`X-Powered-By`. Kein HSTS (gehört an den Proxy). Kein CORS (Preflight 405; wird nur serverseitig über Next aufgerufen).
- Spätabsage: Die Antwort von `POST /member/cancel` (`{ok, cancelled}`) sagt dem Kunden nicht, dass die Absage „spät“ war und die Stunde zählt. `lateCancel` steht nur in der Buchung und in der Outbox. In der Admin-Slotansicht erscheint die späte Absage nicht unter den Teilnehmern (Teilnehmerliste leer).
- Das API-Log schreibt als `ip` die Socket-Adresse (`[::1]:port`), nicht die ausgewertete Client-IP. Für Forensik hinter Proxy unpraktisch.

## 4. Sicherheitsverhalten (Szenario F, dokumentiert)

- **Login-Rate-Limit (Mitglied und Admin):** 5 Fehlversuche, ab dem 6. HTTP 429 mit Hinweistext. Auch das richtige Passwort wird während der Sperre abgewiesen. Gleiche IP mit 7 verschiedenen Konten: ab dem 6. Versuch 429.
- **Aufbau der Limits (Quelltext, bestätigt live):** IP 5 pro 5 min, Konto+Netz 10 pro 15 min, Konto gesamt 100 pro Stunde. Ein verteilter Angriff mit 8 wechselnden IPs auf ein Konto sperrte das Konto nicht (Opfer konnte sich danach anmelden), er kommt auf bis zu 100 Versuche pro Stunde.
- **X-Forwarded-For:** Mit `TRUST_PROXY=true` und Absender 127.0.0.1 (vertrauter Proxy) wird `X-Forwarded-For` ausgewertet, von rechts der erste nicht vertraute Eintrag. Wechselnde öffentliche Adressen im Header umgehen daher das IP-Limit (7/7 Fehlversuche mit rotierender XFF auf `trainer2` blieben 401), das Konto-Limit greift weiterhin. Private Adressen (z. B. `10.x`) im Header werden übersprungen (Fallback auf Socket-Adresse). Aus der Sicht eines nicht vertrauten Absenders ließ sich das lokal nicht prüfen (alles kommt von 127.0.0.1).
- **Konto-Enumeration:** Antwort und Laufzeit bei bekannter und unbekannter E-Mail gleich (32 ms gegen 33 ms, identische Fehlermeldung).
- **Zugriffsschutz allgemein:** gefälschtes oder SQL-artiges Cookie 401, Sitzungen werden bei Deaktivierung, PW-Wechsel, Reset und Löschen sofort beendet.

## 5. Gesamturteil

Die Go-API ist im Test fachlich und sicherheitstechnisch solide: Rollenmodell, Startpasswort-Zwang, Sitzungsinvalidierung, Mandantentrennung (404 statt 403 bei fremden IDs), Origin-Prüfung, serverseitige Preisberechnung, Wartelisten-Logik unter Last (keine Überbuchung bei 10 parallelen Requests), DSGVO-Export und -Löschung samt Anonymisierung sowie das Änderungsprotokoll verhalten sich wie vorgesehen. Es gab keine 5xx-Antworten und keine Panics.

Nicht livetauglich ist zurzeit das Zusammenspiel mit dem Frontend: F-01 verhindert die Erstanmeldung jedes neuen Admin-Kontos (auch `admin/admin`) über die Oberfläche. Vorher beheben. F-02 (Aktivierungs-Limit) und F-03 (Uploads nicht ausgeliefert) sind vor dem Betrieb ebenfalls zu klären. Der Rest sind Politur und Konfigurationsabweichungen (F-04 bis F-09).
