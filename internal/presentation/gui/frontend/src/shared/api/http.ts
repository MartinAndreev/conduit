import type { DaemonBootstrapConfig } from './types';

export class DaemonAPIError extends Error {
  status: number;
  code: string;
  data?: unknown;

  constructor(status: number, code: string, message: string, data?: unknown) {
    super(message);
    this.status = status;
    this.code = code;
    this.data = data;
  }
}

/**
 * Low-level HTTP transport to the local Conduit Go daemon.
 * Domain-specific CQRS queries and commands live inside each feature's api/ folder.
 */
export class DaemonTransport {
  readonly baseURL: string;
  readonly wsBaseURL: string;
  readonly authToken: string;

  constructor(cfg: DaemonBootstrapConfig) {
    const remoteURL = (cfg.http_url ?? '').replace(/\/+$/, '');
    const sameOriginMode = cfg.mode === 'wails' || cfg.mode === 'proxy' || cfg.mode === 'remote';
    this.baseURL = sameOriginMode ? '' : remoteURL;
    this.wsBaseURL =
      cfg.mode === 'remote' && typeof window !== 'undefined' ? window.location.origin : remoteURL;
    this.authToken = cfg.auth_token;
  }

  async request<T>(
    method: string,
    path: string,
    body?: unknown,
    extraHeaders?: Record<string, string>,
  ): Promise<T> {
    const headers: Record<string, string> = { ...(extraHeaders ?? {}) };
    if (this.authToken) {
      headers['Authorization'] = `Bearer ${this.authToken}`;
    }
    if (body !== undefined) {
      headers['Content-Type'] = 'application/json';
    }
    const resp = await fetch(`${this.baseURL}${path}`, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    if (!resp.ok) {
      let code = resp.statusText;
      let msg = `HTTP ${resp.status}`;
      let data: unknown;
      try {
        const errBody = await resp.json();
        data = errBody;
        if (errBody?.error?.code) code = errBody.error.code;
        else if (typeof errBody?.code === 'string') code = errBody.code;
        if (errBody?.error?.message) msg = errBody.error.message;
        else if (typeof errBody?.error === 'string') msg = errBody.error;
      } catch {
        // non-JSON error body
      }
      throw new DaemonAPIError(resp.status, code, msg, data);
    }
    if (resp.status === 204) {
      return undefined as T;
    }
    return (await resp.json()) as T;
  }

  async fetchBlob(path: string): Promise<Blob> {
    const headers: Record<string, string> = {};
    if (this.authToken) {
      headers['Authorization'] = `Bearer ${this.authToken}`;
    }
    const resp = await fetch(`${this.baseURL}${path}`, { method: 'GET', headers });
    if (!resp.ok) {
      throw new DaemonAPIError(resp.status, resp.statusText, `HTTP ${resp.status}`);
    }
    return resp.blob();
  }

  issueWSTicket() {
    return this.request<{ ticket: string; expires_at: string }>('POST', '/api/v1/ws-tickets');
  }
}
