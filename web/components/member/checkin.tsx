"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import type { CheckinStatus } from "@/types/member";

const clock = (isoTs: string): string => new Date(isoTs).toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" });

async function post<T>(path: string, body: unknown): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  } catch {
    throw new Error("Keine Verbindung zum Server.");
  }
  const data = (await res.json().catch(() => ({}))) as T & { error?: string };
  if (!res.ok) throw new Error(data.error || "Das hat nicht geklappt.");
  return data;
}

/** Leiste oben im Kundenbereich: eingecheckt? → Auschecken; sonst Hinweis zum Check-in im Studio. */
export function CheckinBar({ status }: { status: CheckinStatus }) {
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  async function checkout() {
    setBusy(true);
    setErr(null);
    try {
      await post("/api/member/checkout", {});
      router.refresh();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Das hat nicht geklappt.");
    } finally {
      setBusy(false);
    }
  }

  if (!status.checkedIn) {
    return (
      <div className="checkin-bar">
        <span className="ci-dot" aria-hidden="true" />
        <p>
          <b>Nicht eingecheckt.</b> Im Studio: Handy an den Check-in-Tag halten oder den QR-Code scannen.
        </p>
      </div>
    );
  }
  return (
    <div className="checkin-bar on" role="status">
      <span className="ci-dot" aria-hidden="true" />
      <p>
        <b>Eingecheckt{status.since ? ` seit ${clock(status.since)} Uhr` : ""}.</b> Viel Spaß beim Training!
        {!status.canLog && " Dein Training trägst du nach dem Auschecken ein."}
      </p>
      <button type="button" className="btn btn-primary btn-sm" disabled={busy} onClick={checkout}>
        {busy ? "Checkt aus …" : "Auschecken"}
      </button>
      {err && <p className="err">{err}</p>}
    </div>
  );
}

/**
 * Landeseite des NFC-Tags/QR-Codes (/mitglieder/checkin?t=…): checkt einmal per POST ein
 * (kein Einchecken per GET, damit fremde Links nichts auslösen können) und zeigt das Ergebnis.
 */
export function CheckinLanding({ code }: { code: string }) {
  const [state, setState] = useState<{ ok: true; status: CheckinStatus } | { ok: false; error: string } | null>(null);
  const sent = useRef(false);

  useEffect(() => {
    if (sent.current) return;
    sent.current = true;
    post<CheckinStatus>("/api/member/checkin", { token: code })
      .then((status) => setState({ ok: true, status }))
      .catch((e: unknown) => setState({ ok: false, error: e instanceof Error ? e.message : "Das hat nicht geklappt." }));
  }, [code]);

  if (!state) return <p className="muted">Checkt ein …</p>;
  if (!state.ok) {
    return (
      <div className="mcard">
        <p className="err">{state.error}</p>
        <Link className="btn btn-ghost btn-sm" href="/mitglieder">
          Zur Übersicht
        </Link>
      </div>
    );
  }
  return (
    <div className="mcard">
      <h2>Du bist eingecheckt</h2>
      <p>
        {state.status.since ? `Seit ${clock(state.status.since)} Uhr. ` : ""}
        Viel Spaß beim Training! Notiere deine Werte auf dem Blatt. Nach dem Training checkst du aus und trägst sie in Ruhe ein.
      </p>
      <Link className="btn btn-primary btn-sm" href="/mitglieder/training">
        Zum Training
      </Link>
    </div>
  );
}
