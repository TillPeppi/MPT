import { NextResponse } from "next/server";
import { adminBackend } from "@/lib/api";
import { withAdmin } from "@/lib/admin-route";
import { readBody } from "@/lib/route";

/** GET /api/admin/checkins?date=YYYY-MM-DD: Check-ins eines Tages (Standard heute) */
export async function GET(request: Request) {
  const date = new URL(request.url).searchParams.get("date");
  return withAdmin(request, async (token) => NextResponse.json({ checkins: await adminBackend.checkins(token, date) }));
}

/** POST /api/admin/checkins {memberId, action: "in" | "out"}: von Hand ein- oder auschecken */
export async function POST(request: Request) {
  return withAdmin(request, async (token) => {
    const body = await readBody(request);
    await adminBackend.adminCheckin(token, body.memberId, body.action);
    return NextResponse.json({ ok: true });
  });
}
