import { NextResponse } from "next/server";
import { backend } from "@/lib/api";
import { assertSameOrigin, readBody, withToken } from "@/lib/route";

/** POST /api/member/logs: eigenes Training eintragen (ohne id) oder eigenen Eintrag ändern (mit id) */
export async function POST(request: Request) {
  return withToken(async (token) => {
    assertSameOrigin(request);
    return NextResponse.json(await backend.saveLog(token, await readBody(request)), { status: 201 });
  });
}
