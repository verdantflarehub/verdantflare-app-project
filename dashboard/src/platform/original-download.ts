import { onBeforeUnmount, ref } from 'vue'
import { useHost } from './host'
import { accessStatus } from './client'
import { controlledContentPath, type ProjectReader } from './project-reader'

// Subscribe only while a user-initiated download is awaiting its fresh grant.
export function useOriginalDownload(onDenied?: () => void) {
  const downloading = ref(false), downloadProblem = ref('')
  let request: AbortController | undefined

  function cancelDownload() {
    request?.abort()
    request = undefined
    downloading.value = false
    downloadProblem.value = ''
  }
  onBeforeUnmount(cancelDownload)

  async function downloadOriginal(reader: ProjectReader, fileId: string) {
    if (request || !fileId || document.visibilityState === 'hidden') return
    const op = request = new AbortController()
    downloading.value = true
    downloadProblem.value = ''
    const { appSDK } = useHost()
    const stop = appSDK.lifecycle.subscribe(event => {
      if (event !== 'active') cancelDownload()
    })
    const stopContext = appSDK.context.subscribe(cancelDownload)
    const hidden = () => { if (document.visibilityState === 'hidden') cancelDownload() }
    document.addEventListener?.('visibilitychange', hidden)
    op.signal.addEventListener('abort', () => {
      stop()
      stopContext()
      document.removeEventListener?.('visibilitychange', hidden)
    }, { once: true })
    try {
      const result = await reader.downloadOriginal(fileId, op.signal)
      if (op.signal.aborted) return
      const link = document.createElement('a')
      link.href = controlledContentPath(result.content_path)
      link.download = reader.file(fileId).path.split('/').pop() || '原件'
      document.body.appendChild(link)
      try { link.click() } finally { link.remove() }
    } catch (error) {
      if (op.signal.aborted) return
      if (accessStatus(error)) onDenied?.()
      downloadProblem.value = '暂时无法取回原件，请核对权限后重试。'
    } finally {
      if (request === op) {
        op.abort()
        request = undefined
        downloading.value = false
      }
    }
  }
  return { downloading, downloadProblem, downloadOriginal, cancelDownload }
}
