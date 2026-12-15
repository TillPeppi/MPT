import Link from "next/link";
import { CheckinBar } from "@/components/member/checkin";
import { PlanLogging } from "@/components/member/log-entry";
import { PlanView } from "@/components/member/plan-view";
import { PageTitle } from "@/components/member/ui";
import { backend } from "@/lib/api";
import { activePlans, donePlans } from "@/lib/member-view";
import { requireSession } from "@/lib/session";

export const metadata = { title: "Training | MPT" };

type Props = { searchParams: Promise<{ plan?: string }> };

export default async function TrainingPage({ searchParams }: Props) {
  const { token } = await requireSession();
  const { plan: wanted } = await searchParams;
  const [{ plans }, status] = await Promise.all([backend.me(token), backend.checkinStatus(token)]);
  const active = activePlans(plans);
  const done = donePlans(plans);
  return (
    <>
      <PageTitle title="Training" text="Deine Pläne wie auf dem Papierbogen. Nach dem Training checkst du aus und trägst deine Werte ein." />
      <CheckinBar status={status} />
      {active.length === 0 && <p className="empty">Du hast gerade keinen aktiven Plan.</p>}
      {active.map((p) => (
        <div key={p.id} id={p.id}>
          <PlanView plan={p} />
          <PlanLogging plan={p} canLog={status.canLog} reason={status.reason} />
        </div>
      ))}
      {done.length > 0 && (
        <details className="fold" open={done.some((p) => p.id === wanted)}>
          <summary>Abgeschlossene Pläne ({done.length})</summary>
          {done.map((p) => (
            <div key={p.id} id={p.id}>
              <PlanView plan={p} />
            </div>
          ))}
        </details>
      )}
      <p className="note">
        Alle Pläne mit den Check-ups dazu findest du in der{" "}
        <Link className="linkbtn" href="/mitglieder/historie">
          Historie
        </Link>
        .
      </p>
    </>
  );
}
