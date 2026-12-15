import "server-only";
import { randomBytes } from "node:crypto";
import type { AdminBackend, Backend } from "./backend";
import { ApiError } from "./errors";
import { addDays, iso } from "./format";
import { parseLog, requireAdmin } from "./mock-admin-backend";
import { nowIso, requireMember, sha256, text, uid } from "./mock-backend";
import { transaction, type CheckinRecord, type StationRecord, type Tx } from "./mock-db";
import type { AdminCheckin, CheckinStation } from "@/types/admin";
import type { CheckinStatus, MemberRecord } from "@/types/member";
import type { SiteData } from "@/types/site";

/*
 * Mock für Check-in/Auschecken und Selbst-Eintragen (gleiche Regeln wie die Go-API, api/internal/httpapi/checkin.go):
 *  - Einchecken nur mit dem Code einer aktiven Station; während des Trainings ist Eintragen gesperrt,
 *    außer settings.training.allowLogDuringSession; selfTracking=false sperrt immer
 *  - vergessenes Auschecken: nach autoCheckoutHours (Standard 3) gilt der Check-in als beendet
 *  - Kunden ändern/löschen nur eigene Einträge (enteredBy = "member"), Datum heute bis 14 Tage zurück
 */

export type MemberCheckinKeys = "checkinStatus" | "checkin" | "checkout" | "saveLog" | "deleteLog";
export type AdminCheckinKeys = "checkins" | "adminCheckin" | "stations" | "createStation" | "updateStation";

const HOUR = 3_600_000;
const MAX_LOG_AGE_DAYS = 14;

const hoursOf = (site: SiteData): number => {
  const h = Number(site.settings.training?.autoCheckoutHours ?? 3);
  return Math.min(Math.max(Number.isFinite(h) ? Math.round(h) : 3, 1), 12);
};

/** Offener, nicht abgelaufener Check-in; abgelaufene werden geschlossen (Ende = Beginn + Höchstdauer). */
async function openCheckin(tx: Tx, memberId: string, hours: number): Promise<CheckinRecord | null> {
  const store = await tx.get("checkins");
  const c = store.checkins.find((x) => x.memberId === memberId && !x.outAt);
  if (!c) return null;
  if (new Date(c.inAt).getTime() + hours * HOUR < Date.now()) {
    c.outAt = new Date(new Date(c.inAt).getTime() + hours * HOUR).toISOString();
    c.outSource = "auto";
    tx.save("checkins");
    return null;
  }
  return c;
}

function status(m: MemberRecord, open: CheckinRecord | null, site: SiteData): CheckinStatus {
  const allow = site.settings.training?.allowLogDuringSession === true;
  if (m.selfTracking === false) return { checkedIn: !!open, since: open?.inAt ?? null, canLog: false, reason: "Dein Training trägt dein Trainer ein." };
  if (open && !allow) return { checkedIn: true, since: open.inAt, canLog: false, reason: "Eintragen ist nach dem Auschecken möglich." };
  return { checkedIn: !!open, since: open?.inAt ?? null, canLog: true, reason: null };
}

function inWindow(date: string): boolean {
  const today = new Date();
  return date <= iso(today) && date >= iso(addDays(today, -MAX_LOG_AGE_DAYS));
}

