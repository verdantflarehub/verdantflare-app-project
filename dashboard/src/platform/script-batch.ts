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
    for (const field of ['outline', 'direction', 'idea', 'characters']) {
      const value = source[field]?.value
      if (value?.trim()) ops.push({ action: 'edit', object, field, value })
    }
  }
  return { keys, ops }
}

export function candidateText(data: Workbench, key: string) {
  return data[key]?.prompt?.value || (slot(key)?.story ? data[key]?.scenes?.value : '')
}
