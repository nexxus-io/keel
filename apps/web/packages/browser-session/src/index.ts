export interface Account {
  account_id: string;
  login: string;
  super_admin: boolean;
  must_change_password: boolean;
}

export type Snapshot =
  | { status: "loading" }
  | { status: "signed-out"; message?: string }
  | { status: "ready"; account: Account }
  | { status: "unavailable"; message: string };

export class SessionError extends Error {
  readonly status?: number;
  constructor(message: string, status?: number) {
    super(message);
    this.status = status;
  }
}

export class WriteOutcomeUnknown extends Error {
  constructor() {
    super("提交结果未知，请先查询确认，再决定是否重新操作。");
  }
}

let snapshot: Snapshot = { status: "loading" };
let accessToken = "";
let sessionID = "";
let waiting = 0;
let generation = 0;
let initial: Promise<void> | undefined;
const listeners = new Set<() => void>();
const channel = (() => {
  try {
    return typeof BroadcastChannel === "function"
      ? new BroadcastChannel("keel-session-v1")
      : undefined;
  } catch {
    return undefined;
  }
})();

function publish(next: Snapshot) {
  snapshot = next;
  listeners.forEach((fn) => fn());
}

function clear(message?: string) {
  generation++;
  accessToken = "";
  sessionID = "";
  publish({ status: "signed-out", message });
}

channel?.addEventListener("message", (event: MessageEvent<unknown>) => {
  const data = event.data;
  if (data === "session-changed") {
    clear("其他标签页的登录状态已变化，请重新登录。");
  } else if (
    data && typeof data === "object" && "kind" in data &&
    data.kind === "refreshed" && "sid" in data && data.sid === sessionID &&
    "previous" in data && data.previous === accessToken &&
    "access" in data && typeof data.access === "string" &&
    snapshot.status === "ready"
  ) {
    accessToken = data.access;
  }
});

function coordinate<T>(work: () => Promise<T>): Promise<T> {
  if (!window.isSecureContext || !navigator.locks || !channel) {
    throw new SessionError(
      "浏览器无法安全协调多标签页会话，请使用支持 Web Locks 的浏览器并通过 HTTPS 访问。",
    );
  }
  if (waiting >= 64)
    return Promise.reject(new SessionError("等待认证的请求过多，请稍后重试。"));
  waiting++;
  return navigator.locks.request(
    "keel-session-v1",
    { mode: "exclusive", signal: AbortSignal.timeout(15000) },
    work,
  ).finally(() => { waiting--; });
}

async function request(
  path: string,
  method: string,
  body?: unknown,
  token?: string,
  signal?: AbortSignal,
): Promise<Response> {
  signal?.throwIfAborted();
  const headers: Record<string, string> = {};
  if (method !== "GET") headers["X-Keel-Request"] = "1";
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (token) headers.Authorization = `Bearer ${token}`;
  try {
    return await fetch(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: "same-origin",
      cache: "no-store",
      signal: signal ? AbortSignal.any([signal, AbortSignal.timeout(15000)]) : AbortSignal.timeout(15000),
    });
  } catch {
    throw new SessionError("无法连接服务，请检查网络或稍后重试。");
  }
}

async function tokenFrom(response: Response): Promise<{token: string; sid: string}> {
  if (!response.ok)
    throw new SessionError(
      response.status === 401
        ? "登录已失效，请重新登录。"
        : "身份服务暂时不可用，请稍后重试。",
      response.status,
    );
  const data: unknown = await response.json().catch(() => null);
  if (
    !data ||
    typeof data !== "object" ||
    !("access_token" in data) ||
    typeof data.access_token !== "string" ||
    !data.access_token
  )
    throw new SessionError("身份服务响应无效。");
  if (!("session_id" in data) || typeof data.session_id !== "string" || !data.session_id)
    throw new SessionError("身份服务响应无效。");
  return { token: data.access_token, sid: data.session_id };
}

