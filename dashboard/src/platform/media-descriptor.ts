import { useHost } from './host.ts'

const prefix = 'vf.fixed-media.v1:'
const pending = new Map<string, Promise<unknown>>()
function stable(value: unknown) {
  const path = (value as {content_path?:unknown} | null)?.content_path
  return typeof path === 'string' && /^\/studio\/media\/[a-f0-9]{64}\/[a-f0-9]{64}\/(original-v1|thumbnail-(320|640)-v(1|2)|poster-(320|640)-v1)$/.test(path)
}
/** Descriptors contain immutable metadata and a stable same-origin path, never credentials.
 * Keep the control lookup out of subsequent visits as well as caching the media bytes. */
export async function fixedMedia<T>(identity: unknown, load: () => Promise<T>): Promise<T> {
  let key = ''
  try {
    const c = useHost().appSDK.context.get()
    key = prefix + JSON.stringify([c.userId, c.organizationId, c.stationId, c.appId, c.installationId, c.contextRevision, identity])
    const saved = localStorage.getItem(key)
    if (saved) {
      const value = JSON.parse(saved)
      if (stable(value)) return value as T
      localStorage.removeItem(key)
    }
  } catch { /* Storage is optional; HTTP caching still works when it is unavailable. */ }
  if (key && pending.has(key)) return pending.get(key) as Promise<T>
  const task = load().then(value => {
    if (key && pending.get(key) === task && stable(value)) try {
      const keys = Object.keys(localStorage).filter(k => k.startsWith(prefix))
      for (const old of keys.slice(0, Math.max(0, keys.length - 511))) localStorage.removeItem(old)
      localStorage.setItem(key, JSON.stringify(value))
    } catch { /* A storage quota cannot prevent reading media. */ }
    return value
  }).finally(() => { if (key && pending.get(key) === task) pending.delete(key) })
  if (key) pending.set(key, task)
  return task
}

export function forgetFixedMedia() {
  pending.clear()
  try { Object.keys(localStorage).filter(k => k.startsWith(prefix)).forEach(k => localStorage.removeItem(k)) } catch { /* optional */ }
}
