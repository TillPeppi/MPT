import Link from "next/link";
import type { ReactNode } from "react";
import { AdminNav } from "@/components/admin/admin-nav";
import { ImagesProvider } from "@/components/admin/fields";
import { listImages } from "@/lib/admin-images";
import { requireAdmin } from "@/lib/admin-session";

/** Schutz auch hier; jede Seite ruft requireAdmin() selbst auf, weil Layouts bei der Navigation nicht neu laufen. */
export default async function PanelLayout({ children }: { children: ReactNode }) {
  const { admin, token } = await requireAdmin({ allowInitial: true });
  // Mit Startpasswort ist jeder andere API-Aufruf gesperrt → keine Bildliste laden
  const images = admin.mustChangePassword ? [] : await listImages(token);
  return (
    <div className="adm">
      <AdminNav name={admin.name} role={admin.role} permissions={admin.permissions} locked={admin.mustChangePassword} />
      <main className="adm-main">
        {admin.mustChangePassword && (
          <div className="adm-warn" role="alert">
            <b>Sicherheitswarnung:</b>
            <span>Du verwendest noch das Startpasswort. Bitte ändere es jetzt. Vorher sind alle anderen Bereiche gesperrt.</span>
            <Link className="btn btn-primary adm-b sm" href="/admin/passwort">
              Passwort ändern
            </Link>
          </div>
        )}
        <ImagesProvider images={images}>{children}</ImagesProvider>
      </main>
    </div>
  );
}