export function createMockMemberCheckin(getSite: () => Promise<SiteData>): Pick<Backend, MemberCheckinKeys> {
  async function canLog(tx: Tx, m: MemberRecord): Promise<void> {
    const site = await getSite();
    const st = status(m, await openCheckin(tx, m.id, hoursOf(site)), site);
    if (!st.canLog) throw new ApiError(st.reason ?? "Eintragen ist gerade nicht möglich.", 403);
  }

  return {
    async checkinStatus(token) {
      const site = await getSite();
      return transaction(async (tx) => {
        const m = await requireMember(tx, token);
        return status(m, await openCheckin(tx, m.id, hoursOf(site)), site);
      });
    },

    async checkin(token, code) {
      const site = await getSite();
      return transaction(async (tx) => {
        const m = await requireMember(tx, token);
        const store = await tx.get("checkins");
        const station = typeof code === "string" && code.length >= 20 ? store.stations.find((s) => s.active && s.tokenHash === sha256(code)) : undefined;
        if (!station) throw new ApiError("Dieser Code ist nicht gültig. Bitte nutze den Check-in im Studio.");
        let open = await openCheckin(tx, m.id, hoursOf(site));
        if (!open) {
          open = { id: uid("ci"), memberId: m.id, stationId: station.id, source: "station", inAt: nowIso(), outAt: null, outSource: null };
          store.checkins.push(open);
          station.lastUsedAt = nowIso();
          tx.save("checkins");
        }
        return status(m, open, site);
      });
    },

    async checkout(token) {
      const site = await getSite();
      return transaction(async (tx) => {
        const m = await requireMember(tx, token);
        const open = await openCheckin(tx, m.id, hoursOf(site));
        if (open) {
          open.outAt = nowIso();
          open.outSource = "member";
          tx.save("checkins");
        }
        return status(m, null, site);
      });
    },

    async saveLog(token, input) {
      const raw = (input && typeof input === "object" ? input : {}) as Record<string, unknown>;
      return transaction(async (tx) => {
        const m = await requireMember(tx, token);
        await canLog(tx, m);
        const plan = m.plans.find((p) => p.id === raw.planId);
        if (!plan) throw new ApiError("Plan nicht gefunden.", 404);
        if (plan.status !== "active") throw new ApiError("Dieser Plan ist abgeschlossen.");
        const id = typeof raw.id === "string" && raw.id ? raw.id : null;
        const existing = id ? plan.logs.find((l) => l.id === id) : undefined;
        if (id && !existing) throw new ApiError("Eintrag nicht gefunden.", 404);
        if (existing && existing.enteredBy !== "member") throw new ApiError("Einträge deines Trainers kannst du nicht ändern.", 403);
        if (existing && !inWindow(existing.date)) throw new ApiError("Du kannst Training von heute bis 14 Tage zurück eintragen.");
        const log = { ...parseLog(plan, { ...raw, id: undefined }, existing), enteredBy: "member" as const };
        if (!inWindow(log.date)) throw new ApiError("Du kannst Training von heute bis 14 Tage zurück eintragen.");
        if (existing) plan.logs[plan.logs.indexOf(existing)] = log;
        else plan.logs.push(log);
        plan.logs.sort((a, z) => a.date.localeCompare(z.date));
        tx.save("members"); // m ist der Datensatz aus tx.get("members")
        return { id: log.id };
      });
    },

    async deleteLog(token, id) {
      return transaction(async (tx) => {
        const m = await requireMember(tx, token);
        await canLog(tx, m);
        const plan = m.plans.find((p) => p.logs.some((l) => l.id === id));
        const log = plan?.logs.find((l) => l.id === id);
        if (!plan || !log) throw new ApiError("Eintrag nicht gefunden.", 404);
        if (log.enteredBy !== "member") throw new ApiError("Einträge deines Trainers kannst du nicht ändern.", 403);
        if (!inWindow(log.date)) throw new ApiError("Du kannst Training von heute bis 14 Tage zurück eintragen.");
        plan.logs = plan.logs.filter((l) => l.id !== id);
        tx.save("members");
      });
    },
  };
}

const toStation = (s: StationRecord): CheckinStation => ({ id: s.id, name: s.name, active: s.active, createdAt: s.createdAt, lastUsedAt: s.lastUsedAt });

