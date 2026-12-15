import Link from "next/link";
import { MCard, PageTitle, Pill } from "@/components/member/ui";
import { backend } from "@/lib/api";
import { fmtDate, num } from "@/lib/format";
import { skinSum } from "@/lib/member-view";
import { requireSession } from "@/lib/session";
import type { CheckupPoint } from "@/types/admin";
import type { Measurement, MemberCheckup } from "@/types/member";

export const metadata = { title: "Historie | MPT" };

const METRICS: { label: string; unit: string; lowerBetter: boolean; get: (m: Measurement) => number | null | undefined }[] = [
  { label: "Gewicht", unit: "kg", lowerBetter: false, get: (m) => m.weight },
  { label: "Lean Mass", unit: "kg", lowerBetter: false, get: (m) => m.leanMass },
  { label: "Körperfett", unit: "%", lowerBetter: true, get: (m) => m.bodyfat },
  { label: "Σ Hautfalten", unit: "mm", lowerBetter: true, get: skinSum },
];

/** Gruppen in Reihenfolge der Einstellungen, z. B. Fußgelenk, Hüfte, Schulter, Symmetrie */
function groupsOf(points: CheckupPoint[]) {
  return [...new Set(points.map((p) => p.group))].map((g) => ({ name: g, points: points.filter((p) => p.group === g) }));
}

const score = (c: MemberCheckup, points: CheckupPoint[]) => points.filter((p) => !c.flags.includes(p.id)).length;

/** Gelenk-Screen kompakt: „Hüfte 3/3“, antippen klappt die einzelnen Punkte auf */
function JointScreen({ c, points }: { c: MemberCheckup; points: CheckupPoint[] }) {
  return (
    <div>
      {groupsOf(points).map((g) => {
        const ok = g.points.filter((p) => !c.flags.includes(p.id)).length;
        return (
          <details key={g.name} className="joint">
            <summary>
              <span>{g.name}</span>
              <span className="jdots" aria-hidden="true">
                {g.points.map((p) => (
                  <i key={p.id} className={c.flags.includes(p.id) ? "" : "on"} />
                ))}
              </span>
              <b className={ok === g.points.length ? "full" : ""}>
                {ok}/{g.points.length}
              </b>
              <span className="chev" aria-hidden="true">
                ›
              </span>
            </summary>
            <ul>
              {g.points.map((p) => {
                const pass = !c.flags.includes(p.id);
                return (
                  <li key={p.id} className={pass ? "ok" : ""}>
                    <span className="mk" aria-hidden="true">
                      {pass ? "✓" : "!"}
                    </span>
                    <span>{p.label}</span>
                    <span className="pt">{pass ? "+1" : "auffällig"}</span>
                  </li>
                );
              })}
            </ul>
          </details>
        );
      })}
    </div>
  );
}

export default async function HistoryPage() {
  const { token } = await requireSession();
  const me = await backend.me(token);
  const checkups = me.checkups ?? [];
  const points = me.checkupPoints ?? [];
  const plans = [...me.plans].sort((a, z) => z.start.localeCompare(a.start));
  const measureOf = (c: MemberCheckup | undefined) => (c?.measurementId ? me.measurements.find((m) => m.id === c.measurementId) : undefined);

  return (
    <>
      <PageTitle title="Historie" text="Deine Check-ups und alle bisherigen Trainingspläne an einem Ort." />

      <h2 className="sub">Check-ups</h2>
      {checkups.length === 0 ? (
        <p className="empty">Noch kein Check-up. Nach deinem ersten Check-up siehst du hier Screen, Messung und die Notiz deines Coachs.</p>
      ) : (
        <div className="ck-list">
          {checkups.map((c, i) => {
            const prev = checkups[i + 1];
            const pts = score(c, points);
            const d = prev ? pts - score(prev, points) : null;
            const m = measureOf(c);
            const pm = measureOf(prev);
            const plan = me.plans.find((p) => p.id === c.planId);
            return (
              <details key={c.id} className="ck" open={i === 0}>
                <summary>
                  <span className="pts">
                    {pts}
                    <small>/{points.length}</small>
                  </span>
                  <span className="meta">
                    <b>Check-up {fmtDate(c.date)}</b>
                    <small>
                      Gelenk-Screen{d !== null ? ` · ${d > 0 ? `+${d}` : d === 0 ? "±0" : d} zum vorherigen` : " · erster Check-up"}
                      {m ? " · mit Messung" : ""}
                    </small>
                  </span>
                  <span className="chev" aria-hidden="true">
                    ›
                  </span>
                </summary>
                <div className="ck-body">
                  <div>
                    <h3>Gelenk-Screen · Überkopfkniebeuge</h3>
                    <JointScreen c={c} points={points} />
                  </div>
                  {m && (
                    <div>
                      <h3>Messung{pm ? ` · Veränderung seit ${fmtDate(pm.date)}` : ""}</h3>
                      <div className="mlist">
                        {METRICS.map((mt) => {
                          const v = mt.get(m);
                          if (v == null) return null;
                          const o = pm ? mt.get(pm) : null;
                          const dd = o != null ? Math.round((v - o) * 10) / 10 : null;
                          const good = dd !== null && dd !== 0 && (mt.lowerBetter ? dd < 0 : dd > 0);
                          return (
                            <div key={mt.label} style={{ display: "contents" }}>
                              <span>{mt.label}</span>
                              <span className="v">
                                {num(v)} {mt.unit}
                              </span>
                              <span className={`d ${dd === null || dd === 0 ? "" : good ? "good" : "bad"}`}>{dd === null ? "–" : dd === 0 ? "±0" : `${dd > 0 ? "+" : "−"}${num(Math.abs(dd))}`}</span>
                            </div>
                          );
                        })}
                      </div>
                    </div>
                  )}
                  {c.customerNote && (
                    <div className="cnote">
                      <b>Notiz von deinem Coach</b>
                      {c.customerNote}
                    </div>
                  )}
                  {plan && (
                    <p className="muted">
                      Plan dazu:{" "}
                      <Link className="linkbtn" href={`/mitglieder/training?plan=${plan.id}#${plan.id}`}>
                        {plan.title}
                      </Link>
                    </p>
                  )}
                </div>
              </details>
            );
          })}
        </div>
      )}

      <h2 className="sub">Trainingspläne</h2>
      {plans.length === 0 ? (
        <p className="empty">Noch kein Plan.</p>
      ) : (
        <MCard title={`${plans.length} Pläne`}>
          <ul className="rows big">
            {plans.map((p) => (
              <li key={p.id}>
                <div>
                  <b>{p.title}</b>
                  <small>
                    ab {fmtDate(p.start)} · {p.days.length} Trainingstag{p.days.length === 1 ? "" : "e"}
                  </small>
                </div>
                <div className="row-actions">
                  {p.status === "active" ? <Pill tone="ok">Aktiv</Pill> : <Pill tone="off">Abgeschlossen</Pill>}
                  <Link className="btn btn-ghost btn-sm" href={`/mitglieder/training?plan=${p.id}#${p.id}`}>
                    Plan ansehen
                  </Link>
                </div>
              </li>
            ))}
          </ul>
        </MCard>
      )}
    </>
  );
}