async function refreshable(response: Response): Promise<boolean> {
  if (response.status !== 401) return false;
  const body: unknown = await response.clone().json().catch(() => null);
  return !!body && typeof body === "object" && "code" in body &&
    (body.code === "access_token_expired" || body.code === "access_token_rotated");
}

async function accountFor(token: string): Promise<Account> {
  const response = await request("/api/v1/auth/me", "GET", undefined, token);
  if (!response.ok)
    throw new SessionError(
      response.status === 401
        ? "登录已失效，请重新登录。"
        : "无法获取当前账号。",
      response.status,
    );
  const data: unknown = await response.json().catch(() => null);
  if (
    !data ||
    typeof data !== "object" ||
    !("account_id" in data) ||
    typeof data.account_id !== "string" ||
    !("login" in data) ||
    typeof data.login !== "string" ||
    !("super_admin" in data) ||
    typeof data.super_admin !== "boolean" ||
    !("must_change_password" in data) ||
    typeof data.must_change_password !== "boolean"
  )
    throw new SessionError("身份服务响应无效。");
  return data as Account;
}

// Called only while holding the cross-tab lock. A lost response must never be
// retried: the server may already have rotated the single-use refresh token.
async function refreshUnlocked(
  expectedAccount?: string,
  expectedSession?: string,
): Promise<void> {
  const before = generation;
  const previous = accessToken;
  let credential: {token: string; sid: string};
  let account: Account;
  try {
    credential = await tokenFrom(await request("/api/v1/auth/refresh", "POST"));
    account = await accountFor(credential.token);
  } catch (error) {
    // The cookie may have rotated even if its response was lost. Other tabs
    // must not automatically reuse a possibly stale single-use token.
    channel?.postMessage("session-changed");
    throw error;
  }
  if (
    before !== generation ||
    (expectedAccount && expectedAccount !== account.account_id) ||
    (expectedSession && expectedSession !== credential.sid)
  ) {
    clear("其他标签页的登录状态已变化，请重新登录。");
    throw new SessionError("其他标签页的登录状态已变化，请重新登录。", 401);
  }
  accessToken = credential.token;
  sessionID = credential.sid;
  publish({ status: "ready", account });
  if (previous && expectedSession === sessionID)
    channel?.postMessage({kind:"refreshed",sid:sessionID,previous,access:accessToken});
}

function failureMessage(error: unknown): string {
  return error instanceof SessionError ? error.message : "操作暂时无法完成。";
}

async function initialize(): Promise<void> {
  if (initial) return initial;
  initial = (async () => {
    try {
      await coordinate(() => refreshUnlocked());
    } catch (error) {
      if (error instanceof SessionError && error.status === 401) clear();
      else publish({ status: "unavailable", message: failureMessage(error) });
    }
  })();
  return initial;
}

async function login(loginName: string, password: string): Promise<void> {
  await coordinate(async () => {
    const before = generation;
    let response: Response;
    try {
      response = await request("/api/v1/auth/login", "POST", {
        login: loginName,
        password,
      });
    } catch (error) {
      channel?.postMessage("session-changed");
      throw error;
    }
    if (response.status === 401)
      throw new SessionError("账号或密码不正确，或账号暂不可用。", 401);
    if (response.ok) channel?.postMessage("session-changed");
    const credential = await tokenFrom(response);
    const account = await accountFor(credential.token);
    if (before !== generation)
      throw new SessionError("登录状态已变化，请重试。");
    accessToken = credential.token;
    sessionID = credential.sid;
    publish({ status: "ready", account });
  });
}

