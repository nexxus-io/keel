import assert from "node:assert/strict";
import { test } from "node:test";
import { createServer } from "vite";

test("account session actions check availability and only accept a confirmed revoke", async () => {
  globalThis.matchMedia = () => ({ matches: false });
  globalThis.BroadcastChannel = undefined;
  const vite = await createServer({ server: { middlewareMode: true, ws: false }, appType: "custom", logLevel: "error" });
  try {
    const { session, WriteOutcomeUnknown } = await vite.ssrLoadModule("/src/auth/session.ts");
    const api = await vite.ssrLoadModule("/src/features/accounts/api.ts");
    const authenticated = session.authenticated;
    const write = session.authorizedWrite;
    try {
      session.authenticated = async (path) => {
        assert.equal(path, "/api/v1/auth/sessions");
        return new Response(null, { status: 200 });
      };
      assert.equal(await api.supportsSessionManagement(), true);
      session.authenticated = async () => new Response(null, { status: 404 });
      assert.equal(await api.supportsSessionManagement(), false);
      let request;
      session.authorizedWrite = async (...args) => { request = args; return new Response(null, { status: 204 }); };
      await api.revokeSessions("account-id");
      assert.deepEqual(request, ["/api/v1/accounts/account-id/sessions", "DELETE", undefined]);
      session.authorizedWrite = async () => new Response(null, { status: 403 });
      await assert.rejects(api.revokeSessions("account-id"), /没有操作该用户的权限/);
      session.authorizedWrite = async () => new Response(null, { status: 200 });
      await assert.rejects(api.revokeSessions("account-id"), WriteOutcomeUnknown);
    } finally {
      session.authenticated = authenticated;
      session.authorizedWrite = write;
    }
  } finally {
    await vite.close();
  }
});
