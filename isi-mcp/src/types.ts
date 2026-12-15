export type Scope = "isi:read" | "isi:write" | "isi:exec" | "isi:admin";
export interface Principal { userId: string; scopes: Scope[]; clientId: string; }
export interface AuditEntry {
  seq: number; ts: string; userId: string; clientId: string;
  action: string; target: string; decision: "allow" | "deny" | "error";
  detail: string; prevHash: string; hash: string;
}
export interface ToolDef {
  name: string; description: string; scope: Scope;
  inputSchema: Record<string, unknown>;
  handler: (args: Record<string, unknown>, ctx: ToolContext) => Promise<unknown>;
}
export interface ToolContext { principal: Principal; projectRoot: string; }
export interface HttpRequest { method: string; url: string; headers: Record<string, string>; body: string; }
export interface HttpResponse { status: number; headers: Record<string, string>; body: string; }
