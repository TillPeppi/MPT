import { NextResponse } from "next/server";
import { backend } from "@/lib/api";
import { assertSameOrigin, readBody, withToken } from "@/lib/route";

const noStore = { "Cache-Control": "no-store" };

/** GET /api/member/checkin: eingecheckt? darf gerade eingetragen werden? */
export async function GET() {
  return withToken(async (token) => NextResponse.json(await backend.checkinStatus(token), { headers: noStore }));
}

/** POST /api/member/checkin {token}: Einchecken mit dem Code der Station (NFC-Tag/QR-Code im Studio) */
export async function POST(request: Request) {
  return withToken(async (token) => {
    assertSameOrigin(request);
    const body = await readBody(request);
    return NextResponse.json(await backend.checkin(token, body.token), { headers: noStore });
  });
}
