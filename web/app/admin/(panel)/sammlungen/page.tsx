import Link from "next/link";
import { AdminTitle, Card } from "@/components/admin/ui";
import { adminBackend } from "@/lib/api";
import { can, collectionPerm, requireAdmin } from "@/lib/admin-session";
import { COLLECTIONS, COLLECTION_NAMES } from "@/lib/admin-schema";

export const metadata = { title: "Sammlungen" };

export default async function CollectionsPage() {
  const { admin, token } = await requireAdmin();
  const names = COLLECTION_NAMES.filter((n) => can(admin, collectionPerm(n)));
  const site = await adminBackend.site(token);
  return (
    <>
      <AdminTitle title="Sammlungen" text="Wiederkehrende Einträge, die auf mehreren Seiten erscheinen: Team, Bewertungen, Blog, Events, Shop-Produkte und mehr." />
      <div className="adm-grid">
        {names.length === 0 && <p className="adm-empty">Für keine Sammlung freigegeben. Der Chef kann Rechte unter Einstellungen &gt; Admin-Konten vergeben.</p>}
        {names.map((n) => (
          <Card key={n} title={COLLECTIONS[n].label}>
            <p className="muted">{(site.collections[n] ?? []).length} Einträge</p>
            <Link className="btn btn-primary adm-b" href={`/admin/sammlungen/${n}`}>
              Öffnen
            </Link>
          </Card>
        ))}
      </div>
    </>
  );
}
