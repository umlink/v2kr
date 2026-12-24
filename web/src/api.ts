import type { Snapshot } from './types'

// The launch URL carries the one-time token; it is kept in sessionStorage so
// a refresh stays authorized while the address bar no longer shows it.
function ensureToken(): string {
  const stored = sessionStorage.getItem('v2kr-token')
  if (stored) return stored
  const params = new URLSearchParams(window.location.search)
  const token = params.get('token') ?? ''
  sessionStorage.setItem('v2kr-token', token)
  if (params.has('token')) {
    params.delete('token')
    const rest = params.toString()
    window.history.replaceState(null, '', window.location.pathname + (rest ? `?${rest}` : ''))
  }
  return token
}

const token = ensureToken()

export class ApiError extends Error {
  code: string
  status: number
  constructor(code: string, message: string, status: number) {
    super(message)
    this.code = code
    this.status = status
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = { 'X-v2kr-Token': token }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const response = await fetch(path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  let payload: unknown = null
  try {
    payload = await response.json()
  } catch {
    // non-JSON failure bodies keep the generic message below
  }
  if (!response.ok) {
    const err = (payload ?? {}) as { error?: string; message?: string }
    throw new ApiError(err.error ?? 'error', err.message ?? `请求失败（HTTP ${response.status}）`, response.status)
  }
  return payload as T
}

export const api = {
  state: () => request<Snapshot>('GET', '/api/state'),
  selectFiles: () => request<{ result: import('./types').DialogOutcome; state: Snapshot }>('POST', '/api/select-files'),
  selectMaterialFolder: () =>
    request<{ result: import('./types').DialogOutcome; state: Snapshot }>('POST', '/api/select-folder', { purpose: 'material' }),
  pickOutputFolder: () =>
    request<{ result: import('./types').DialogOutcome; state: Snapshot }>('POST', '/api/select-folder', { purpose: 'output' }),
  setChecked: (ids: string[], checked: boolean) =>
    request<Snapshot>('POST', '/api/files/checked', { ids, checked }),
  selectAll: (checked: boolean) => request<Snapshot>('POST', '/api/files/select-all', { checked }),
  remove: (ids: string[]) => request<Snapshot>('POST', '/api/files/remove', { ids }),
  clear: () => request<Snapshot>('POST', '/api/files/clear'),
  setQuality: (quality: number, preset: string) => request<Snapshot>('POST', '/api/quality', { quality, preset }),
  start: () => request<Snapshot>('POST', '/api/start'),
  cancel: () => request<Snapshot>('POST', '/api/cancel'),
  openOutput: () => request<{ ok: boolean }>('POST', '/api/open-output'),
  quit: (force: boolean) => request<{ ok: boolean }>('POST', '/api/quit', { force }),
}
