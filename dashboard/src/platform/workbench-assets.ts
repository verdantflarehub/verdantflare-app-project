import { searchTerms, shotLocations, stateNames } from './drama-search.ts'
import { editName, formatName } from './creative-delivery.ts'
import { filePurpose } from './file-purpose.ts'
import { mediaKind, mvAudioObject, originalFiles, shotOriginals, types, type Workbench, type WorkObject } from './workbench.ts'
import type { ContentRef, DramaVersion, ProjectContent, ProjectFile, ProjectOpen } from './project-content.ts'

export type AssetUse = {
  label: string
  searchText?: string
  textVersion?: string
  object?: string
  tab?: string
  position?: Record<string, string>
}

export type AssetEntry = {
  key: string
  title: string
  kind: string
  source: string
  version: string
  file?: ProjectFile
  text?: string
  generatedPath?: boolean
  scriptObject?: string
  uses: AssetUse[]
}

const kinds = { image: '图片', video: '视频', audio: '音频', file: '文件' }
const attachmentLabels = { reference: '参考资料', candidate: '候选', selected: '当前选用' } as const

export function assetMatch(search: string) {
  const terms = searchTerms(search)
  return (common: (string | undefined)[], uses: AssetUse[]) => {
    if (!terms.length) return true
    const file = searchTerms(common.join(' ')).join(' ')
    const remaining = terms.filter((term) => !file.includes(term))
    // A single file can belong to many episodes. Never mix positions to satisfy a query.
    return !remaining.length || uses.some((use) => {
      const location = searchTerms([use.label, use.textVersion, use.searchText, ...Object.values(use.position || {})].join(' ')).join(' ')
      return remaining.every((term) => location.includes(term))
    })
  }
}

export function matchingAssets(rows: AssetEntry[], search: string, kind = '', links?: ReadonlyMap<string, AssetUse[]>) {
  const matches = assetMatch(search)
  return rows.filter((row) => {
    if (kind && row.kind !== kind) return false
    // Generated titles borrow one usage label. Grouped text borrows its first draft's version.
    const title = row.generatedPath && row.uses.length > 1 ? undefined : row.title
    const related = row.file && links?.get(row.file.file_id)
    return matches([row.kind, title, row.source, row.file?.path, row.file && row.version, row.text],
      related ? [...row.uses, ...related] : row.uses)
  })
}

