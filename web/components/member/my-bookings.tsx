"use client";

import { useState } from "react";
import { useNow } from "@/hooks/use-now";
import { DAYS_LONG, MONTHS_LONG, addDays, iso, mondayOf, weekdayDate } from "@/lib/format";
import type { MemberEvent } from "@/lib/member-events";
import { bookingStart } from "@/lib/member-view";
import type { Booking } from "@/types/member";
import { CancelDialog, DetailsDialog } from "./booking-actions";
import { Pill } from "./ui";

interface Props {
  bookings: Booking[];
  /** Alle eigenen Termine (Kurse + PT/Check-up) für Kalender und Details */
  events: MemberEvent[];
  cancelHours: number;
  place: string;
}

const tone = (s: MemberEvent["status"]) => (s === "booked" || s === "confirmed" ? "ok" : s === "counter" ? "warn" : "info");
const label: Record<MemberEvent["status"], string> = { booked: "Gebucht", waitlist: "Warteliste", confirmed: "Bestätigt", requested: "Angefragt", counter: "Gegenvorschlag" };

/** Monatskalender mit Punkten an Tagen mit Terminen; ein Tag zeigt darunter seine Termine */
function MonthCalendar({ events, today, onOpen }: { events: MemberEvent[]; today: string; onOpen: (ev: MemberEvent) => void }) {
  const firstUpcoming = events.find((e) => e.date >= today)?.date ?? today;
  const [month, setMonth] = useState(firstUpcoming.slice(0, 7));
  const [sel, setSel] = useState(firstUpcoming);
  const [y, m] = month.split("-").map(Number);
  const first = new Date(y, m - 1, 1, 12);
  const start = mondayOf(first);
  const weeks = Math.ceil(((first.getDay() + 6) % 7 + new Date(y, m, 0).getDate()) / 7);
  const days = Array.from({ length: weeks * 7 }, (_, i) => addDays(start, i));
  const shift = (n: number) => {
    const d = new Date(y, m - 1 + n, 1, 12);
    setMonth(iso(d).slice(0, 7));
  };
  const dayEvents = events.filter((e) => e.date === sel);
  const sd = new Date(`${sel}T12:00:00`);

  return (
    <div>
      <div className="mcal">
        <div className="mcal-hd">
          <button type="button" aria-label="Voriger Monat" onClick={() => shift(-1)}>
            ‹
          </button>
          <b aria-live="polite">
            {MONTHS_LONG[m - 1]} {y}
          </b>
          <button type="button" aria-label="Nächster Monat" onClick={() => shift(1)}>
            ›
          </button>
        </div>
        <div className="mcal-grid" role="grid" aria-label="Monatskalender">
          {["Mo", "Di", "Mi", "Do", "Fr", "Sa", "So"].map((d) => (
            <div key={d} className="wd" aria-hidden="true">
              {d}
            </div>
          ))}
          {days.map((d) => {
            const ds = iso(d);
            const evs = events.filter((e) => e.date === ds);
            return (
              <button
                key={ds}
                type="button"
                className={`${d.getMonth() !== m - 1 ? "out" : ""} ${ds === today ? "today" : ""} ${ds === sel ? "on" : ""}`.trim()}
                aria-pressed={ds === sel}
                aria-label={`${weekdayDate(ds)}${evs.length ? `, ${evs.length} Termin${evs.length > 1 ? "e" : ""}` : ""}`}
                onClick={() => {
                  setSel(ds);
                  if (ds.slice(0, 7) !== month) setMonth(ds.slice(0, 7));
                }}
              >
                {d.getDate()}
                <i>
                  {evs.slice(0, 3).map((e) => (
                    <span key={e.id} className={e.status === "booked" || e.status === "confirmed" ? "" : "p"} />
                  ))}
                </i>
              </button>
            );
          })}
        </div>
      </div>
      <div className="mcal-day">
        <h3 className="muted">
          {DAYS_LONG[sd.getDay()]}, {weekdayDate(sel).replace(/^\S+\s/, "")}
        </h3>
        {dayEvents.length ? (
          <ul className="rows big">
            {dayEvents.map((e) => (
              <li key={e.id}>
                <div>
                  <b>{e.title}</b>
                  <small>
                    {e.start}–{e.end} Uhr{e.coach ? ` · ${e.coach}` : ""}
                  </small>
                </div>
                <div className="row-actions">
                  <Pill tone={tone(e.status)}>{label[e.status]}</Pill>
                  <button type="button" className="btn btn-ghost btn-sm" onClick={() => onOpen(e)}>
                    Details
                  </button>
                </div>
              </li>
            ))}
          </ul>
        ) : (
          <p className="empty">Keine Termine an diesem Tag.</p>
        )}
      </div>
    </div>
  );
}

