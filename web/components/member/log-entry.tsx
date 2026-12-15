"use client";

import { useRouter } from "next/navigation";
import { useId, useState } from "react";
import { Modal } from "@/components/shared/modal";
import { addDays, fmtDate, iso } from "@/lib/format";
import type { Exercise, Plan, SetValue, TrainingLog } from "@/types/member";
import { fmtSet } from "./plan-view";

/*
 * Kunden tragen ihr Training selbst ein (nach dem Auschecken). Ob das gerade erlaubt ist, entscheidet der Server;
 * hier wird es nur angezeigt. Pro Übung: Wdh. + kg, bei Zeit-Übungen (z. B. „30s“) Sekunden.
 */

const MAX_AGE_DAYS = 14;
type Col = "reps" | "kg" | "sec";
type Draft = Partial<Record<Col, string>>;

const COL_LABEL: Record<Col, string> = { reps: "Wdh.", kg: "kg", sec: "Sek." };
const colsOf = (ex: Exercise): Col[] => (/\d\s*(s|sek|sec|min)\b/i.test(ex.reps) ? ["sec"] : ["reps", "kg"]);

async function send(method: "POST" | "DELETE", path: string, body?: unknown): Promise<void> {
  let res: Response;
  try {
    res = await fetch(path, { method, headers: body === undefined ? undefined : { "Content-Type": "application/json" }, body: body === undefined ? undefined : JSON.stringify(body) });
  } catch {
    throw new Error("Keine Verbindung zum Server.");
  }
  if (!res.ok) {
    const data = (await res.json().catch(() => ({}))) as { error?: string };
    throw new Error(data.error || "Das hat nicht geklappt.");
  }
}

function LogDialog({ plan, log, onClose }: { plan: Plan; log: TrainingLog | null; onClose: () => void }) {
  const router = useRouter();
  const uid = useId();
  const today = iso(new Date());
  const [dayId, setDayId] = useState(log?.dayId ?? plan.days[0]?.id ?? "");
  const [date, setDate] = useState(log?.date ?? today);
  const [note, setNote] = useState(log?.note ?? "");
  const [sets, setSets] = useState<Record<string, Draft[]>>(() => {
    const out: Record<string, Draft[]> = {};
    for (const [id, list] of Object.entries(log?.sets ?? {})) {
      out[id] = list.map((s) => ({ reps: s.reps?.toString() ?? "", kg: s.kg?.toString() ?? "", sec: s.sec?.toString() ?? "" }));
    }
    return out;
  });
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const day = plan.days.find((d) => d.id === dayId);
  const rowsOf = (ex: Exercise): Draft[] => sets[ex.id] ?? Array.from({ length: Math.max(1, ex.sets) }, () => ({}));

  const setCell = (ex: Exercise, i: number, col: Col, v: string) =>
    setSets((s) => {
      const list = rowsOf(ex).map((x) => ({ ...x }));
      list[i] = { ...list[i], [col]: v };
      return { ...s, [ex.id]: list };
    });

  async function save() {
    if (!day) return setErr("Bitte wähle eine Einheit.");
    const payload: Record<string, SetValue[]> = {};
    for (const ex of day.exercises) {
      const list = (sets[ex.id] ?? []).map((d) => {
        const v: SetValue = {};
        for (const c of ["reps", "kg", "sec"] as Col[]) {
          const raw = (d[c] ?? "").trim().replace(",", ".");
          if (raw !== "") v[c] = Number(raw);
        }
        return v;
      });
      if (list.some((s) => Object.values(s).some((x) => Number.isNaN(x)))) return setErr(`${ex.name}: bitte nur Zahlen eintragen.`);
      if (list.some((s) => Object.keys(s).length)) payload[ex.id] = list;
    }
    if (Object.keys(payload).length === 0) return setErr("Trag mindestens einen Satz ein.");
    setBusy(true);
    setErr(null);
    try {
      await send("POST", "/api/member/logs", { id: log?.id, planId: plan.id, dayId, date, note, sets: payload });
      router.refresh();
      onClose();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Das hat nicht geklappt.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal title={log ? "Training ändern" : "Training eintragen"} text={plan.title} onClose={onClose}>
      <div className="m-body form plain log-form">
        <div className="log-head">
          <div>
            <label htmlFor={`${uid}-d`}>Datum</label>
            <input id={`${uid}-d`} type="date" value={date} min={iso(addDays(new Date(), -MAX_AGE_DAYS))} max={today} onChange={(e) => setDate(e.target.value)} />
          </div>
          <div>
            <label htmlFor={`${uid}-day`}>Einheit</label>
            <select id={`${uid}-day`} value={dayId} disabled={!!log} onChange={(e) => { setDayId(e.target.value); setSets({}); }}>
              {plan.days.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                </option>
              ))}
            </select>
          </div>
        </div>
        {day?.exercises.map((ex) => (
          <fieldset key={ex.id} className="log-ex">
            <legend>
              <span className="grp">{ex.group}</span> {ex.name}
              <small>
                {ex.sets} × {ex.reps}
              </small>
            </legend>
            {rowsOf(ex).map((row, i) => (
              <div key={i} className="log-set">
                <span className="n">{i + 1}</span>
                {colsOf(ex).map((c) => (
                  <label key={c}>
                    <span>{COL_LABEL[c]}</span>
                    <input type="text" inputMode="decimal" aria-label={`${ex.name}, Satz ${i + 1}, ${COL_LABEL[c]}`} value={row[c] ?? ""} onChange={(e) => setCell(ex, i, c, e.target.value)} />
                  </label>
                ))}
              </div>
            ))}
            <button type="button" className="linkbtn" onClick={() => setSets((s) => ({ ...s, [ex.id]: [...rowsOf(ex), {}] }))}>
              + Satz
            </button>
          </fieldset>
        ))}
        <label htmlFor={`${uid}-n`}>Notiz (optional)</label>
        <input id={`${uid}-n`} type="text" value={note} maxLength={500} onChange={(e) => setNote(e.target.value)} />
        {err && <p className="err">{err}</p>}
        <div className="m-actions">
          <button type="button" className="btn btn-primary" disabled={busy || !day} onClick={save}>
            {busy ? "Speichert …" : "Speichern"}
          </button>
          <button type="button" className="btn btn-ghost" onClick={onClose}>
            Abbrechen
          </button>
        </div>
      </div>
    </Modal>
  );
}

