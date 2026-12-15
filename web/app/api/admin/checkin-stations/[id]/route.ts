import { NextResponse } from "next/server";
import { adminBackend } from "@/lib/api";
import { withAdmin } from "@/lib/admin-route";
import { readBody } from "@/lib/route";

type Ctx = { params: Promise<{ id: string }> };

/** POST /api/admin/checkin-stations/:id {name?, active?, rotateToken?} */
export async function POST(request: Request, { params }: Ctx) {
  return withAdmin(request, async (token) => {
    const body = await readBody(request);
    const patch = { name: body.name, active: body.active, rotateToken: body.rotateToken };
    return NextResponse.json(await adminBackend.updateStation(token, (await params).id, patch), { headers: { "Cache-Control": "no-store" } });
  });
}