export function createMockAdminCheckin(getSite: () => Promise<SiteData>): Pick<AdminBackend, AdminCheckinKeys> {
  const owner = async (tx: Tx, token: string) => {
    const a = await requireAdmin(tx, token);
    if ((a.role ?? "owner") !== "owner") throw new ApiError("Dafür fehlt dir die Berechtigung.", 403);
    return a;
  };
  const stationName = (v: unknown): string => {
    const n = text(v, 80);
    if (!n) throw new ApiError("Bitte gib der Station einen Namen.");
    return n;
  };

  return {
    async checkins(token, date) {
      const site = await getSite();
      const day = date && /^\d{4}-\d{2}-\d{2}$/.test(date) ? date : iso(new Date());
      const hours = hoursOf(site);
      return transaction(async (tx) => {
        await requireAdmin(tx, token);
        const { checkins } = await tx.get("checkins");
        const { members } = await tx.get("members");
        const { stations } = await tx.get("checkins");
        return checkins
          .filter((c) => iso(new Date(c.inAt)) === day)
          .map((c): AdminCheckin => {
            const expired = !c.outAt && new Date(c.inAt).getTime() + hours * HOUR < Date.now();
            return {
              id: c.id,
              memberId: c.memberId,
              memberName: members.find((m) => m.id === c.memberId)?.name ?? "Gelöschter Kunde",
              checkedInAt: c.inAt,
              checkedOutAt: c.outAt ?? (expired ? new Date(new Date(c.inAt).getTime() + hours * HOUR).toISOString() : null),
              source: c.source,
              outSource: c.outSource ?? (expired ? "auto" : null),
              station: stations.find((s) => s.id === c.stationId)?.name ?? null,
            };
          })
          .sort((a, z) => Number(!!a.checkedOutAt) - Number(!!z.checkedOutAt) || z.checkedInAt.localeCompare(a.checkedInAt));
      });
    },

    async adminCheckin(token, memberId, action) {
      if (action !== "in" && action !== "out") throw new ApiError("Ungültige Anfrage.");
      const site = await getSite();
      return transaction(async (tx) => {
        await requireAdmin(tx, token);
        const { members } = await tx.get("members");
        const m = members.find((x) => x.id === memberId);
        if (!m) throw new ApiError("Kunde nicht gefunden.", 404);
        const store = await tx.get("checkins");
        const open = await openCheckin(tx, m.id, hoursOf(site));
        if (action === "in" && !open) {
          if (!m.active) throw new ApiError("Der Kunde ist inaktiv.");
          store.checkins.push({ id: uid("ci"), memberId: m.id, stationId: null, source: "staff", inAt: nowIso(), outAt: null, outSource: null });
        } else if (action === "out" && open) {
          open.outAt = nowIso();
          open.outSource = "staff";
        } else return;
        tx.save("checkins");
      });
    },

    async stations(token) {
      return transaction(async (tx) => {
        await owner(tx, token);
        return [...(await tx.get("checkins")).stations].sort((a, z) => a.name.localeCompare(z.name, "de")).map(toStation);
      });
    },

    async createStation(token, name) {
      const n = stationName(name);
      return transaction(async (tx) => {
        await owner(tx, token);
        const code = randomBytes(32).toString("base64url");
        const s: StationRecord = { id: uid("st"), name: n, tokenHash: sha256(code), active: true, createdAt: nowIso(), lastUsedAt: null };
        (await tx.get("checkins")).stations.push(s);
        tx.save("checkins");
        return { station: toStation(s), token: code };
      });
    },

    async updateStation(token, id, patch) {
      return transaction(async (tx) => {
        await owner(tx, token);
        const s = (await tx.get("checkins")).stations.find((x) => x.id === id);
        if (!s) throw new ApiError("Station nicht gefunden.", 404);
        if (patch.name !== undefined) s.name = stationName(patch.name);
        if (patch.active !== undefined) s.active = patch.active === true;
        let code: string | undefined;
        if (patch.rotateToken === true) {
          code = randomBytes(32).toString("base64url");
          s.tokenHash = sha256(code);
        }
        tx.save("checkins");
        return { station: toStation(s), token: code };
      });
    },
  };
}