// Index the current authorized manifest only. Two logical files can point to the
// same artifact version, and the same logical file can change between revisions.
export function projectAssets(
  project: ProjectOpen,
  content: ProjectContent | null,
  board: Workbench,
  objects: WorkObject[],
) {
  const files = new Map<string, AssetEntry>()
  const texts: AssetEntry[] = []
  const sharedText = new Map<string, AssetEntry>()
  for (const file of project.manifest.files) {
    const version = file.content_ref.version_id
    const entry = file.file_id === project.manifest.entry_document_id
    const purpose = entry
      ? '项目说明'
      : file.role === 'candidate'
        ? '候选'
        : file.role === 'selected'
          ? '选用记录'
          : filePurpose(file.role)
    files.set(file.file_id, {
      key: file.file_id + '/' + version,
      title: entry ? purpose : file.path.split('/').pop() || file.path,
      kind: kinds[mediaKind(file.path)],
      source: purpose,
      version,
      file,
      uses: [],
    })
  }
  function add(id: string | null | undefined, use: AssetUse, fixed?: ContentRef) {
    if (!id) return
    const row = files.get(id)
    const ref = row?.file?.content_ref
    if (
      !row ||
      !ref ||
      (fixed &&
        (fixed.store_id !== ref.store_id ||
          fixed.artifact_id !== ref.artifact_id ||
          fixed.version_id !== ref.version_id))
    )
      return
    row.uses.push(use)
  }
  function at(tab: string, position: Record<string, string>, label: string): AssetUse {
    return { tab, position, label }
  }

  for (const { key, name } of objects) {
    const row = board[key]
    if (!row) continue
    for (const k of ['reference', 'candidate', 'selected'] as const) {
      const field = row[k]
      if (
        field?.value &&
        (k !== 'selected' || field.human) &&
        field.file_version &&
        files.get(field.value)?.version === field.file_version
      ) {
        add(field.value, { object: key, label: name + ' · ' + attachmentLabels[k] })
      }
    }
    for (const [id,version] of shotOriginals(row)) {
      const file=files.get(id)
      if (file?.version === version && file.file && /[.]mp4$/i.test(file.file.path))
        add(id, { object:key, label:name + ' · 导入原片' })
    }
    const writing = project.manifest.category === 'script'
    const labels: Record<string, string> = {
      prompt: row.final?.human && row.final.value === row.prompt?.version ? '定稿' : '正文',
      idea: '故事起点',
      direction: '固定条件与可变方向',
      source: '原作片段',
      ...Object.fromEntries(types.script.sections),
    }
    for (const [field, label] of Object.entries(writing ? labels : { lyrics: '歌词' })) {
      const value = row[field]
      if (!value?.value.trim()) continue
      // Group matching source fields for display only. Each draft keeps its own version and link.
      const use = { label: name + ' · ' + label, object: key, textVersion: value.version }
      const group = ['outline', 'direction', 'idea', 'characters', 'source'].includes(field) && field + ':' + value.value
      const same = group && sharedText.get(group)
      if (same) {
        same.uses.push(use)
        same.title = label + ' · ' + same.uses.length + ' 稿同文'
        continue
      }
      const item: AssetEntry = {
        key: [key, field, value.version].join('/'),
        title: use.label,
        kind: writing ? '剧本' : '歌词',
        version: value.version,
        source: '工作台',
        text: value.value,
        scriptObject: field === 'prompt' ? key : undefined,
        uses: [use],
      }
      texts.push(item)
      if (group) sharedText.set(group, item)
    }
  }
  const track = board[mvAudioObject]?.reference
  if (track?.human && track.file_version && files.get(track.value)?.version === track.file_version)
    add(track.value, { label: 'MV 本片音源', tab: 'desk' })

  const drama = content?.ai_short_drama
  if (drama) {
    function versions(items: DramaVersion[], selected: (key: string) => boolean, use: AssetUse, states?: Map<string,string>) {
      for (const v of items) {
        const label = [use.label, v.label, selected(v.key) ? '已选版本' : '制作版本'].join(' · ')
        const target = {
          ...use,
          searchText: states?.get(v.state_key || '') ?? use.searchText,
          label,
          position: { ...use.position, version: v.key, ...(v.state_key ? { state: v.state_key } : {}) },
        }
        for (const f of v.file_refs) add(f.file_id, target, f.content_ref)
        // These document IDs are scoped to this revision, just as in DramaVersions.
        const linked = new Set(v.file_refs.map((f) => f.file_id))
        function record(id: string | null | undefined, purpose: string) {
          if (!id || linked.has(id)) return
          linked.add(id)
          add(id, { ...target, label: label + ' · ' + purpose })
        }
        for (const id of v.generation_record_file_ids || []) record(id, '制作记录')
        record(v.change_record_file_id, '修改记录')
        record(v.lighting_record_file_id, '灯光方案')
        record(v.spatial_record_file_id, '白模空间与相机说明')
        record(v.composition_file_id, '固定剪辑来源')
        record(v.review?.record_file_id, '审核记录')
      }
    }
    add(drama.script_file_id, { tab: 'script', label: '剧本正文' })
    const materials = new Map(drama.globals.map((g) => [g.key, g]))
    for (const g of drama.globals) {
      const target = at(g.kind, { material: g.key }, g.name)
      for (const id of g.file_ids) add(id, target)
      for (const id of g.reference_file_ids) add(id, { ...target, label: g.name + ' · 参考' })
      versions(g.versions, (k) => g.selected_versions.some((s) => s.version_key === k), target,
        new Map((g.states || []).map(s => [s.key,stateNames(g.name,s.name)])))
    }
    const episodes = new Map(drama.episodes.map((ep) => [ep.key, ep]))
    for (const u of drama.usages) {
      const g = materials.get(u.global_key)
      const ep = episodes.get(u.target.episode_key)
      if (!ep || !g) continue
      const sc = ep.scenes.find((s) => s.key === u.target.scene_key)
      const shot = sc?.shots.find((s) => s.key === u.target.shot_key)
      if ((u.target.scene_key && !sc) || (u.target.shot_key && !shot)) continue
      const use = at(
        'production',
        { episode: ep.key, ...(sc && { scene: sc.key }), ...(shot && { shot: shot.key }) },
        [g.name, ep.title, sc?.title, shot?.title].filter(Boolean).join(' · '),
      )
      // A material's presence alone does not select any one of its pictures.
      const fixed = g.versions.find((v) => v.key === u.version_key)
      for (const f of fixed?.file_refs || []) add(f.file_id, use, f.content_ref)
    }
    for (const [index, ep] of drama.episodes.entries()) {
      const locations = shotLocations(ep,index)
      add(ep.script_file_id, at('script', { episode: ep.key }, ep.title + ' · 剧本'))
      add(ep.output_file_id, at('delivery', {}, ep.title + ' · 成片'))
      add(ep.edit_file_id, at('production', { view: 'editing', episode: ep.key }, ep.title + ' · 剪辑'))
      for (const sc of ep.scenes)
        for (const shot of sc.shots) {
          const position = { episode: ep.key, scene: sc.key, shot: shot.key }
          const title = [ep.title, sc.title, shot.key, shot.title].join(' · ')
          const use = (label:string, view?:string) => ({
            ...at('production',view ? {...position,view} : position,label), searchText:locations.get(shot),
          })
          add(shot.image_file_id, use(title + ' · 分镜','boards'))
          for (const id of shot.reference_file_ids) add(id, use(title + ' · 镜头参考'))
          for (const id of new Set([...shot.result_file_ids, shot.selected_result_file_id])) {
            add(
              id,
              use(title + (id === shot.selected_result_file_id ? ' · 当前选用' : ' · 条次'),'quality'),
            )
          }
          versions(
            shot.versions,
            (k) => shot.selected_versions.some((s) => s.version_key === k),
            use(title),
          )
        }
    }
    for (const d of drama.deliverables) {
      const use = at('delivery', { deliverable: d.key }, d.title + ' · 交付版本')
      for (const id of d.file_ids) add(id, use)
      versions(d.versions, (k) => k === d.selected_version_key, use)
    }
  }

  const film = content?.creative_video
  if (film) {
    const takes = new Map(film.takes.map((t) => [t.key, t]))
    for (const s of film.shots) add(s.storyboard_file_id, at('shots', { shot: s.key }, s.key + ' · 分镜'))
    for (const t of film.takes)
      add(t.file_id, at('shots', { shot: t.shot_key }, t.shot_key + ' · 条次 ' + t.key))
    for (const edit of film.edits) {
      const entry = at('edit', { edit: edit.key }, '剪辑 · ' + editName(film.edits, edit.key))
      add(edit.project_file_id, entry)
      for (const item of edit.items) {
        const take = takes.get(item.take_key)
        if (take)
          add(take.file_id, {
            ...entry,
            label: [entry.label, take.shot_key, take.key, '时间线第 ' + item.timeline_in_frame + ' 帧'].join(
              ' · ',
            ),
          })
      }
    }
    for (const pack of film.packages) {
      const variant = film.delivery_variants.find((v) => v.key === pack.variant_key)
      const name = variant ? [formatName(variant)] : []
      const order = film.packages.filter(p=>p.variant_key===pack.variant_key).indexOf(pack) + 1
      add(
        pack.media_file_id,
        at(
          'delivery',
          { variant: pack.variant_key, package: pack.key },
          ['成片', ...name, '导出 ' + order, editName(film.edits,pack.edit_key)].join(' · '),
        ),
      )
    }
  }
  for (const s of content?.video?.storyboards || []) {
    const target = at('storyboards', { item: s.key }, s.title)
    add(s.image_file_id, target)
    for (const id of [...s.reference_file_ids, ...s.result_file_ids]) add(id, target)
  }
  const music = content?.music
  if (music) {
    for (const [tab, items] of [
      ['songs', music.songs],
      ['mvs', music.mvs],
      ['voice', [...music.voice.recordings, ...music.voice.models]],
    ] as const) {
      for (const t of items) {
        const target = at(tab, { item: t.key }, t.title)
        for (const id of new Set([...t.file_ids, ...t.reference_file_ids, ...t.result_file_ids]))
          add(id, target)
        for (const v of t.production?.versions || []) {
          const label = [
            t.title,
            v.label,
            v.key === t.production?.selected_version_key ? '当前选用' : '制作版本',
          ].join(' · ')
          for (const f of v.file_refs)
            add(f.file_id, at(tab, { item: t.key, version: v.key }, label), f.content_ref)
        }
      }
    }
  }
  const image = content?.image
  for (const id of image?.reference_file_ids || []) add(id, { tab: 'image_materials', label: '项目参考' })
  for (const id of image?.process_file_ids || []) add(id, { tab: 'image_materials', label: '制作资料' })
  for (const w of image?.works || []) {
    for (const id of w.reference_file_ids) add(id, at('works', { item: w.key }, w.title + ' · 参考'))
    for (const v of w.versions) {
      const label = [w.title, v.label, v.key === w.display_version_key ? '展示版本' : '制作版本'].join(' · ')
      const target = at('works', { item: w.key, version: v.key }, label)
      for (const f of v.file_refs) add(f.file_id, target, f.content_ref)
      for (const id of v.reference_file_ids) add(id, { ...target, label: label + ' · 参考' })
    }
  }
  const originals = originalFiles(board)
  for (const row of files.values()) {
    const path = row.file!.path
    if (!/^workbench\/(reference|candidate|selected|imported_take)\/[0-9a-f-]{36}\.\w+$/i.test(path)) continue
    const primary = row.uses.find((u) => u.label.endsWith(' · 当前选用')) || row.uses[0]
    const format = path.slice(path.lastIndexOf('.') + 1).toUpperCase()
    row.generatedPath = true
    if (originals.has(row.key) && row.file!.role === 'reference' && mediaKind(path) === 'video') {
      row.source = '原片'
      row.title = [row.source, format, row.version.slice(-6)].join(' · ')
      continue
    }
    const role = row.source === '参考资料' ? '参考' : row.source
    row.title = [primary?.label || role + row.kind, format, row.version.slice(-6)].join(' · ')
  }
  return [...texts, ...files.values()]
}

export type AssetView = { search: string; kind: string; key?: string }
