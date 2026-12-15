import { PasswordPanel } from "@/components/admin/password-panel";
import { AdminTitle } from "@/components/admin/ui";
import { requireAdmin } from "@/lib/admin-session";

export const metadata = { title: "Passwort ändern" };

/** Eigene Seite ohne weitere API-Aufrufe: funktioniert auch mit Startpasswort (die API erlaubt dann nur den Wechsel). */
export default async function PasswordPage() {
  const { admin } = await requireAdmin({ allowInitial: true });
  return (
    <>
      <AdminTitle
        title="Passwort ändern"
        text={
          admin.mustChangePassword
            ? "Bitte vergib ein eigenes Passwort. Danach sind alle Bereiche freigeschaltet."
            : "Neues Passwort für dein Konto. Andere Geräte werden danach abgemeldet."
        }
      />
      <PasswordPanel onDone={admin.mustChangePassword ? "/admin" : undefined} />
    </>
  );
}
