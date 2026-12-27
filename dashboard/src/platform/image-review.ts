import type { ImageWork } from './image-content.ts'
import type { ProjectOpen } from './project-content.ts'
import { mediaKind, type WorkField } from './workbench.ts'

// Only files bound to this picture belong in its strip. The project file picker
// remains available separately for explicitly bringing in a different original.
export function imageReview(project: ProjectOpen) {
  const files = project.manifest.files.filter(f => mediaKind(f.path) === 'image')
  const byID = new Map(files.map(f => [f.file_id, f]))
  const pinned = (field?: WorkField) => {
    const file = field?.value && byID.get(field.value)
    return file && field.file_version && field.file_version === file.content_ref.version_id ? file : undefined
  }
  const generated = files.filter(file => /^workbench\/(candidate|selected)\//.test(file.path))
  return (fields: Record<string, WorkField>, work?: ImageWork) => {
    const chosen = fields.selected?.human ? pinned(fields.selected) : undefined
    const candidate = pinned(fields.candidate)
    const reference = pinned(fields.reference)
    const items = new Map<string, string>()
    function add(id: string | undefined, label: string) {
      if (id && byID.has(id) && !items.has(id)) items.set(id, label)
    }
    add(chosen?.file_id, '已选用')
    add(reference?.file_id, '本图参考')
    add(candidate?.file_id, '候选')
    let display: string | undefined
    for (const version of work?.versions || []) {
      const output = version.file_refs.find(f => f.purpose === 'output' &&
        byID.get(f.file_id)?.content_ref.version_id === f.content_ref.version_id)
      if (!output) continue
      const shown = version.key === work?.display_version_key
      if (shown) display = output.file_id
      add(output.file_id, shown ? '展示版 · ' + version.label : version.label)
    }
    const history = fields.generation?.candidate_inputs
    if (history) {
      let n = 0
      for (const file of generated) {
        if (!items.has(file.file_id) && Object.hasOwn(history, file.content_ref.version_id)) add(file.file_id, '历史候选 ' + ++n)
      }
    }
    const displayVersion = work?.versions.find(v => v.key === work.display_version_key)
    const summary = work?.versions.length
      ? [work.versions.length + ' 个制作版本', displayVersion ? '展示版 · ' + displayVersion.label : '未指定展示版'].join('　')
      : ''
    return {
      items, reference, summary,
      initial: chosen?.file_id || display || candidate?.file_id || reference?.file_id,
      compare: chosen || reference,
    }
  }
}