/** Unter einem aktiven Plan: „Training eintragen“ und die eigenen Einträge der letzten 14 Tage (ändern/löschen). */
export function PlanLogging({ plan, canLog, reason }: { plan: Plan; canLog: boolean; reason: string | null }) {
  const router = useRouter();
  const [open, setOpen] = useState<{ log: TrainingLog | null } | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const cutoff = iso(addDays(new Date(), -MAX_AGE_DAYS));
  const own = plan.logs.filter((l) => l.enteredBy === "member" && l.date >= cutoff).sort((a, z) => z.date.localeCompare(a.date));

  async function del(l: TrainingLog) {
    if (!window.confirm(`Eintrag vom ${fmtDate(l.date)} löschen?`)) return;
    setErr(null);
    try {
      await send("DELETE", `/api/member/logs/${encodeURIComponent(l.id)}`);
      router.refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Das hat nicht geklappt.");
    }
  }

  return (
    <div className="plan-logging">
      {canLog ? (
        <button type="button" className="btn btn-primary btn-sm" onClick={() => setOpen({ log: null })}>
          Training eintragen
        </button>
      ) : (
        reason && (
          <p className="note flush">
            {reason}
            {own.length > 0 && " Deine Einträge unten kannst du dann auch ändern oder löschen."}
          </p>
        )
      )}
      {own.length > 0 && (
        <ul className="mylogs">
          {own.map((l) => {
            const day = plan.days.find((d) => d.id === l.dayId);
            const first = Object.values(l.sets)[0]?.[0];
            return (
              <li key={l.id}>
                <span>
                  <b>{fmtDate(l.date)}</b> · {day?.name ?? "Training"}
                  {first && <small> · {fmtSet(first)} …</small>}
                </span>
                {canLog && (
                  <span className="acts">
                    <button type="button" className="linkbtn" onClick={() => setOpen({ log: l })}>
                      Ändern
                    </button>
                    <button type="button" className="linkbtn" onClick={() => del(l)}>
                      Löschen
                    </button>
                  </span>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {err && <p className="err">{err}</p>}
      {open && <LogDialog plan={plan} log={open.log} onClose={() => setOpen(null)} />}
    </div>
  );
}