async function authenticated(path: string, signal?: AbortSignal): Promise<Response> {
  if (snapshot.status !== "ready" || !accessToken)
    throw new SessionError("请先登录。", 401);
  const accountID = snapshot.account.account_id;
  const before = generation;
  const usedToken = accessToken;
  const expectedSession = sessionID;
  let response = await request(path, "GET", undefined, usedToken, signal);
  if (!(await refreshable(response))) {
    if (response.status === 401 && generation === before && accessToken === usedToken)
      clear("登录已失效，请重新登录。");
    return response;
  }
  await coordinate(async () => {
    signal?.throwIfAborted();
    if (
      generation !== before ||
      snapshot.status !== "ready" ||
      snapshot.account.account_id !== accountID
    )
      throw new SessionError("登录状态已变化，请重新登录。", 401);
    if (accessToken === usedToken)
      await refreshUnlocked(accountID, expectedSession);
  }).catch((error: unknown) => {
    if (!signal?.aborted) clear(failureMessage(error));
    throw error;
  });
  if (
    generation !== before ||
    snapshot.status !== "ready" ||
    snapshot.account.account_id !== accountID
  )
    throw new SessionError("登录状态已变化，请重新登录。", 401);
  response = await request(path, "GET", undefined, accessToken, signal);
  if (response.status === 401) {
    clear("登录已失效，请重新登录。");
    channel?.postMessage("session-changed");
  }
  return response;
}

// Business writes are never automatically retried. Verify the shared cookie's
// account and session under the cross-tab lock before sending the operation.
async function authorizedWrite(
  path: string,
  method: "POST" | "PUT" | "PATCH" | "DELETE",
  body: unknown,
  query?: URLSearchParams,
): Promise<Response> {
  if (!/^\/api\/v1\/[a-zA-Z0-9/_-]+$/.test(path))
    throw new SessionError("请求地址无效。");
  // Keep the path allowlist intact. The optional version query is constructed
  // separately rather than accepting an arbitrary URL or user-controlled path.
  if (query) {
    const entries = [...query.entries()];
    if (
      method !== "DELETE" ||
      entries.length !== 1 ||
      entries[0][0] !== "version" ||
      !/^[1-9][0-9]{0,15}$/.test(entries[0][1]) ||
      !Number.isSafeInteger(Number(entries[0][1]))
    )
      throw new SessionError("请求参数无效。");
    path += `?${query.toString()}`;
  }
  return verifiedWrite((token) => request(path, method, body, token));
}

// A module supplies its own same-origin endpoint and metadata. Authentication,
// CSRF and content type remain controlled by this shared session client.
async function authorizedBinaryWrite(
  path: string,
  method: "POST" | "PUT",
  body: Blob,
  metadata: Record<string, string> = {},
): Promise<Response> {
  if (
    !/^\/api\/v1\/(?:[a-zA-Z0-9_-]+\/)*[a-zA-Z0-9_-]+$/.test(path) ||
    (method !== "POST" && method !== "PUT") ||
    !(body instanceof Blob) ||
    !Number.isSafeInteger(body.size) ||
    body.size < 1 ||
    !metadata ||
    typeof metadata !== "object" ||
    Array.isArray(metadata)
  )
    throw new SessionError("二进制请求无效。");
  const entries = Object.entries(metadata);
  const names = new Set<string>();
  if (entries.length > 8) throw new SessionError("二进制请求元数据无效。");
  for (const [name, value] of entries) {
    const normalized = name.toLowerCase();
    if (
      (normalized !== "content-disposition" &&
        !/^x-keel-[a-z0-9-]{1,48}$/.test(normalized)) ||
      normalized === "x-keel-request" ||
      names.has(normalized) ||
      typeof value !== "string" ||
      !/^[\x20-\x7e]{1,1024}$/.test(value)
    )
      throw new SessionError("二进制请求元数据无效。");
    names.add(normalized);
  }
  return verifiedWrite(async (token) =>
    fetch(path, {
      method,
      headers: {
        ...metadata,
        "Content-Type": "application/octet-stream",
        "X-Keel-Request": "1",
        Authorization: `Bearer ${token}`,
      },
      body,
      credentials: "same-origin",
      cache: "no-store",
      signal: AbortSignal.timeout(15000),
    }),
  );
}

