import { computed, ref, shallowRef, watch } from 'vue'
import type { ProjectFile, ProjectOpen } from './project-content'
import { useHost } from './host'
import { resolveFilms, type FilmResult, type FilmSource } from './shot-video-time'

// Only the active shot and overview cards use this. Review and editing keep
// their own explicit selections, even if a newer clip exists.
export function useShotFilms(project: () => ProjectOpen, files: () => Map<string, ProjectFile>,
  source: () => FilmSource | undefined, busy: () => boolean = () => false) {
  const { appSDK } = useHost()
  const latest = ref('')
  const extra = shallowRef<FilmResult['extra']>()
  const waiting = ref(false)
  const pending = ref('')
  let held = false
  const hold = () => { held = true }
  function showLatest() {
    latest.value = pending.value
    pending.value = ''
  }
  const current = computed(source)
  let previous:FilmSource | undefined
  watch([project, () => JSON.stringify(current.value)], async ([p], [old], cleanup) => {
    const input = current.value
    const same = p===old && !!input?.key && input.key===previous?.key
    const before = latest.value || previous?.fallback
    previous = input
    if (!same) held = false
    // A range can arrive after playback starts. Keep a still-valid take mounted.
    const keep = same && before && (held || busy()) &&
      (input.ids.includes(before) || (before==='run' && extra.value?.run===input.run))
    latest.value = keep ? before : ''
    pending.value = ''
    if(!same || extra.value?.run!==input?.run) extra.value = undefined
    waiting.value = false
    if (!input?.ids.length || (input.ids.length === 1 && !input.run)) return
    const op = new AbortController()
    // Give quick metadata a chance to select the correct file before loading
    // bytes. A slow or offline provider must not stall the existing player.
    waiting.value = !same
    const timer = setTimeout(() => { waiting.value = false }, 350)
    cleanup(() => { op.abort(); clearTimeout(timer) })
    const result = await resolveFilms(appSDK, p, files(), input, op.signal)
    if (op.signal.aborted) return
    clearTimeout(timer)
    waiting.value = false
    if(!keep || before!=='run' || result.extra) extra.value = result.extra
    // A verified run can replace an import, but must not interrupt playback
    // or an edit. Offer the same explicit switch as for an archived take.
    const next = input.imported && result.extra ? 'run' : result.latest
    if (!next) return
    if (held || busy()) pending.value = next
    else latest.value = next
  }, {immediate:true})
  return {latest, extra, waiting, pending, hold, showLatest}
}
