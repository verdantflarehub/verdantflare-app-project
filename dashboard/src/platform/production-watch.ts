import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useHost } from './host'

// A wake-up only refreshes the read side. Writes have their own receipts,
// and must never be retried by visibility, timer or connectivity events.
export function useProductionWatch(refresh: () => void, suspend: (offline: boolean) => void, poll = true) {
  const offline = ref(globalThis.navigator?.onLine === false)
  const paused = ref(offline.value || globalThis.document?.visibilityState === 'hidden')
  let interval: ReturnType<typeof setInterval> | undefined

  let hidden = false, disposed = false
  const {appSDK} = useHost()

  function sync() {
    const wasPaused = paused.value
    paused.value = disposed || hidden || offline.value || globalThis.document?.visibilityState === 'hidden'
    if (paused.value) suspend(offline.value)
    else if (wasPaused) refresh()
  }
  const stop = appSDK.lifecycle.subscribe(event => {
    if (disposed) return
    if (event === 'dispose') disposed = true
    else if (event === 'hidden') hidden = true
    else if (event === 'active') hidden = false
    else return
    sync()
  })
  function connected() { offline.value = false; sync() }
  function disconnected() { offline.value = true; sync() }
  onMounted(() => {
    globalThis.document?.addEventListener?.('visibilitychange', sync)
    globalThis.window?.addEventListener?.('online', connected)
    globalThis.window?.addEventListener?.('offline', disconnected)
    if (paused.value) suspend(offline.value)
    else refresh()
    if (poll) interval = setInterval(() => { if (!paused.value) refresh() }, 30_000)
  })
  onBeforeUnmount(() => {
    disposed = true
    stop()
    paused.value = true
    globalThis.document?.removeEventListener?.('visibilitychange', sync)
    globalThis.window?.removeEventListener?.('online', connected)
    globalThis.window?.removeEventListener?.('offline', disconnected)
    if (interval !== undefined) clearInterval(interval)
  })
  return paused
}
