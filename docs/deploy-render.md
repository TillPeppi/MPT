# Testbetrieb: Go-API auf Render (Free) + Frontend auf Vercel

Ziel: Die Go-API läuft kostenlos auf Render, das Next.js-Frontend auf Vercel nutzt sie über `API_URL`.

Schon erledigt (im Repo, Branch `nextjs-frontend`):
- `api/Dockerfile` und `api/.dockerignore`: statisches Go-Binary in einem minimalen Image
- `render.yaml`: Render-Blueprint, legt Datenbank **und** Webservice in einem Schritt an
- `go.mod` aufgeräumt, Linux-Build geprüft

Du klickst nur noch bei Render und Vercel, das dauert ungefähr 10 Minuten.

---

## Schritt 1: Render-Blueprint anlegen (DB + API in einem)

1. Render-Dashboard → **New** → **Blueprint**.
2. GitHub-Repo **TillPeppi/MPT** auswählen. Falls es nicht in der Liste steht: „Configure GitHub“ → Render Zugriff auf das Repo geben.
3. Branch **`nextjs-frontend`** wählen, Blueprint-Pfad `render.yaml` (Standard).
4. Render zeigt die beiden Ressourcen an: `mpt-db` (Postgres, Free) und `mpt-api` (Web Service, Free). Einen Namen für den Blueprint vergeben → **Apply** / **Deploy Blueprint**.
5. Warten, bis `mpt-api` **Live** zeigt. Der erste Build dauert etwa 3–5 Minuten. Beim Start legt die API die Tabellen selbst an (`MIGRATE_ON_START=true`).

> Hast du schon „New → Web Service“ angefangen: abbrechen und den Blueprint nehmen. Der legt die Datenbank mit an und verdrahtet `DATABASE_URL` automatisch.

**Prüfen:** Die URL steht oben im Service, z. B. `https://mpt-api.onrender.com`. Rufe auf:

```
https://mpt-api.onrender.com/health/ready
```

Erwartet: `{"database":"up","status":"ok"}`

## Schritt 2: Demo-Daten einspielen

Render Free hat keine Shell, deshalb läuft das vom Mac aus.

1. Render → **mpt-db** → **Connect** → **External Database URL** kopieren.
2. Die URL hier im Chat an Claude geben, dann spielt Claude die Daten ein. Oder selbst ausführen:

```bash
cd api && DATABASE_URL='<External Database URL>' go run ./cmd/api seed -reset
```

Danach gibt es dieselben Demo-Daten wie im Mock. **Admin-Login: `admin` / `admin`**, beim ersten Login muss das Passwort geändert werden. Kunden-Login: `demo@mpt.de` / `mpt-demo-2026` (weitere Zugänge: `web/README.md`, Abschnitt „Demo-Zugänge“).

## Schritt 3: Vercel auf die API umstellen

1. Vercel → Projekt → **Settings** → **Environment Variables**.
2. Neue Variable anlegen:
   - Key: `API_URL`
   - Value: `https://mpt-api.onrender.com/api` (deine Render-URL + `/api`)
   - Environments: Production (und Preview, falls gewünscht)
3. **Deployments** → letztes Deployment → **⋯** → **Redeploy**. Ohne Redeploy greift die Variable nicht.

Ab jetzt laufen Website, Kundenbereich und Admin gegen Go. Den Demo-Login, der jedes Passwort annimmt, gibt es dann nicht mehr.

## Schritt 4: Durchklicken

- Website lädt (Inhalte kommen aus der DB)
- `/admin` → Login `admin` / `admin` → neues Passwort → Dashboard
- `/mitglieder/login` → Login mit einem Demo-Kunden → Buchen, Training

---

## Was der Free-Plan nicht kann

| Punkt | Folge | Abhilfe |
|---|---|---|
| Service schläft nach 15 min ohne Aufrufe ein | erster Aufruf danach braucht 30–60 s | für Tests okay; oder Uptime-Ping alle 10 min |
| Dateisystem ist flüchtig | hochgeladene Bilder sind nach Neustart/Deploy weg | später S3/R2 (Plan Schritt 13) |
| Free-Postgres läuft nach **30 Tagen** ab | Daten weg, DB muss neu angelegt werden | Neon Free nutzen (läuft nicht ab), URL als `DATABASE_URL` im Service eintragen |
| Login-Rate-Limit zählt pro IP | alle Vercel-Aufrufe teilen sich wenige IPs | für den Test egal |
| `autoDeploy: false` | Push löst kein Deploy aus | in Render „Manual Deploy → Deploy latest commit“ |

## Wenn etwas schiefgeht

- **Build schlägt fehl:** Render → mpt-api → **Logs**. Den Fehlertext an Claude geben.
- **`/health/ready` liefert `database: down`:** `DATABASE_URL` im Service prüfen (Environment), DB und Service müssen in derselben Region sein (Frankfurt).
- **Frontend zeigt weiter Mock-Daten:** `API_URL` gesetzt, aber nicht neu deployt.
- **Login klappt nicht, kein Cookie:** `COOKIE_SECURE=true` braucht HTTPS. Vercel und Render sind beide HTTPS, also passt das. Lokal mit `http://` geht es nicht.
