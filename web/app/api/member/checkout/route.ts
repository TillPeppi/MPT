import { NextResponse } from "next/server";
import { backend } from "@/lib/api";
import { assertSameOrigin, withToken } from "@/lib/route";

/** POST /api/member/checkout: Auschecken, danach ist Eintragen möglich */
export async function POST(request: Request) {
  return withToken(async (token) => {
    assertSameOrigin(request);
    return NextResponse.json(await backend.checkout(token), { headers: { "Cache-Control": "no-store" } });
  });
}