async function verifyBrowserSession(accountID: string, expectedSession: string) {
  if (!accessToken.startsWith("ka1.")) {
    await refreshUnlocked(accountID, expectedSession);
    return;
  }
  const response = await request("/api/v1/auth/session", "POST", undefined, accessToken);
  if (response.ok) return;
  if (await refreshable(response)) {
    await refreshUnlocked(accountID, expectedSession);
    return;
  }
  throw new SessionError(
    response.status === 401 ? "登录状态已变化，请重新登录。" : "身份服务暂时不可用。",
    response.status,
  );
}

async function verifiedWrite(
  send: (token: string) => Promise<Response>,
): Promise<Response> {
  if (snapshot.status !== "ready" || !accessToken)
    throw new SessionError("请先登录。", 401);
  const before = generation;
  const accountID = snapshot.account.account_id;
  const expectedSession = sessionID;
  return coordinate(async () => {
    if (
      generation !== before ||
      snapshot.status !== "ready" ||
      snapshot.account.account_id !== accountID
    )
      throw new SessionError("登录状态已变化，请重新登录。", 401);
    try {
      await verifyBrowserSession(accountID, expectedSession);
    } catch (error) {
      clear(failureMessage(error));
      throw error;
    }
    if (
      generation !== before ||
      snapshot.status !== "ready" ||
      snapshot.account.account_id !== accountID
    )
      throw new SessionError("登录状态已变化，请重新登录。", 401);
    let response: Response;
    try {
      response = await send(accessToken);
    } catch {
      throw new WriteOutcomeUnknown();
    }
    if (response.status >= 500) throw new WriteOutcomeUnknown();
    if (response.status === 401) {
      clear("登录已失效，请重新登录。");
      channel?.postMessage("session-changed");
    }
    return response;
  });
}

async function changePassword(current: string, next: string): Promise<void> {
  if (snapshot.status !== "ready" || !accessToken)
    throw new SessionError("请先登录。", 401);
  const before = generation;
  const accountID = snapshot.account.account_id;
  const expectedSession = sessionID;
  await coordinate(async () => {
    if (
      generation !== before ||
      snapshot.status !== "ready" ||
      snapshot.account.account_id !== accountID
    )
      throw new SessionError("登录状态已变化，请重新登录。", 401);
    try {
      await verifyBrowserSession(accountID, expectedSession);
    } catch (error) {
      clear(failureMessage(error));
      throw error;
    }
    // Never retry a password change: a lost response leaves the outcome unknown.
    let response: Response;
    try {
      response = await request(
        "/api/v1/auth/password",
        "PUT",
        { current_password: current, new_password: next },
        accessToken,
      );
    } catch (error) {
      clear("修改结果未知，请使用新密码重新登录确认。");
      channel?.postMessage("session-changed");
      throw error;
    }
    if (!response.ok)
      throw new SessionError(
        response.status === 401
          ? "当前密码不正确或登录已失效。"
          : "修改密码失败，请检查输入后重试。",
        response.status,
      );
    clear("密码已修改，请使用新密码登录。");
    channel?.postMessage("session-changed");
  });
}

async function logout(): Promise<void> {
  if (snapshot.status !== "ready" || !accessToken) {
    clear();
    return;
  }
  const token = accessToken;
  clear();
  const loggedOutGeneration = generation;
  try {
    await coordinate(async () => {
      if (generation !== loggedOutGeneration)
        throw new SessionError("登录状态已变化，请重试。");
      const response = await request("/api/v1/auth/logout", "POST", undefined, token);
      if (!response.ok)
        throw new SessionError("退出请求未完成，会话可能仍然有效。", response.status);
      clear("已退出登录。");
      channel?.postMessage("session-changed");
    });
  } catch (error) {
    if (generation === loggedOutGeneration) clear(failureMessage(error));
    throw error;
  }
}

export const session = {
  getSnapshot: () => snapshot,
  subscribe: (fn: () => void) => {
    listeners.add(fn);
    return () => listeners.delete(fn);
  },
  initialize,
  login,
  authenticated,
  authorizedWrite,
  authorizedBinaryWrite,
  changePassword,
  logout,
};
