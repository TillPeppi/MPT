"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";
import { Pill } from "@/components/member/ui";
import { adminApi, errMsg } from "./api";
import { useToast } from "./toast";
import type { AdminCheckin, CheckinStation } from "@/types/admin";

const clock = (isoTs: string): string => new Date(isoTs).toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" });
const OUT_LABEL: Record<string, string> = { member: "selbst", staff: "vom Team", auto: "automatisch" };

/** Tagesliste: wer ist da, wer war da; von Hand ein- und auschecken. */
export function CheckinDay({ date, today, checkins, members }: { date: string; today: string; checkins: AdminCheckin[]; members: { id: string; name: string }[] }) {
  const router = useRouter();
  const toast = useToast();
  const [memberId, setMemberId] = useState("");
  const [busy, setBusy] = useState(false);
  const inside = new Set(checkins.filter((c) => !c.checkedOutAt).map((c) => c.memberId));

  async function act(id: string, action: "in" | "out") {
    setBusy(true);
    try {
      await adminApi("POST", "/api/admin/checkins", { memberId: id, action });
      toast.success(action === "in" ? "Eingecheckt." : "Ausgecheckt.");
      if (action === "in") setMemberId("");
      router.refresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="adm-card">
      <header>
        <h2>{date === today ? "Heute" : new Date(`${date}T12:00:00`).toLocaleDateString("de-DE", { weekday: "long", day: "numeric", month: "long" })}</h2>
        <form className="adm-ci-date" onSubmit={(e) => e.preventDefault()}>
          <label className="sr-only" htmlFor="ci-date">
            Tag
          </label>
          <input id="ci-date" className="adm-in-sm" type="date" value={date} max={today} onChange={(e) => router.push(e.target.value && e.target.value !== today ? `/admin/checkin?date=${e.target.value}` : "/admin/checkin")} />
        </form>
      </header>

      {date === today && (
        <div className="adm-row">
          <div className="adm-field">
            <label htmlFor="ci-m">Kunde von Hand einchecken (z. B. ohne Handy)</label>
            <select id="ci-m" value={memberId} onChange={(e) => setMemberId(e.target.value)}>
              <option value="">Kunde wählen …</option>
              {members
                .filter((m) => !inside.has(m.id))
                .map((m) => (
                  <option key={m.id} value={m.id}>
                    {m.name}
                  </option>
                ))}
            </select>
          </div>
          <div>
            <button type="button" className="btn btn-primary adm-b" disabled={busy || !memberId} onClick={() => act(memberId, "in")}>
              Einchecken
            </button>
          </div>
        </div>
      )}

      {checkins.length === 0 ? (
        <p className="adm-empty">An diesem Tag hat noch niemand eingecheckt.</p>
      ) : (
        <div className="tscroll">
          <table className="adm-table">
            <thead>
              <tr>
                <th>Kunde</th>
                <th>Rein</th>
                <th>Raus</th>
                <th className="hide-sm">Über</th>
                <th>
                  <span className="sr-only">Aktion</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {checkins.map((c) => (
                <tr key={c.id}>
                  <td>{c.memberName}</td>
                  <td>{clock(c.checkedInAt)}</td>
                  <td>{c.checkedOutAt ? `${clock(c.checkedOutAt)}${c.outSource ? ` (${OUT_LABEL[c.outSource] ?? c.outSource})` : ""}` : <Pill tone="ok">im Studio</Pill>}</td>
                  <td className="hide-sm">{c.source === "staff" ? "Team" : (c.station ?? "Station")}</td>
                  <td>
                    {!c.checkedOutAt && (
                      <button type="button" className="btn btn-ghost adm-b sm" disabled={busy} onClick={() => act(c.memberId, "out")}>
                        Auschecken
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

/** Stationen (nur Chef): anlegen, Link für NFC-Tag/QR-Code einmal anzeigen, neuen Code erzeugen, deaktivieren. */
export function StationsAdmin({ stations }: { stations: CheckinStation[] }) {
  const router = useRouter();
  const toast = useToast();
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [shown, setShown] = useState<{ name: string; link: string } | null>(null);

  const linkOf = (code: string) => `${window.location.origin}/mitglieder/checkin?t=${encodeURIComponent(code)}`;

  async function run(fn: () => Promise<{ station: CheckinStation; token?: string } | void>, msg: string) {
    setBusy(true);
    try {
      const res = await fn();
      if (res && res.token) setShown({ name: res.station.name, link: linkOf(res.token) });
      toast.success(msg);
      router.refresh();
    } catch (e) {
      toast.error(errMsg(e));
    } finally {
      setBusy(false);
    }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast.success("Link kopiert.");
    } catch {
      toast.error("Kopieren nicht möglich. Bitte markiere den Link und kopiere ihn von Hand.");
    }
  }

  return (
    <section className="adm-card">
      <header>
        <h2>Stationen (NFC-Tag / QR-Code)</h2>
      </header>
      <p className="muted">
        Jede Station hat einen geheimen Link. Schreib ihn mit einer NFC-App auf den Tag am Eingang oder druck ihn als QR-Code aus. Der Link wird nur einmal angezeigt; wenn er
        verloren geht oder nach außen gelangt, erzeuge einen neuen (der alte Tag funktioniert dann nicht mehr).
      </p>

      {shown && (
        <div className="adm-warn" role="status">
          <p>
            <b>Link für „{shown.name}“</b> (wird nur jetzt angezeigt):
          </p>
          <input className="adm-in" readOnly value={shown.link} onFocus={(e) => e.currentTarget.select()} aria-label="Check-in-Link" />
          <div className="adm-actions">
            <button type="button" className="btn btn-primary adm-b sm" onClick={() => copy(shown.link)}>
              Link kopieren
            </button>
            <button type="button" className="btn btn-ghost adm-b sm" onClick={() => setShown(null)}>
              Fertig
            </button>
          </div>
        </div>
      )}

      {stations.length > 0 && (
        <ul className="adm-list">
          {stations.map((s) => (
            <li key={s.id} className="adm-ci-station">
              <span>
                <b>{s.name}</b> <Pill tone={s.active ? "ok" : "off"}>{s.active ? "aktiv" : "aus"}</Pill>
                <small className="muted"> · {s.lastUsedAt ? `zuletzt ${new Date(s.lastUsedAt).toLocaleString("de-DE", { dateStyle: "short", timeStyle: "short" })}` : "noch nie benutzt"}</small>
              </span>
              <span className="adm-actions">
                <button type="button" className="btn btn-ghost adm-b sm" disabled={busy} onClick={() => window.confirm(`Neuen Link für „${s.name}“ erzeugen? Der alte Tag funktioniert danach nicht mehr.`) && run(() => adminApi("POST", `/api/admin/checkin-stations/${s.id}`, { rotateToken: true }), "Neuer Link erzeugt.")}>
                  Neuer Link
                </button>
                <button type="button" className="btn btn-ghost adm-b sm" disabled={busy} onClick={() => run(() => adminApi("POST", `/api/admin/checkin-stations/${s.id}`, { active: !s.active }), s.active ? "Station deaktiviert." : "Station aktiviert.")}>
                  {s.active ? "Deaktivieren" : "Aktivieren"}
                </button>
              </span>
            </li>
          ))}
        </ul>
      )}

      <form
        className="adm-row"
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim()) run(async () => {
            const res = await adminApi<{ station: CheckinStation; token?: string }>("POST", "/api/admin/checkin-stations", { name });
            setName("");
            return res;
          }, "Station angelegt.");
        }}
      >
        <div className="adm-field">
          <label htmlFor="st-n">Neue Station</label>
          <input id="st-n" type="text" maxLength={80} placeholder="z. B. Eingang" value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        <div>
          <button type="submit" className="btn btn-primary adm-b" disabled={busy || !name.trim()}>
            Anlegen
          </button>
        </div>
      </form>
    </section>
  );
}
