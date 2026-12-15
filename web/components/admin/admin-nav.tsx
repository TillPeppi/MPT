"use client";

import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useState } from "react";
import { ThemeToggle } from "@/components/client/theme-toggle";
import type { AdminSession } from "@/types/admin";
import { adminApi } from "./api";

type Perm = AdminSession["permissions"][number];

/** perm: Bereich nur mit diesem Zusatzrecht sichtbar (Chef sieht alles). */
const ITEMS: { href: string; label: string; exact?: boolean; perm?: Perm }[] = [
  { href: "/admin", label: "Übersicht", exact: true },
  { href: "/admin/inhalte", label: "Inhalte (Website)", perm: "content" },
  { href: "/admin/sammlungen", label: "Sammlungen" },
  { href: "/admin/buchungen", label: "Kurse & Buchungen" },
  { href: "/admin/termine", label: "Termine (PT & Check-up)" },
  { href: "/admin/checkin", label: "Check-in" },
  { href: "/admin/kunden", label: "Kunden" },
  { href: "/admin/anfragen", label: "Shop-Anfragen", perm: "shop" },
  { href: "/admin/einstellungen", label: "Einstellungen" },
];

type NavProps = { name: string; role: AdminSession["role"]; permissions: Perm[]; locked?: boolean };

export function AdminNav({ name, role, permissions, locked }: NavProps) {
  const path = usePathname();
  const router = useRouter();
  const [busy, setBusy] = useState(false);
  const on = (i: { href: string; exact?: boolean }) => (i.exact ? path === i.href : path === i.href || path.startsWith(`${i.href}/`));

  async function logout() {
    setBusy(true);
    await adminApi("POST", "/api/admin/logout", {}).catch(() => undefined);
    router.replace("/admin/login");
    router.refresh();
  }

  // Mit Startpasswort nur „Passwort ändern“; sonst nur Bereiche mit passendem Recht
  const items = locked
    ? [{ href: "/admin/passwort", label: "Passwort ändern" }]
    : ITEMS.filter((i) => !i.perm || role === "owner" || permissions.includes(i.perm));
  const links = items.map((i: { href: string; label: string; exact?: boolean }) => (
    <Link key={i.href} href={i.href} className={on(i) ? "on" : ""} aria-current={on(i) ? "page" : undefined}>
      {i.label}
    </Link>
  ));

  return (
    <>
      <aside className="adm-side">
        <div className="adm-brand">
          <span>{"//"}</span>MPT <small>ADMIN</small>
        </div>
        <nav className="adm-nav" aria-label="Admin">
          {links}
        </nav>
        <div className="adm-side-foot">
          <span className="who">Angemeldet als {name}</span>
          <div className="row">
            <ThemeToggle />
            <Link className="btn btn-ghost adm-b sm" href="/" target="_blank" rel="noopener">
              Website
            </Link>
            <button type="button" className="btn btn-ghost adm-b sm" onClick={logout} disabled={busy}>
              Abmelden
            </button>
          </div>
        </div>
      </aside>
      <header className="adm-top">
        <nav aria-label="Admin">{links}</nav>
        <ThemeToggle />
        <button type="button" className="btn btn-ghost adm-b sm" onClick={logout} disabled={busy}>
          Abmelden
        </button>
      </header>
    </>
  );
}
