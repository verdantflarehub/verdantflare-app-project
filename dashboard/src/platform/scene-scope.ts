import { onBeforeUnmount, onMounted, watch } from 'vue'
import type { AppSDK } from './types.ts'

// An application may stay mounted while another dashboard is active.
export function useSceneScope(sdk: AppSDK, target: () => unknown[], reset: () => void) {
  const identity = JSON.stringify(sdk.context.get())
  let operation = new AbortController()
  let hidden = false, expired = false
  const cancel = () => {
    operation.abort()
    operation = new AbortController()
    reset()
  }
  watch(target, cancel, { flush: 'sync' })
  const stops: Array<() => void> = []
  onMounted(() => {
    stops.push(sdk.context.subscribe(next => {
      if (JSON.stringify(next) !== identity) {
        expired = true
        cancel()
      }
    }), sdk.lifecycle.subscribe(event => {
      hidden = event !== 'active'
      if (event === 'dispose') expired = true
      if (hidden) cancel()
    }))
  })
  onBeforeUnmount(() => {
    expired = true
    stops.forEach(stop => stop())
    cancel()
  })
  return () => hidden || expired || JSON.stringify(sdk.context.get()) !== identity ? undefined : operation.signal
}
