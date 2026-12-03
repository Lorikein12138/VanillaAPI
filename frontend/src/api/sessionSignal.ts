// Only opted-in requests bind to a browser identity. An access-token
// rotation is valid; a different stored user (e.g. another tab) is not.
const owners = new WeakMap<object, string>()
const generationKey = 'auth_login_generation'

export function advanceStoredLogin(): void {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  localStorage.setItem(generationKey, Array.from(bytes, b => b.toString(16).padStart(2, '0')).join(''))
}

export function storedLoginGeneration(): string | null {
  // Sessions restored from an older build use null until their next login.
  return localStorage.getItem(generationKey)
}

function storedOwner(): string {
  try {
    const user = JSON.parse(localStorage.getItem('auth_user') || 'null')
    return JSON.stringify([storedLoginGeneration(), !!localStorage.getItem('auth_token'), user?.id, user?.role])
  } catch {
    return ''
  }
}

export function bindSessionSignal(session: AbortSignal): AbortSignal {
  if (!owners.has(session)) owners.set(session, storedOwner())
  return session
}

export function staleSessionSignal(signal?: { readonly aborted: boolean }): boolean {
  return !!signal && owners.has(signal) && (signal.aborted || owners.get(signal) !== storedOwner())
}

export async function withSessionSignal<T>(session: AbortSignal, request: AbortSignal | undefined, send: (signal: AbortSignal) => Promise<T>) {
  if (!request) return send(session)
  const controller = new AbortController()
  const abort = () => controller.abort()
  if (request.aborted || session.aborted) abort()
  request.addEventListener('abort', abort)
  session.addEventListener('abort', abort)
  owners.set(controller.signal, owners.get(session)!)
  try {
    return await send(controller.signal)
  } finally {
    request.removeEventListener('abort', abort)
    session.removeEventListener('abort', abort)
  }
}
