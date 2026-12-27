import type { Workbench, WorkbenchChange } from './workbench.ts'

// A title can be edited. Keep the batch, unit and position in the stable object key.
export function slot(key: string) {
  const parts = /^draft\/([a-f0-9-]{36})\/(story|script)\/(0[1-9]|1[0-9]|20)$/.exec(key)
  if (parts) return { story: parts[2] === 'story', number: Number(parts[3]) }
}

export function batchDrafts(group: string, count: number, story: boolean, source: Workbench[string]) {
  const keys: string[] = []
  const ops: WorkbenchChange[] = []
  for (let n = 1; n <= count; n++) {
    const object = ['draft', group, story ? 'story' : 'script', String(n).padStart(2, '0')].join('/')
    keys.push(object)
    ops.push({ action: 'edit', object, field: 'title', value: (story ? '故事方案 ' : '试写稿 ') + n })
    for (const field of ['outline', 'direction', 'idea', 'characters', 'source']) {
      const value = source[field]?.value
      if (value?.trim()) ops.push({ action: 'edit', object, field, value })
    }
  }
  return { keys, ops }
}

export function candidateText(data: Workbench, key: string) {
  return data[key]?.prompt?.value || (slot(key)?.story ? data[key]?.scenes?.value : '')
}

// Store only the operation ID. Scope the lookup to the actor, fixed revision,
// object and entire request, without persisting manuscript text in the browser.
export async function pendingRewrite(
  storage: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>,
  actor: Pick<import('./types.ts').Context, 'organizationId' | 'stationId' | 'installationId' | 'userId'>,
  input: object,
  create: () => string,
) {
  const request = [actor.stationId, actor.organizationId, actor.installationId, actor.userId, input]
  const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(JSON.stringify(request)))
  const key =
    'project:rewrite:' + Array.from(new Uint8Array(bytes), (x) => x.toString(16).padStart(2, '0')).join('')
  try {
    const prior = storage.getItem(key)
    const operation = prior ?? create()
    if (!/^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(operation))
      throw Error()
    if (!prior) storage.setItem(key, operation)
    if (storage.getItem(key) !== operation) throw Error()
    return {
      operation,
      finish() {
        if (storage.getItem(key) === operation) storage.removeItem(key)
      },
    }
  } catch {
    throw Error('无法保留原试写请求，请检查浏览器存储。本次未提交。')
  }
}
