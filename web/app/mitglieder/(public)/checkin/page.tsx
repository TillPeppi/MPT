import { redirect } from "next/navigation";
import { CheckinLanding } from "@/components/member/checkin";
import { PageTitle } from "@/components/member/ui";
import { getSession, getToken } from "@/lib/session";

export const metadata = { title: "Check-in | MPT" };

type Props = { searchParams: Promise<{ t?: string }> };

/**
 * Ziel des NFC-Tags bzw. QR-Codes im Studio: /mitglieder/checkin?t=<Code der Station>.
 * Bewusst außerhalb von (area): dessen Layout leitet ohne Rücksprung zum Login. Hier gilt:
 * nicht (mehr) angemeldet → Login mit `next`, danach zurück hierher (der Code bleibt im Link).
 */
export default async function CheckinPage({ searchParams }: Props) {
  const { t } = await searchParams;
  const code = typeof t === "string" && /^[A-Za-z0-9_-]{20,100}$/.test(t) ? t : null;
  if (!(await getToken()) || !(await getSession())) {
    redirect(`/mitglieder/login${code ? `?next=${encodeURIComponent(`/mitglieder/checkin?t=${code}`)}` : ""}`);
  }
  return (
    <div className="member-area area">
      <div className="wrap">
        <PageTitle title="Check-in" />
        {code ? <CheckinLanding code={code} /> : <p className="err">Dieser Link ist unvollständig. Bitte nutze den Check-in-Tag oder QR-Code im Studio.</p>}
      </div>
    </div>
  );
}
