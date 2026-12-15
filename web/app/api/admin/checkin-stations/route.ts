import { NextResponse } from "next/server";
import { adminBackend } from "@/lib/api";
import { withAdmin } from "@/lib/admin-route";
import { readBody } from "@/lib/route";

/** GET /api/admin/checkin-stations: Stationen (nur Chef) */
export async function GET(request: Request) {
  return withAdmin(request, async (token) => NextResponse.json({ stations: await adminBackend.stations(token) }));
}

/** POST /api/admin/checkin-stations {name}: Station anlegen; der Code wird nur in dieser Antwort geliefert */
export async function POST(request: Request) {
  return withAdmin(request, async (token) => {
    const body = await readBody(request);
    return NextResponse.json(await adminBackend.createStation(token, body.name), { status: 201, headers: { "Cache-Control": "no-store" } });
  });
}
