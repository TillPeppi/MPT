/*
 * Datenmodell des Admin-Bereichs. Zwei Rollen: Admin und Kunde; der Admin-Zugang ist getrennt (Cookie `mpt_admin`).
 * Quelle: api/openapi.yaml → types/api.gen.ts (`npm run gen:api`). Hier nur Aliase und rein serverseitige Typen.
 */

import type { components } from "./api.gen";
import type { SlotOverride } from "./member";

type S = components["schemas"];

/* ---------- Admin-Konten ---------- */

/** Admin-Konto, wie es der Admin-Oberfläche geliefert wird (nie Hash). */
export type AdminAccount = S["AdminAccount"];

/** Datensatz in data/admins.json (nur Server, nicht Teil der API). Rolle/Rechte fehlen in alten Datensätzen → Chef. */
export interface AdminRecord extends Omit<AdminAccount, "role" | "permissions"> {
  role?: AdminAccount["role"];
  permissions?: AdminAccount["permissions"];
  pw: { algo: "scrypt"; salt: string; hash: string } | null;
}

export type AdminSession = S["AdminSession"];

/* ---------- Inhalte ---------- */

export type LegalTexts = S["LegalTexts"];
export type LegalKey = keyof LegalTexts;
export type NewsAudience = S["NewsAudience"];
export type NewsItem = S["NewsItem"];

/* ---------- Check-up ---------- */

export type CheckupPoint = S["CheckupPoint"];
export type CheckupFinding = S["CheckupFinding"];
export type CheckUp = S["CheckUp"];

/* ---------- Kunden (Admin-Sicht) ---------- */

/** Kunde mit Admin-Feldern. `notes` ist der interne Notizblock. */
export type AdminMember = S["AdminMember"];
export type AdminMemberRow = S["AdminMemberRow"];
export type AdminMemberDetail = S["AdminMemberDetail"];

/**
 * Rohe Eingabe für Kunden-Stammdaten (Mock prüft jedes Feld selbst, daher `unknown`).
 * Typisierte Form im Vertrag: `components["schemas"]["MemberInput"]`.
 */
export type MemberInput = { [K in keyof S["MemberInput"]]?: unknown };

/** Unterressourcen eines Kunden, die der Admin pflegt */
export type MemberResource = S["MemberResource"];

/* ---------- Buchungen & Termine ---------- */

export type AdminSlot = S["AdminSlot"];
export type AdminParticipant = S["AdminParticipant"];
export type AdminBookRequest = S["AdminBookRequest"];
export type AttendanceValue = S["AttendanceValue"];
export type AppointmentCreate = S["AppointmentCreate"];
export type AppointmentDecision = S["AppointmentDecision"];

/* ---------- Dashboard ---------- */

export type DashboardData = S["DashboardData"];

/* ---------- Einstellungen & Sammlungen ---------- */

/** Einstellungs-Abschnitte, jeweils komplett gespeichert */
export type SettingsSection = S["SettingsSection"];
export type CollectionName = S["CollectionName"];

export type { SlotOverride };

/* ---------- Check-in ---------- */

export type AdminCheckin = S["AdminCheckin"];
export type CheckinStation = S["CheckinStation"];
