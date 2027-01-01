import type { DramaEpisode, DramaScene, ProjectContent } from './project-content.ts'
import type { Workbench } from './workbench.ts'

const firstScene = (episode: DramaEpisode) => episode.scenes.find(scene => scene.shots.length)
const shotKey = (episode: DramaEpisode, scene: DramaScene, key: string) =>
  ['shot', episode.key, scene.key, key].join('/')

// 首拍只决定进场落点，不改变本场的分镜顺序。
export function shotNavigation(episodes: DramaEpisode[], board: Workbench, focus: string) {
  const [, ep, sc] = focus.split('/')
  const episode = episodes.find(e => e.key === ep && firstScene(e)) || episodes.find(firstScene)
  if (!episode) return
  const scene = episode.scenes.find(s => s.key === sc && s.shots.length) || firstScene(episode)!
  function start(e: DramaEpisode, s = firstScene(e)) {
    if (!s?.shots.length) return
    const first = s.shots.find(t => board[shotKey(e, s, t.key)]?.first?.value === '1')
    return shotKey(e, s, (first || s.shots[0]).key)
  }
  const shots = scene.shots.map(shot => {
    const key = shotKey(episode, scene, shot.key)
    return { key, shot, first: board[key]?.first?.value === '1' }
  })
  const active = shots.find(item => item.key === focus) ||
    shots.find(item => item.first) || shots[0]
  const index = shots.indexOf(active)
  const offset = Math.max(0, index - 2)
  function findShots(text: string) {
    const query = text.normalize('NFKC').trim().toLowerCase()
    const number = query.match(/^(?:sh?[-_ ]?|第)?\s*0*(\d+)\s*镜?$/)?.[1]
    return episodes.flatMap((e, ei) => e.scenes.flatMap((s, si) => {
      if (!query && (e !== episode || s !== scene)) return []
      return s.shots.flatMap((t, i) => {
        const code = t.key.normalize('NFKC').toLowerCase()
        if (query && (number
          ? (code.match(/^(?:sh?[-_ ]?)?0*(\d+)$/)?.[1] ?? String(i+1)) !== number
          : !code.includes(query) && !t.title.normalize('NFKC').toLowerCase().includes(query))) return []
        const key = shotKey(e,s,t.key)
        return [{key, shot:t, first:board[key]?.first?.value === '1', episode:e, scene:s, ei, si}]
      })
    }))
  }
  return {
    episodes, episode, scene, shots, active, index, findShots,
    sample: shots.slice(offset, offset + 3),
    enterEpisode: (key: string) => {
      const target = episodes.find(e => e.key === key)
      return target && start(target)
    },
    enterScene: (key: string) => {
      const target = episode.scenes.find(s => s.key === key)
      return target && start(episode, target)
    },
  }
}

export type ShotNavigation = NonNullable<ReturnType<typeof shotNavigation>>

// A project may have been revised while the tab reloaded. Never resolve a
// missing target by matching the same shot number in a different scene.
export function hasShot(content: ProjectContent | null, focus: string) {
  if (!focus || !content) return false
  if (content.creative_video) return content.creative_video.shots.some(s => 'shot/' + s.key === focus)
  if (content.video) return content.video.storyboards.some(s => 'board/' + s.key === focus)
  return !!content.ai_short_drama?.episodes.some(e =>
    e.scenes.some(s => s.shots.some(t => shotKey(e, s, t.key) === focus)))
}

// A single handoff between pagehide and the next mount in this tab. The SDK
// can still report the previous target while Studio checks a navigation.
export function takeReloadShot(storage: Storage, key: string, project: string, path: string) {
  const raw = storage.getItem(key)
  if (!raw) return
  storage.removeItem(key)
  const saved = JSON.parse(raw)
  if (project && saved?.project === project && saved.path === path && typeof saved.focus === 'string' &&
      Number.isFinite(saved.at) && Math.abs(Date.now() - saved.at) < 60000) return saved.focus as string
}
