import type { MemberMe } from "@/types/member";
import type { SiteData } from "@/types/site";
import { endOf, toMin } from "./format";

/* Termine des Kunden als einheitliche Liste (Kurse + PT/Check-up): für Kalender-Ansicht, .ics-Export und „Nächster Termin“. */

export interface MemberEvent {
  /** Buchungs- bzw. Termin-ID */
  id: string;
  kind: "booking" | "appointment";
  date: string;
  start: string;
  end: string;
  title: string;
  /** Trainer/Coach, falls bekannt */
  coach: string;
  status: "booked" | "waitlist" | "confirmed" | "requested" | "counter";
  seriesId: string | null;
  /** Kurs-ID (nur Buchungen), z. B. um auf denselben Wochentag umzubuchen */
  courseId: string | null;
}

const addMin = (t: string, m: number): string => {
  const x = toMin(t) + m;
  return `${String(Math.floor(x / 60) % 24).padStart(2, "0")}:${String(x % 60).padStart(2, "0")}`;
};

export function memberEvents(me: Pick<MemberMe, "bookings" | "appointments">, site: Pick<SiteData, "collections" | "settings">): MemberEvent[] {
  const courses = site.collections.courses;
  const types = site.settings.appointments.types;
  const out: MemberEvent[] = [];
  for (const b of me.bookings) {
    if (b.status === "cancelled") continue;
    const c = courses.find((x) => x.id === b.courseId);
    out.push({
      id: b.id,
      kind: "booking",
      date: b.date,
      start: b.start,
      end: c ? endOf({ start: b.start, end: c.end }) : addMin(b.start, 60),
      title: b.title,
      coach: c?.trainer ?? "",
      status: b.status,
      seriesId: b.seriesId,
      courseId: b.courseId,
    });
  }
  for (const a of me.appointments) {
    if (a.status === "declined") continue;
    const slot = a.status === "confirmed" && a.confirmed ? a.confirmed : a.status === "counter" && a.proposal ? a.proposal : a.preferred;
    const t = types[a.type];
    out.push({
      id: a.id,
      kind: "appointment",
      date: slot.date,
      start: slot.start,
      end: addMin(slot.start, t?.minutes ?? 60),
      title: t?.label ?? (a.type === "pt" ? "Personal Training" : "Check-up"),
      coach: "",
      status: a.status,
      seriesId: null,
      courseId: null,
    });
  }
  return out.sort((a, z) => `${a.date} ${a.start}`.localeCompare(`${z.date} ${z.start}`));
}

export const eventMinutes = (e: Pick<MemberEvent, "start" | "end">): number => toMin(e.end) - toMin(e.start);

/** iCalendar-Datei (RFC 5545) mit Erinnerung 2 Stunden vorher. Zeiten in Europe/Berlin. */
export function buildIcs(events: MemberEvent[], location: string, studio: string): string {
  const esc = (s: string) => s.replace(/\\/g, "\\\\").replace(/[,;]/g, (m) => `\\${m}`).replace(/\n/g, "\\n");
  const dt = (d: string, t: string) => `${d.replace(/-/g, "")}T${t.replace(":", "")}00`;
  const stamp = new Date().toISOString().replace(/[-:]/g, "").replace(/\.\d+Z$/, "Z");
  const lines = ["BEGIN:VCALENDAR", "VERSION:2.0", `PRODID:-//${esc(studio)}//Kundenbereich//DE`, "CALSCALE:GREGORIAN", "METHOD:PUBLISH", `X-WR-CALNAME:${esc(studio)}`];
  for (const e of events) {
    lines.push(
      "BEGIN:VEVENT",
      `UID:${e.id}@mpt`,
      `DTSTAMP:${stamp}`,
      `DTSTART;TZID=Europe/Berlin:${dt(e.date, e.start)}`,
      `DTEND;TZID=Europe/Berlin:${dt(e.date, e.end)}`,
      `SUMMARY:${esc(`${studio} · ${e.title}`)}`,
      `LOCATION:${esc(location)}`,
      ...(e.coach ? [`DESCRIPTION:${esc(`mit ${e.coach}`)}`] : []),
      "BEGIN:VALARM",
      "TRIGGER:-PT2H",
      "ACTION:DISPLAY",
      `DESCRIPTION:${esc(e.title)}`,
      "END:VALARM",
      "END:VEVENT",
    );
  }
  lines.push("END:VCALENDAR");
  return lines.join("\r\n") + "\r\n";
}
