import { CheckinDay, StationsAdmin } from "@/components/admin/checkin-admin";
import { AdminTitle } from "@/components/admin/ui";
import { adminBackend } from "@/lib/api";
import { can, requireAdmin } from "@/lib/admin-session";
import { iso } from "@/lib/format";

export const metadata = { title: "Check-in" };

type Props = { searchParams: Promise<{ date?: string }> };

export default async function CheckinPage({ searchParams }: Props) {
  const { admin, token } = await requireAdmin();
  const { date: wanted } = await searchParams;
  const today = iso(new Date());
  const date = wanted && /^\d{4}-\d{2}-\d{2}$/.test(wanted) && wanted <= today ? wanted : today;
  const owner = can(admin, "owner");
  const [checkins, members, stations] = await Promise.all([
    adminBackend.checkins(token, date),
    adminBackend.members(token),
    owner ? adminBackend.stations(token) : Promise.resolve(null),
  ]);
  return (
    <>
      <AdminTitle
        title="Check-in"
        text="Wer gerade im Studio ist. Kunden checken mit dem Handy am NFC-Tag ein; solange sie eingecheckt sind, können sie nichts eintragen (Einstellungen › Training & Check-in)."
      />
      <div className="adm-listed" style={{ gap: 18 }}>
        <CheckinDay date={date} today={today} checkins={checkins} members={members.filter((m) => m.active).map((m) => ({ id: m.id, name: m.name }))} />
        {stations && <StationsAdmin stations={stations} />}
      </div>
    </>
  );
}
