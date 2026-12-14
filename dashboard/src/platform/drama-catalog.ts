import type { ProjectItem } from './project-content.ts'

export type CatalogAction = {
  action: 'rename' | 'delete'
  item: ProjectItem
  next?: string
}

const drama = 'ai_short_drama'
export function catalogEditable(rows: ProjectItem[]) {
  return rows.some(row => row.category === drama && (row.can_write === true || row.can_delete === true))
}

function target(rows: ProjectItem[], name: string, action: CatalogAction['action']) {
  const found = rows.filter(row => row.category === drama && row.name === name)
  if (!found.length) throw Error('当前列表中没有这部短剧，请核对完整片名。')
  if (found.length !== 1) throw Error('有同名短剧，请在目标作品卡上操作。')
  const item = found[0]
  if (action === 'delete') {
    if (item.can_delete !== true) throw Error('只有本剧所有者可以删除。')
    if (!Number.isSafeInteger(item.lifecycle_version) || item.lifecycle_version! < 0) throw Error('请刷新列表，重新核对项目状态。')
  } else if (item.can_write !== true) throw Error('你没有这部短剧的改名权限。')
  // Hold the exact card the user saw, independent of later list updates.
  return { ...item }
}

export function catalogProposal(text: string, rows: ProjectItem[]): CatalogAction {
  const request = text.trim().replace(/^(?:请)?(?:帮我)?\s*/, '').replace(/[。！]$/, '')
  if (/^(?:新建|创建|新增)/.test(request)) throw Error('请从「项目管理」新建项目。')
  const remove = request.match(/^删除(?:短剧|项目)?\s*《([^《》\r\n]+)》$/)
  if (remove) return { action: 'delete', item: target(rows, remove[1].trim(), 'delete') }
  const rename = request.match(/^(?:把|将)?《([^《》\r\n]+)》\s*(?:改名为|更名为|改为|改成)\s*《([^《》\r\n]+)》$/)
  if (!rename) throw Error('请用《》标明完整片名，每次办理一部短剧。')
  const name = rename[1].trim(), next = rename[2].trim()
  if (!next || [...next].length > 256) throw Error('新片名需要 1 至 256 个字符。')
  if (name === next) throw Error('新片名与原片名相同。')
  return { action: 'rename', item: target(rows, name, 'rename'), next }
}

export function recheckCatalog(proposal: CatalogAction, rows: ProjectItem[]) {
  const before = proposal.item
  const item = target(rows, before.name, proposal.action)
  if (item.project_id !== before.project_id || item.head_revision_id !== before.head_revision_id ||
      item.lifecycle_version !== before.lifecycle_version) {
    throw Error('这部短剧已更新，请刷新后重新核对。')
  }
  return item
}
