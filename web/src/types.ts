// Shared page state shapes mirroring the JSON returned by internal/web.

export type Candidate = {
  id: string
  path: string
  dir: string
  name: string
  size: number
  kind: string // jpeg | png | webp | video | ''
  checked: boolean
}

export type FileStatus = 'pending' | 'running' | 'compressed' | 'skipped' | 'failed' | 'canceled'

export type JobFile = {
  id: string
  name: string
  dir: string
  status: FileStatus
  before: number
  after: number
  message: string
}

export type JobTotals = {
  total: number
  processed: number
  compressed: number
  skipped: number
  failed: number
  canceled: number
  saved: number
}

export type JobState = {
  running: boolean
  cancelRequested: boolean
  finished: boolean
  wasCanceled: boolean
  currentId: string
  files: JobFile[]
  totals: JobTotals
  quality: number
  preset: string
  outputDir: string
}

export type ToolsState = { ok: boolean; error?: string }

export type Snapshot = {
  revision: number
  candidates: Candidate[]
  checkedCount: number
  checkedSize: number
  outputDir: string
  outputExplicit: boolean
  quality: number
  preset: string
  tools: ToolsState
  job: JobState | null
  dialogBusy: boolean
}

export type DialogOutcome = {
  kind: 'files' | 'folder'
  added: number
  duplicates: number
  unsupported: number
  subdirs?: number
  dir?: string
  emptyReason?: string
  errorMessage?: string
}
