import { backend, getSite } from "@/lib/api";
import { ApiError } from "@/lib/errors";
import { iso } from "@/lib/format";
import { buildIcs, memberEvents } from "@/lib/member-events";
import { withToken } from "@/lib/route";

/**
 * GET /api/member/calendar[?id=…]: eigene kommende Termine als .ics (Apple, Google, Outlook).
 * Ohne `id` alle gebuchten Kurse und bestätigten PT-/Check-up-Termine, mit `id` nur dieser eine.
 */
export async function GET(request: Request) {
  return withToken(async (token) => {
    const id = new URL(request.url).searchParams.get("id");
    const [me, site] = await Promise.all([backend.me(token), getSite()]);
    const today = iso(new Date());
    const all = memberEvents(me, site).filter((e) => e.status === "booked" || e.status === "confirmed");
    const events = id ? all.filter((e) => e.id === id) : all.filter((e) => e.date >= today);
    if (id && events.length === 0) throw new ApiError("Diesen Termin gibt es nicht (mehr).", 404);
    const c = site.settings.contact;
    const ics = buildIcs(events, `${site.settings.name}, ${c.street}, ${c.zip} ${c.city}`, site.settings.short || site.settings.name);
    return new Response(ics, {
      headers: {
        "Content-Type": "text/calendar; charset=utf-8",
        "Content-Disposition": `attachment; filename="${id ? "mpt-termin" : "mpt-termine"}.ics"`,
        "Cache-Control": "no-store",
      },
    });
  });
}
