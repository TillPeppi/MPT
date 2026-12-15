"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Modal } from "@/components/shared/modal";
import { useNow } from "@/hooks/use-now";
import { weekdayDate } from "@/lib/format";
import { eventMinutes, type MemberEvent } from "@/lib/member-events";
import { bookingStart } from "@/lib/member-view";

const STATUS: Record<MemberEvent["status"], string> = {
  booked: "Gebucht",
  waitlist: "Warteliste",
  confirmed: "Bestätigt",
  requested: "Angefragt",
  counter: "Gegenvorschlag",
};

/** Details zu einem Termin: Zeit, Dauer, Coach, Ort, Serie, Kalender-Export */
export function DetailsDialog({ ev, place, onClose }: { ev: MemberEvent; place: string; onClose: () => void }) {
  const facts: [string, string][] = [
    ["Wann", `${weekdayDate(ev.date)} · ${ev.start}–${ev.end} Uhr`],
    ["Dauer", `${eventMinutes(ev)} Min.`],
    ...(ev.coach ? ([["Coach", ev.coach]] as [string, string][]) : []),
    ["Ort", place],
    ["Status", STATUS[ev.status]],
    ...(ev.seriesId ? ([["Serie", "wöchentlich, gleicher Tag und gleiche Uhrzeit"]] as [string, string][]) : []),
  ];
  const exportable = ev.status === "booked" || ev.status === "confirmed";
  return (
    <Modal title={ev.title} onClose={onClose}>
      <div className="m-body">
        <dl className="facts">
          {facts.map(([k, v]) => (
            <div key={k}>
              <dt>{k}</dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
        {ev.kind === "booking" && <p className="note">Bitte mitbringen: Sportkleidung, saubere Hallenschuhe, Handtuch und etwas zu trinken.</p>}
        {ev.kind === "appointment" && ev.title.toLowerCase().includes("check") && <p className="note">Messung, Planübersicht und Gelenk-Screen (Überkopfkniebeuge). Bitte nüchtern kommen.</p>}
        <div className="m-actions">
          {exportable && (
            <a className="btn btn-ghost" href={`/api/member/calendar?id=${encodeURIComponent(ev.id)}`} download>
              Zum Kalender hinzufügen
            </a>
          )}
          <button type="button" className="btn btn-ghost" onClick={onClose}>
            Schließen
          </button>
        </div>
      </div>
    </Modal>
  );
}

/**
 * Eigene Bestätigung fürs Absagen (nicht dasselbe Fenster wie „Details“).
 * „Lieber verschieben“ sagt ab und führt direkt zur Wochenübersicht, um einen neuen Termin zu wählen.
 */
export function CancelDialog({ ev, cancelHours, onClose }: { ev: MemberEvent; cancelHours: number; onClose: () => void }) {
  const router = useRouter();
  const now = useNow();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const late = now !== null && bookingStart(ev).getTime() - now < cancelHours * 3_600_000;

  async function cancel(series: boolean, thenMove: boolean) {
    setBusy(true);
    setErr(null);
    try {
      const res = await fetch("/api/member/cancel", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ id: ev.id, series }),
      });
      const data = (await res.json().catch(() => ({}))) as { cancelled?: number; error?: string };
      if (!res.ok) throw new Error(data.error || "Absagen hat nicht geklappt.");
      if (thenMove) {
        router.push("/mitglieder/buchen?tab=woche");
        router.refresh();
        onClose();
        return;
      }
      setDone(data.cancelled && data.cancelled > 1 ? `${data.cancelled} Termine abgesagt.` : "Termin abgesagt.");
      router.refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Keine Verbindung zum Server.");
    } finally {
      setBusy(false);
    }
  }

  if (done) {
    return (
      <Modal title="Abgesagt" onClose={onClose}>
        <div className="m-body">
          <p className="okmsg" role="status">
            {done} {ev.status === "booked" ? "Dein Platz geht an die Warteliste." : ""}
          </p>
          <div className="m-actions">
            <Link className="btn btn-primary" href="/mitglieder/buchen?tab=woche" onClick={onClose}>
              Neuen Termin wählen
            </Link>
            <button type="button" className="btn btn-ghost" onClick={onClose}>
              Schließen
            </button>
          </div>
        </div>
      </Modal>
    );
  }

  return (
    <Modal title={ev.status === "waitlist" ? "Von der Warteliste nehmen?" : "Termin wirklich absagen?"} text={`${ev.title} · ${weekdayDate(ev.date)} · ${ev.start} Uhr`} onClose={onClose}>
      <div className="m-body">
        {late ? (
          <p className="err" role="alert">
            Absagen geht nur bis {cancelHours} Stunden vor Beginn. Bitte melde dich direkt im Studio.
          </p>
        ) : (
          <p className="note">Kostenlos, weil mehr als {cancelHours} Stunden vorher. {ev.status === "booked" ? "Dein Platz geht an die Warteliste." : ""}</p>
        )}
        {err && (
          <p className="err" role="alert">
            {err}
          </p>
        )}
        <div className="m-actions">
          {!late && ev.status === "booked" && (
            <button type="button" className="btn btn-primary" disabled={busy} onClick={() => cancel(false, true)}>
              Lieber verschieben
            </button>
          )}
          {!late && (
            <button type="button" className="btn danger-ghost" disabled={busy} onClick={() => cancel(false, false)}>
              {ev.status === "waitlist" ? "Ja, austragen" : ev.seriesId ? "Nur diesen Termin absagen" : "Ja, absagen"}
            </button>
          )}
          {!late && ev.seriesId && (
            <button type="button" className="btn danger-ghost" disabled={busy} onClick={() => cancel(true, false)}>
              Ganze Serie beenden
            </button>
          )}
          <button type="button" className="btn btn-ghost" disabled={busy} onClick={onClose}>
            Termin behalten
          </button>
        </div>
      </div>
    </Modal>
  );
}

/** Übersicht: nächster Termin mit „Details“ und „Absagen“ als zwei verschiedene Fenster */
export function NextUp({ ev, place, cancelHours }: { ev: MemberEvent | null; place: string; cancelHours: number }) {
  const [open, setOpen] = useState<"details" | "cancel" | null>(null);
  if (!ev) {
    return (
      <>
        <p className="muted">Kein Termin geplant.</p>
        <Link className="btn btn-primary btn-sm" href="/mitglieder/buchen?tab=woche">
          Training buchen
        </Link>
      </>
    );
  }
  return (
    <div className="nextup">
      <small className="muted">{weekdayDate(ev.date)}</small>
      <b className="big-line">
        {ev.start} <small>Uhr · {ev.title}</small>
      </b>
      {ev.coach && <span className="muted">mit {ev.coach}</span>}
      <div className="acts">
        <button type="button" className="btn btn-primary btn-sm" onClick={() => setOpen("details")}>
          Details
        </button>
        {ev.kind === "booking" && (
          <button type="button" className="btn btn-ghost btn-sm" onClick={() => setOpen("cancel")}>
            Absagen
          </button>
        )}
      </div>
      {open === "details" && <DetailsDialog ev={ev} place={place} onClose={() => setOpen(null)} />}
      {open === "cancel" && <CancelDialog ev={ev} cancelHours={cancelHours} onClose={() => setOpen(null)} />}
    </div>
  );
}
