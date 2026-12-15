import Link from "next/link";
import { LineChart } from "@/components/member/charts";
import { RecapForm } from "@/components/member/recap-form";
import { MCard, PageTitle } from "@/components/member/ui";
import { backend } from "@/lib/api";
import { fmtDate } from "@/lib/format";
import { SCORE_KEYS, SCORE_LABELS, scoreTone, weekLabel } from "@/lib/recap";
import { requireSession } from "@/lib/session";
import type { RecapConfig, RecapEntry, RecapScoreKey } from "@/types/member";

export const metadata = { title: "Wochenrecap | MPT" };

function answerText(q: RecapConfig["questions"][number], e: RecapEntry, max: number): string | null {
  const v = e.answers[q.id];
  if (v === undefined || v === "") return null;
  if (typeof v === "boolean") return v ? "Ja" : "Nein";
  return q.type === "scale" ? `${v} von ${max}` : String(v);
}

function ScoreBars({ entry }: { entry: RecapEntry }) {
  return (
    <ul className="bars" aria-label="Bestandteile des Scores">
      {SCORE_KEYS.map((k) => (
        <li key={k}>
          <span>{SCORE_LABELS[k]}</span>
          <i style={{ ["--w" as string]: `${entry.components[k]}%` }} />
          <em>{entry.components[k]}</em>
        </li>
      ))}
    </ul>
  );
}

type Key = "score" | RecapScoreKey;
type Props = { searchParams: Promise<{ k?: string }> };

const valueOf = (e: RecapEntry, k: Key): number => (k === "score" ? e.score : e.components[k]);

/** Kurzer Satz, was besser, gleich oder schlechter geworden ist */
function summary(first: RecapEntry, last: RecapEntry): string {
  const by = (f: (d: number) => boolean) => SCORE_KEYS.filter((k) => f(last.components[k] - first.components[k])).map((k) => SCORE_LABELS[k]);
  const join = (a: string[]) => (a.length > 1 ? `${a.slice(0, -1).join(", ")} und ${a[a.length - 1]}` : a[0]);
  const parts: string[] = [];
  const up = by((d) => d > 0);
  const eq = by((d) => d === 0);
  const dn = by((d) => d < 0);
  if (up.length) parts.push(`${join(up)} ${up.length > 1 ? "sind" : "ist"} besser geworden.`);
  if (eq.length) parts.push(`${join(eq)} ${eq.length > 1 ? "sind" : "ist"} gleich geblieben.`);
  if (dn.length) parts.push(`${join(dn)} ${dn.length > 1 ? "sind" : "ist"} schlechter geworden.`);
  return parts.join(" ");
}

export default async function RecapPage({ searchParams }: Props) {
  const { token } = await requireSession();
  const { k: rawK } = await searchParams;
  const { config, current, entries, currentWeek } = await backend.recap(token);
  const history = [...entries].reverse();
  const k: Key = rawK && (rawK === "score" || (SCORE_KEYS as string[]).includes(rawK)) ? (rawK as Key) : "score";
  const keys: { key: Key; label: string }[] = [{ key: "score", label: "Gesamt" }, ...SCORE_KEYS.map((x) => ({ key: x as Key, label: SCORE_LABELS[x] }))];
  const firstE = history[0];
  const lastE = history[history.length - 1];

  return (
    <>
      <PageTitle title="Wochenrecap" text="Ein kurzer Rückblick pro Woche. Aus deinen Antworten entsteht dein MPT Performance Score." />

      {current ? (
        <MCard title={`Erledigt: ${weekLabel(current)}`}>
          <div className="score">
            <b className={`big ${scoreTone(current.score)}`}>{current.score}</b>
            <span>
              von 100
              <small>MPT Performance Score</small>
            </span>
          </div>
          <ScoreBars entry={current} />
          <dl className="answers">
            {config.questions.map((q) => {
              const t = answerText(q, current, config.scale.max);
              return t ? (
                <div key={q.id}>
                  <dt>{q.label}</dt>
                  <dd>{t}</dd>
                </div>
              ) : null;
            })}
            <div>
              <dt>Trainingseinheiten in dieser Woche</dt>
              <dd>
                {current.sessions} von max. {config.maxSessions} gewertet
              </dd>
            </div>
          </dl>
          <p className="note">Dein Recap ist abgeschickt und nicht mehr änderbar. Der nächste ist ab Montag möglich.</p>
        </MCard>
      ) : (
        <MCard title={`Diese Woche (${currentWeek.replace("-W", " / KW ")})`}>
          <RecapForm config={config} />
        </MCard>
      )}

      <h2 className="sub">Score-Verlauf</h2>
      {history.length === 0 ? (
        <p className="empty">Noch kein Score. Er erscheint nach deinem ersten Recap.</p>
      ) : (
        <>
        {history.length > 1 && (
          <>
            <p className="note flush">Einzeln ansehen, seit {weekLabel(firstE)}. {summary(firstE, lastE)}</p>
            <nav className="trend" aria-label="Score-Bestandteile">
              {keys.map(({ key, label }) => {
                const d = valueOf(lastE, key) - valueOf(firstE, key);
                return (
                  <Link key={key} href={`/mitglieder/recap?k=${key}`} scroll={false} className={k === key ? "on" : ""} aria-current={k === key ? "true" : undefined}>
                    <small>{label}</small>
                    <b>
                      {valueOf(lastE, key)}
                      <em className={d > 0 ? "up" : d < 0 ? "dn" : "eq"}>{d > 0 ? `↑ +${d}` : d < 0 ? `↓ ${d}` : "→ gleich"}</em>
                    </b>
                    <span>{d > 0 ? "besser geworden" : d < 0 ? "schlechter geworden" : "gleich geblieben"}</span>
                  </Link>
                );
              })}
            </nav>
          </>
        )}
        <div className="mgrid two">
          <MCard title={`Verlauf · ${keys.find((x) => x.key === k)?.label}`}>
            <LineChart points={history.map((e) => ({ label: e.weekStart, value: valueOf(e, k) }))} title={k === "score" ? "MPT Performance Score" : SCORE_LABELS[k]} digits={0} domain={[0, 100]} />
          </MCard>
          <MCard title="Wochen">
            <ul className="rows">
              {entries.map((e) => (
                <li key={e.id}>
                  <div>
                    <b>{weekLabel(e)}</b>
                    <small>ab {fmtDate(e.weekStart)}</small>
                  </div>
                  <b className={`big sm ${scoreTone(e.score)}`}>{e.score}</b>
                </li>
              ))}
            </ul>
          </MCard>
        </div>
        </>
      )}
    </>
  );
}
