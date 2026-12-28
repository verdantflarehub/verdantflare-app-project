import type { DramaEpisode, DramaGlobal, DramaShot } from './project-content.ts'

// Match ordinal numbers as whole tokens. Keep stable IDs and filenames searchable too.
function ordinal(raw: string) {
  if (/^\d+$/.test(raw)) return String(Number(raw))
  const digits = raw.replace(/[零〇一二两三四五六七八九]/g, c => String('零一二三四五六七八九'.indexOf(c === '两' ? '二' : c === '〇' ? '零' : c)))
  if (/^\d+$/.test(digits)) return String(Number(digits))
  const parts = /^(?:(\d)千)?0?(?:(\d)百)?0?(?:(\d?)十)?0?(\d)?$/.exec(digits)
  if (!parts) return raw
  return String(Number(parts[1] || 0)*1000 + Number(parts[2] || 0)*100 +
    (parts[3] === undefined ? 0 : Number(parts[3] || 1)*10) + Number(parts[4] || 0))
}

export function searchTerms(text: string) {
  return text.toLowerCase().replace(/第\s*([0-9零〇一二两三四五六七八九十百千]+)\s*([集场镜])/g,
    (_, n, kind) => ' 第' + ordinal(n) + kind + ' ').match(/\S+/g) || []
}

function numberOf(key: string, pattern: RegExp, index: number) {
  return Number(pattern.exec(key)?.[1]) || index + 1
}

export function shotLocations(episode: DramaEpisode, index: number) {
  const result = new Map<DramaShot,string>()
  const ep = numberOf(episode.key, /^E(\d+)$/i, index)
  episode.scenes.forEach((scene, i) => {
    const sc = numberOf(scene.key, /^(?:E\d+-)?S(\d+)$/i, i)
    scene.shots.forEach((shot, j) => {
      const n = numberOf(shot.key, /^(?:E\d+-(?:S\d+-)?(?:SH)?|SH)(\d+)$/i, j)
      result.set(shot, [episode.key, episode.title, scene.key, scene.title, shot.key, shot.title,
        '第'+ep+'集', '第'+sc+'场', '第'+n+'镜'].join(' '))
    })
  })
  return result
}

export function stateNames(name: string, state?: string) {
  if (!state) return name
  const parts = state.split(/[·・\s]+/).filter(Boolean)
  return [name, state, ...parts.flatMap(p => [p+name, name+p])].join(' ')
}

// Resolve the card and its destination together. Never combine two different ages.
export function findMaterial(g: DramaGlobal, search: string) {
  const terms = searchTerms(search)
  const matches = (text:string) => terms.every(term => text.toLowerCase().includes(term))
  if (matches(g.name)) return {state:undefined}
  const states = (g.states || []).filter(s => matches(stateNames(g.name,s.name)))
  if (states.length) return {state:states.length===1 ? states[0].key : undefined}
  if (matches(g.name+' '+(g.description || ''))) return {state:undefined}
}
