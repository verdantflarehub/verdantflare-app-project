import type { CreativeVideoContent, ProjectFile } from './project-content.ts'

type Variant = CreativeVideoContent['delivery_variants'][number]
type Work = Pick<CreativeVideoContent, 'delivery_variants' | 'packages'>
export function deliverySelection(work: Work, variantKey: string, packageKey: string) {
  const requested = work.packages.find((p) => p.key === packageKey)
  const key = variantKey || requested?.variant_key
  const variant = key
    ? work.delivery_variants.find((v) => v.key === key)
    : (work.delivery_variants.find((v) => v.key === work.packages.at(-1)?.variant_key) ??
      work.delivery_variants.at(-1))
  const packages = work.packages.filter((p) => p.variant_key === variant?.key)
  // A stale or inconsistent deep link must never offer another file for download.
  const pack = packageKey ? packages.find((p) => p.key === packageKey) : packages.at(-1)
  const missing = !!((variantKey && !variant) || (packageKey && !pack))
  return { variant, packages, pack, missing }
}
export const editName = (edits: { key: string }[], key?: string | null) => {
  const i = edits.findIndex((e) => e.key === key)
  return i < 0 ? '待选剪辑' : '方案 ' + (i + 1)
}
export function formatName(v: Pick<Variant, 'width' | 'height'>) {
  return (
    (v.width === v.height ? '方形' : v.width > v.height ? '横版' : '竖版') +
    ' · ' +
    v.width +
    ' × ' +
    v.height
  )
}
export function deliveryFileName(file: ProjectFile, index: number) {
  const name = file.path.split('/').at(-1)!
  const ext = name.includes('.') ? name.split('.').at(-1)?.toUpperCase() : ''
  return '文件 ' + (index + 1) + ' · ' + (/^[a-f0-9-]{36}\./i.test(name) ? ext : name)
}
export const reviewKinds: Record<string, string> = {
  creative: '创意',
  rights: '权利',
  technical: '技术',
  client: '客户',
}
export function reviewLabel(kind: string) {
  return Object.hasOwn(reviewKinds, kind) ? reviewKinds[kind] : '其他'
}
const labels: Record<string, string> = {
  rough: '试剪',
  review: '送审中',
  picture_locked: '已锁片',
  candidate: '候选',
  ready: '待交付',
  delivered: '已交付',
  pending: '待审核',
  in_review: '审核中',
  approved: '已通过',
  changes_requested: '需修改',
  rejected: '未通过',
}
export function deliveryState(key?: string | null) {
  return key && Object.hasOwn(labels, key) ? labels[key] : '待确认'
}