export function MyBookings({ bookings, events, cancelHours, place }: Props) {
  const now = useNow();
  const [view, setView] = useState<"list" | "cal">("list");
  const [details, setDetails] = useState<MemberEvent | null>(null);
  const [cancel, setCancel] = useState<MemberEvent | null>(null);

  const active = bookings.filter((b) => b.status !== "cancelled");
  const upcoming = active.filter((b) => (now === null ? true : bookingStart(b).getTime() > now));
  const past = active.filter((b) => !upcoming.includes(b)).sort((a, z) => `${z.date} ${z.start}`.localeCompare(`${a.date} ${a.start}`));
  const evOf = (b: Booking) => events.find((e) => e.id === b.id);
  const today = now === null ? "" : iso(new Date(now));

  return (
    <div className="mybook">
      <div className="mybook-bar">
        <div className="seg-toggle" role="group" aria-label="Ansicht">
          <button type="button" className={view === "list" ? "on" : ""} aria-pressed={view === "list"} onClick={() => setView("list")}>
            Liste
          </button>
          <button type="button" className={view === "cal" ? "on" : ""} aria-pressed={view === "cal"} onClick={() => setView("cal")}>
            Kalender
          </button>
        </div>
        <a className="btn btn-ghost btn-sm" href="/api/member/calendar" download>
          In meinen Kalender übernehmen (.ics)
        </a>
      </div>

      {view === "cal" ? (
        today && <MonthCalendar events={events} today={today} onOpen={setDetails} />
      ) : upcoming.length === 0 ? (
        <p className="empty">Keine kommenden Buchungen.</p>
      ) : (
        <ul className="rows big">
          {upcoming.map((b) => {
            const ev = evOf(b);
            return (
              <li key={b.id}>
                <div>
                  <b>{b.title}</b>
                  <small>
                    {weekdayDate(b.date)} · {b.start} Uhr{b.seriesId ? " · Serie" : ""}
                  </small>
                </div>
                <div className="row-actions">
                  {b.status === "waitlist" ? <Pill tone="warn">Warteliste</Pill> : <Pill tone="ok">Gebucht</Pill>}
                  {ev && (
                    <>
                      <button type="button" className="btn btn-ghost btn-sm" onClick={() => setDetails(ev)}>
                        Details
                      </button>
                      <button type="button" className="btn btn-ghost btn-sm" onClick={() => setCancel(ev)}>
                        {b.status === "waitlist" ? "Austragen" : "Absagen"}
                      </button>
                    </>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
      )}
      <p className="note">Die .ics-Datei öffnet sich im Apple-, Google- oder Outlook-Kalender und trägt alle kommenden Termine mit Erinnerung 2 Stunden vorher ein.</p>
      {view === "list" && past.length > 0 && (
        <details className="fold">
          <summary>Vergangene Buchungen ({past.length})</summary>
          <ul className="rows">
            {past.map((b) => (
              <li key={b.id}>
                <div>
                  <b>{b.title}</b>
                  <small>
                    {weekdayDate(b.date)} · {b.start} Uhr
                  </small>
                </div>
                <Pill tone="off">{b.status === "waitlist" ? "Warteliste" : "Teilgenommen"}</Pill>
              </li>
            ))}
          </ul>
        </details>
      )}
      {details && <DetailsDialog ev={details} place={place} onClose={() => setDetails(null)} />}
      {cancel && <CancelDialog ev={cancel} cancelHours={cancelHours} onClose={() => setCancel(null)} />}
    </div>
  );
}
