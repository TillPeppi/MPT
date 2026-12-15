/*
 * Datenmodell von Kundenbereich, Buchung, Terminen, Recap und Shop-Anfragen.
 * Quelle: api/openapi.yaml → types/api.gen.ts (`npm run gen:api`). Hier nur Aliase und rein serverseitige Typen.
 */

import type { components } from "./api.gen";
import type { CheckUp } from "./admin";

type S = components["schemas"];

export type Role = S["Role"];

/** Was der Client über die eigene Sitzung wissen darf (nie Hashes oder Tokens). */
export type Session = S["Session"];

/* ---------- Pläne & Training ---------- */

export type Exercise = S["Exercise"];
export type PlanDay = S["PlanDay"];
/** Ein Satz. Nur ausgefüllte Felder werden gespeichert/angezeigt. */
export type SetValue = S["SetValue"];
export type TrainingLog = S["TrainingLog"];
/** Check-in-Status und ob der Kunde gerade selbst eintragen darf */
export type CheckinStatus = S["CheckinStatus"];
export type MemberLogInput = S["MemberLogInput"];
export type Plan = S["Plan"];
export type Measurement = S["Measurement"];
/** Check-up aus Kundensicht (ohne interne Notizen) */
export type MemberCheckup = S["MemberCheckup"];

/* ---------- Kunde ---------- */

/** Kunde, wie er an den Client ausgeliefert wird (ohne Passwort-Hash/Einladungs-Token). */
export type MemberProfile = S["MemberProfile"];

/** Datensatz in data/members.json (nur auf dem Server, nicht Teil der API). */
export interface MemberRecord extends MemberProfile {
  /** Interner Notizblock des Admins: wird nie an Kunden-Endpunkte ausgeliefert */
  notes: string;
  birthday?: string | null;
  goal?: string;
  /** Testphase (nur Admin) */
  trialStart?: string | null;
  trialEnd?: string | null;
  /** Darf der Kunde sein Training selbst eintragen? (fehlt = ja) */
  selfTracking?: boolean;
  /** Check-up-Ergebnisse: intern, für Kunden unsichtbar */
  checkups?: CheckUp[];
  pw: { algo: "scrypt"; salt: string; hash: string } | null;
  /** Einladung: SHA-256 des Tokens + Ablauf (ms) */
  invite: { hash: string; exp: number } | null;
  plans: Plan[];
  measurements: Measurement[];
}

/* ---------- Buchung ---------- */

export type BookingStatus = S["BookingStatus"];
export type Participant = S["Participant"];
export type Booking = S["Booking"];
/** Admin: Platzzahl für einen einzelnen Termin („Plätze freigeben“) */
export type SlotOverride = S["SlotOverride"];
export type Allowed = S["Allowed"];
export type Slot = S["Slot"];
export type BookRequest = S["BookRequest"];
export type BookResult = S["BookResult"];

/* ---------- PT & Check-up ---------- */

export type AppointmentType = S["AppointmentType"];
export type AppointmentStatus = S["AppointmentStatus"];
export type TimeSlot = S["TimeSlot"];
export type Appointment = S["Appointment"];
export type AppointmentRequest = S["AppointmentRequest"];
export type AppointmentRespond = S["AppointmentRespond"];

/* ---------- Wochenrecap ---------- */

export type RecapScoreKey = S["RecapScoreKey"];
export type RecapQuestion = S["RecapQuestion"];
export type RecapConfig = S["RecapConfig"];
export type RecapEntry = S["RecapEntry"];
export type RecapState = S["RecapState"];

/* ---------- Shop-Anfrage ---------- */

export type OrderStatus = S["OrderStatus"];
export type OrderItem = S["OrderItem"];
export type Order = S["Order"];
export type OrderRequest = S["OrderRequest"];
export type OrderResult = S["OrderResult"];
/** Produkt mit Preis (nur eingeloggt: GET /api/member/shop) */
export type ShopProduct = S["ShopProduct"];

/* ---------- Gesamtantwort GET /api/member/me ---------- */

export type MemberMe = S["MemberMe"];
