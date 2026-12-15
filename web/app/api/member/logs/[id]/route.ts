import { NextResponse } from "next/server";
import { backend } from "@/lib/api";
import { assertSameOrigin, withToken } from "@/lib/route";

type Ctx = { params: Promise<{ id: string }> };

/** DELETE /api/member/logs/:id: eigenen Eintrag löschen */
export async function DELETE(request: Request, { params }: Ctx) {
  return withToken(async (token) => {
    assertSameOrigin(request);
    await backend.deleteLog(token, (await params).id);
    return NextResponse.json({ ok: true });
  });
}
