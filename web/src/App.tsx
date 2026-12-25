import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError, api } from './api'
import type { Snapshot } from './types'
import { MaterialPanel } from './MaterialPanel'
import { FileTable } from './FileTable'
import { BatchPanel } from './BatchPanel'

// The server owns all state; the page only polls it, so a second tab stays
// consistent and a refresh or a reopened browser resumes mid-batch.
export default function App() {
  const [snap, setSnap] = useState<Snapshot | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)
  const busyRef = useRef(false)

  const refresh = useCallback(async () => {
    if (busyRef.current) return
    busyRef.current = true
    try {
      setSnap(await api.state())
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : '无法连接本地服务')
    } finally {
      busyRef.current = false
    }
  }, [])

  useEffect(() => {
    refresh()
    const timer = setInterval(refresh, 1000)
    return () => clearInterval(timer)
  }, [refresh])

  const run = useCallback(
    async (action: () => Promise<unknown>, onDone?: () => void) => {
      try {
        await action()
        setError(null)
      } catch (e) {
        setError(e instanceof ApiError ? e.message : '操作失败，请重试')
      }
      onDone?.()
      await refresh()
    },
    [refresh],
  )

  if (!snap) {
    return (
      <div className="layout">
        <p className="empty">{error ?? '正在连接本地服务…'}</p>
      </div>
    )
  }

  const running = !!snap.job?.running

  return (
    <div className="layout">
      <div className="page-head">
        <h1>v2kr 本地压缩</h1>
        <span className="sub">文件全程在本机处理，不上传网络</span>
        <button className="btn btn-ghost" onClick={() => void quitWithConfirm(run)}>
          退出本地服务
        </button>
      </div>

      {error && <div className="notice notice-error">{error}</div>}
      {!error && notice && <div className="notice">{notice}</div>}

      <MaterialPanel snap={snap} running={running} run={run} onNotice={setNotice} />
      <FileTable snap={snap} running={running} run={run} />
      <BatchPanel snap={snap} run={run} />
    </div>
  )
}

type Run = (action: () => Promise<unknown>, onDone?: () => void) => Promise<void>

// Quit asks for confirmation only when a batch is still running; the server
// answers the first call with 409 in that case.
async function quitWithConfirm(run: Run) {
  try {
    await api.quit(false)
    return
  } catch (e) {
    if (!(e instanceof ApiError) || e.code !== 'confirm-quit') {
      throw e
    }
  }
  if (window.confirm('压缩仍在进行中，退出会中止本次任务并清理未完成的文件。确定要退出本地服务吗？')) {
    await run(() => api.quit(true))
  }
}
