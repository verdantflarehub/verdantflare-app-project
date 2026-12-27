import type { ProjectContent } from './project-content.ts'
import { outputKinds, type OutputKind } from './delivery-import.ts'

// Labels come from declared usage, never from the order of revisions.
const roles = new Map(Object.entries({
  script: '剧本', character_bio: '人物小传', character: '人物设计', wardrobe_bible: '服装设定',
  prop_bible: '道具设定', location_bible: '场景设定', continuity: '连续性记录',
  audio: '声音素材', video: '视频素材', image: '图片素材', reference: '参考资料',
  source: '原始素材', asset: '制作素材', output: '制作成果', deliverable: '交付成果',
  review: '审核记录', verification: '核验记录', report: '制作报告', document: '项目文档',
  doc: '项目文档', domain: '项目数据', domain_document: '项目数据', metadata: '文件信息',
  thumbnail: '预览图', entry: '项目说明', cover: '项目封面', prompt: '提示词',
}))
export function filePurpose(role?: string) {
  return roles.get(role ?? '') || '其他资料'
}
export function fileLimit(shown: string) {
  const count = /^\d{1,6}$/.test(shown) ? Number(shown) : 0
  return Math.max(60, count)
}

const postOutputs = new Map([
  ['result.psd', '分层工程'],
  ['result.png', '效果图'],
  ['comparison_ab.png', '前后对比'],
])

type FileEntry = { file_id: string; role?: string; path: string }
type FileLabel = { category: string; title: string }

const speechOutputs = new Map([
  ['original.wav', { title: '配音原声', role: 'audio' }],
  ['editing.wav', { title: '剪辑副本', role: 'audio' }],
  ['report.json', { title: '配音报告', role: 'report' }],
  ['generation.json', { title: '生成记录', role: 'metadata' }],
])

// Only group the four known speech outputs in the same take directory.
// Older production manifests used "reference" for some or all of the files.
function addSpeechLabels(files: readonly FileEntry[], labels: Map<string, FileLabel>) {
  const takes = new Map<string, { episode: number; entries: Map<string, FileEntry>; invalid: boolean }>()
  for (const file of files) {
    const name = file.path.slice(file.path.lastIndexOf('/') + 1)
    const output = speechOutputs.get(name)
    if (!output) continue
    const dir = file.path.slice(0, file.path.lastIndexOf('/'))
    const match = /^episodes\/E(\d{1,6})\/production-v\d+\/(?:audio\/takes|model-motion-v\d+(?:\/(?:voice-validation|voice-morph|ending-dialogue|token-dialogue)-v\d+)?)\/[^/]+$/.exec(dir)
    if (!match || !Number(match[1])) continue
    const take = takes.get(dir) ?? { episode: Number(match[1]), entries: new Map<string, FileEntry>(), invalid: false }
    if (take.entries.has(name) || (file.role !== output.role && file.role !== 'reference')) take.invalid = true
    take.entries.set(name, file)
    takes.set(dir, take)
  }
  const counts = new Map<number, number>()
  for (const { episode, entries, invalid } of takes.values()) {
    if (invalid || entries.size !== speechOutputs.size) continue
    const group = (counts.get(episode) ?? 0) + 1
    counts.set(episode, group)
    for (const [name, file] of entries) {
      const title = `第 ${episode} 集 · 第 ${group} 组 · ${speechOutputs.get(name)!.title}`
      labels.set(file.file_id, { category: '配音', title })
    }
  }
}

// Derive labels once per manifest, before filtering or pagination. A group
// identifies related files in this view only, never a version or an approval.
export function groupedFileLabels(files: readonly FileEntry[], drama?:ProjectContent['ai_short_drama']) {
  const groups = new Map<string, number>()
  const labels = new Map<string, FileLabel>()
  for (const file of files) {
    if (file.role !== 'asset') continue
    const match = /^photocraft\/(pcop_[0-9a-f]{19})\/([^/]+)$/.exec(file.path)
    if (!match) continue
    const purpose = postOutputs.get(match[2])
    if (!purpose) continue
    const group = groups.get(match[1]) ?? groups.size + 1
    groups.set(match[1], group)
    labels.set(file.file_id, { category: '图像后期', title: `第 ${group} 组 · ${purpose}` })
  }
  addSpeechLabels(files, labels)
  // Use the delivery record to determine scope. Equal names may belong to different episodes.
  const episodes = new Map(drama?.episodes.map(ep=>[ep.key,ep.title]))
  const uploads = new Map(drama?.deliverables.filter(d=>d.file_ids.length===1).map(d=>[d.file_ids[0],d]))
  const repeated = new Map<string,FileLabel[]>()
  for(const f of files) {
    if(f.role!=='deliverable')continue
    const [dir,kind,commit,name,...rest]=f.path.split('/')
    if(dir!=='deliverables'||!Object.hasOwn(outputKinds,kind)||!commit||!name||rest.length)continue
    const record=uploads.get(f.file_id)
    const scope=record?.key==='upload_'+commit.replaceAll('-','') ?
      record.episode_key ? episodes.get(record.episode_key) : '全剧' : undefined
    const category=outputKinds[kind as OutputKind]
    const label={category,title:[scope,category,name].filter(Boolean).join(' · ')}
    labels.set(f.file_id,label)
    const group=repeated.get(label.title)??[]
    group.push(label)
    repeated.set(label.title,group)
  }
  for(const group of repeated.values()){
    if(group.length>1)group.forEach((label,index)=>{label.title+=' · 第 '+(index+1)+' 份'})
  }
  return labels
}
