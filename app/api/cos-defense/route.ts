/* COS-Cybersecurity — Michael Lopez. ISI=COS status + decision evaluation. */
import { NextResponse } from "next/server";
import { cosDefenseStatus, evaluateCos } from "../../../lib/cos-defense";
export const dynamic = "force-dynamic";
export async function GET() { return NextResponse.json(cosDefenseStatus()); }
export async function POST(req: Request) {
  const body = await req.json().catch(() => null);
  if (!body || typeof body !== "object") return NextResponse.json({ decision: "DENY", reason: "Malformed request, fail-closed." }, { status: 400 });
  const record = evaluateCos({
    eventId: String(body.eventId ?? `evt_${Date.now()}`),
    actorId: String(body.actorId ?? "unknown"),
    actorType: body.actorType ?? "service",
    targetResource: String(body.targetResource ?? "unknown"),
    action: String(body.action ?? "unknown"),
    authenticated: body.authenticated === true,
    authorized: body.authorized === true,
    signatureValid: body.signatureValid === true,
    evidenceRefs: Array.isArray(body.evidenceRefs) ? body.evidenceRefs.map(String) : [],
    riskScore: typeof body.riskScore === "number" ? body.riskScore : 1,
    activeCompromise: body.activeCompromise === true,
    suspicious: body.suspicious === true,
    sensitive: body.sensitive !== false,
    humanApproved: body.humanApproved === true,
    selfAuthorizationAttempt: body.selfAuthorizationAttempt === true,
    policyVersion: String(body.policyVersion ?? "cos-defense-v1"),
  });
  return NextResponse.json(record);
}
