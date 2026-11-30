import { SessionCrypto } from "./crypto";

export class ApiError extends Error {
  constructor(message, status) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

// Session-level failures: the UI must go back to the login screen.
export function isSessionError(err) {
  return err instanceof ApiError && err.status === 401;
}

// ApiClient wraps the ShadowSpray encrypted /api channel (ECDH P-256 +
// AES-256-GCM, one key per session). Every call()/post() payload is sealed and
// the response is opened transparently.
export class ApiClient {
  constructor() {
    this.crypto = new SessionCrypto();
    this.authRequired = true;
    this.encrypted = true;
    this.mode = "encrypted"; // encrypted | obfuscated | cleartext
  }

  headers() {
    return { "Content-Type": "application/json", "X-Session-Id": this.crypto.sessionId };
  }

  restore(rec) {
    this.crypto.restore(rec);
    this.mode = rec.mode || (rec.plain ? "cleartext" : "encrypted");
    this.encrypted = this.mode === "encrypted";
    this.authRequired = true;
  }

  async connect() {
    const info = await this.crypto.handshake();
    this.authRequired = info.authRequired;
    this.mode = info.mode || (info.encrypted ? "encrypted" : "cleartext");
    this.encrypted = info.encrypted;
    return info;
  }

  async post(action, payload) {
    const envelope = await this.crypto.encryptJson(payload || {});
    const resp = await fetch("/api/" + action, {
      method: "POST",
      headers: this.headers(),
      body: JSON.stringify(envelope),
    });
    let data;
    try {
      data = await resp.json();
    } catch {
      throw new ApiError("Invalid server response", resp.status);
    }
    if (!resp.ok || (!this.crypto.plain && !data.iv)) {
      throw new ApiError(data.error || "Request failed", resp.status);
    }
    return this.crypto.decryptJson(data);
  }

  // Encrypted action -> result (throws ApiError on {ok:false}).
  async call(action, payload) {
    const out = await this.post(action, payload);
    if (out.ok === false) {
      const e = new ApiError(out.error || "Error", 200);
      e.code = out.code;
      throw e;
    }
    return out.result !== undefined ? out.result : out;
  }

  // Multi-step login: user -> [mfa] -> password.
  loginStart(username) {
    return this.post("login_start", { username });
  }
  loginMFA(code) {
    return this.post("login_mfa", { code });
  }
  loginPassword(username, password) {
    return this.post("login", { username, password });
  }
  async logout() {
    try {
      await this.post("logout", {});
    } catch {
      /* session may already be gone */
    }
  }
}
