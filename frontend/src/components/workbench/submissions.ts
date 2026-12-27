import type { Create, Job } from '@/api/workbench'

// Keys are independent so that a separate creation never overwrites another
// tab's pending receipt. Keep neither the quote nor a copy of the input here.
const memory = new Map<string, string>()
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i
const validDigest = /^(?:[a-f0-9]{64}|unknown)$/

export function acknowledged(job: Job | null): job is Job {
  return !!job && typeof job.id === 'string' && !!job.id && typeof job.input?.prompt === 'string' &&
    typeof job.status === 'string'
}

export async function inputDigest(input: Create) {
  const payload = JSON.stringify([
    input.option_id, input.prompt,
    Object.keys(input.parameters).sort().map(k => [k, input.parameters[k]]),
    input.assets.map(a => [a.role, a.id]), input.conversation_id ? [input.conversation_id, input.conversation_revision] : null
  ])
  try {
    const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(payload))
    return Array.from(new Uint8Array(hash), b => b.toString(16).padStart(2, '0')).join('')
  } catch {
    // Without Web Crypto treat any open receipt as a potential duplicate.
    return 'unknown'
  }
}

function storage(type: 'localStorage' | 'sessionStorage') {
  try { return globalThis[type] } catch { return undefined }
}

export function submissionJournal(userID: number) {
  const prefix = 'workbench:submission:v1:' + userID + ':'
  const stores = [storage('localStorage'), storage('sessionStorage')]
  function parse(name: string, value: string | null) {
    if (!name.startsWith(prefix) || !value || !validDigest.test(value)) return
    const key = name.slice(prefix.length)
    if (uuid.test(key)) return { key, digest: value }
  }
  function read() {
    const records = new Map<string, string>()
    function add(name: string, value: string | null) {
      const receipt = parse(name, value)
      if (receipt) records.set(receipt.key, receipt.digest)
    }
    memory.forEach((value, key) => add(key, value))
    for (const store of stores) {
      if (!store) continue
      try {
        for (let i = 0; i < store.length; i++) {
          const name = store.key(i)
          if (name?.startsWith(prefix)) add(name, store.getItem(name))
        }
      } catch { /* Restricted storage can fail even after initialization. */ }
    }
    return records
  }

  function match(digest: string, records = read()) {
    for (const [id, value] of records) {
      if (value === digest || value === 'unknown' || digest === 'unknown') return id
    }
  }

  function remember(id: string, digest: string) {
    const name = prefix + id
    for (const store of stores) {
      if (!store) continue
      try {
        store.setItem(name, digest)
        if (store.getItem(name) === digest) return store === stores[0] ? 'shared' : 'tab'
      } catch { /* Fall back to tab storage, then to memory. */ }
    }
    memory.set(name, digest)
    return 'memory'
  }

  function forget(id: string) {
    const name = prefix + id
    memory.delete(name)
    for (const store of stores) {
      try { store?.removeItem(name) } catch { /* An old receipt can safely be checked again. */ }
    }
  }

  function exclusive<T>(op: () => T): Promise<T> {
    if (navigator.locks) return navigator.locks.request(prefix, op)
    return Promise.resolve(op())
  }
  const volatile = () => Array.from(memory.keys()).some(name => name.startsWith(prefix))
  return { prefix, read, match, remember, forget, exclusive, parse, volatile }
}
