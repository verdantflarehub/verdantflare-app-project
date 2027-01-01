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
  return {
    episodes, episode, scene, shots, active, index,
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
