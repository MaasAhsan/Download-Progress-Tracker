export type DownloadStatus = 'active' | 'done' | 'failed'

export type Download = {
  id: string
  label: string
  status: DownloadStatus
  /** Bytes so far, when known. */
  received: number | null
  /** Bytes in all, when known. */
  total: number | null
  /** 0 to 1, when known. */
  fraction: number | null
  /** Bytes a second. */
  speed: number | null
  startedAt: number
  updatedAt: number
  /** Recent speeds, oldest first. */
  samples: number[]
}

declare module 'claude-code' {
  interface PluginState {
    'download-tracker': { items: Shaped<Download[]>; hiddenAt: number; beat: number }
  }
}
