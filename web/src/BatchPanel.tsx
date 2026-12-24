import { useState } from 'react'
import { api } from './api'
import type { FileStatus, Snapshot } from './types'
import { formatBytes, statusLabels } from './lib/format'

type Run = (action: () => Promise<unknown>, onDone?: () => void) => Promise<void>

type Filter = 'all' | 'compressed' | 'skipped' | 'failed' | 'canceled'

const filters: { key: Filter; label: string }[] = [
  { key: 'all', label: '全部' },
  { key: 'compressed', label: '成功' },
  { key: 'skipped', label: '跳过' },
  { key: 'failed', label: '失败' },
  { key: 'canceled', label: '未完成' },
]

export function BatchPanel({ snap, run }: { snap: Snapshot; run: Run }) {
  const [filter, setFilter] = useState<Filter>('all')
  const job = snap.job
  const running = !!job?.running
  const totals = job?.totals

  const canStart =
    !running && snap.checkedCount > 0 && snap.tools.ok && !!snap.outputDir && !snap.dialogBusy

  const startBlockReason = snap.tools.ok
    ? snap.checkedCount === 0
      ? '请先勾选要压缩的文件'
      : !snap.outputDir
        ? '请先选择输出目录'
        : null
    : '未检测到 FFmpeg/ffprobe，无法开始压缩'

  return (
    <>
      {job && job.files.length > 0 && (
        <section className="card panel">
          <div className="row">
            <h2 className="panel-title" style={{ margin: 0 }}>
              本批结果
            </h2>
            {running && <span className="badge badge-running">进行中</span>}
            {!running && job.wasCanceled && <span className="badge badge-canceled">已取消</span>}
            {!running && !job.wasCanceled && job.finished && <span className="badge">已完成</span>}
            {running && job.files.find(f => f.status === 'running') && (
              <span className="hint" style={{ marginTop: 0 }}>
                当前：{job.files.find(f => f.status === 'running')?.name}
              </span>
            )}
          </div>
          <div className="stats" style={{ margin: '.5rem 0' }}>
            <span>
              进度 <strong>{totals?.processed ?? 0}/{totals?.total ?? 0}</strong>
            </span>
            <span>
              成功 <strong>{totals?.compressed ?? 0}</strong>
            </span>
            <span>
              跳过 <strong>{totals?.skipped ?? 0}</strong>
            </span>
            <span>
              失败 <strong>{totals?.failed ?? 0}</strong>
            </span>
            <span>
              未完成 <strong>{totals?.canceled ?? 0}</strong>
            </span>
            <span>
              节省空间 <strong>{formatBytes(totals?.saved ?? 0)}</strong>
            </span>
          </div>
          {running && (
            <div className="progress" style={{ marginBottom: '.5rem' }}>
              <div
                style={{
                  width: `${totals && totals.total > 0 ? (100 * totals.processed) / totals.total : 0}%`,
                }}
              />
            </div>
          )}
          <div className="tabs">
            {filters.map(f => {
              const count =
                f.key === 'all'
                  ? (totals?.total ?? 0)
                  : job.files.filter(x => x.status === (f.key as FileStatus)).length
              return (
                <button
                  key={f.key}
                  className={`tab ${filter === f.key ? 'active' : ''}`}
                  onClick={() => setFilter(f.key)}
                >
                  {f.label} ({count})
                </button>
              )
            })}
          </div>
          <table className="file-table">
            <tbody>
              {job.files
                .filter(f => filter === 'all' || f.status === filter)
                .map(f => (
                  <tr key={f.id}>
                    <td>
                      <div className="file-name">{f.name}</div>
                      <div className="file-dir">{f.message}</div>
                    </td>
                    <td style={{ whiteSpace: 'nowrap' }}>
                      <span className={`badge badge-${f.status}`}>{statusLabels[f.status]}</span>
                    </td>
                    <td style={{ textAlign: 'right', whiteSpace: 'nowrap' }}>
                      {f.status === 'compressed' && `${formatBytes(f.before)} → ${formatBytes(f.after)}`}
                    </td>
                  </tr>
                ))}
            </tbody>
          </table>
        </section>
      )}

      <div className="bottombar">
        <div className="bottombar-inner">
          <span className="stats">
            已选 <strong>{snap.checkedCount}</strong> 个 · {formatBytes(snap.checkedSize)}
            {totals && !running && (totals.compressed > 0 || totals.saved > 0) && (
              <>
                {' '}· 上批节省 <strong>{formatBytes(totals.saved)}</strong>
              </>
            )}
          </span>
          <span style={{ flex: 1 }} />
          {snap.tools.error && <span className="hint">{snap.tools.error}</span>}
          <button className="btn" onClick={() => void run(() => api.openOutput())} disabled={!snap.outputDir}>
            打开输出目录
          </button>
          {running && (
            <button
              className="btn btn-destructive"
              onClick={() => {
                if (window.confirm('确定取消本次压缩吗？未完成的文件将被清理，已完成的结果会保留。')) {
                  void run(() => api.cancel())
                }
              }}
            >
              取消任务
            </button>
          )}
          {!running && (
            <button
              className="btn btn-primary"
              disabled={!canStart}
              onClick={() => void run(() => api.start())}
              title={startBlockReason ?? undefined}
            >
              开始压缩
            </button>
          )}
        </div>
      </div>
    </>
  )
}
