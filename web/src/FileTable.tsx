import { api } from './api'
import type { Snapshot } from './types'
import { formatBytes, kindLabel } from './lib/format'

type Run = (action: () => Promise<unknown>, onDone?: () => void) => Promise<void>

type Props = {
  snap: Snapshot
  running: boolean
  run: Run
}

export function FileTable({ snap, running, run }: Props) {
  const candidates = snap.candidates
  const checkedIds = candidates.filter(c => c.checked).map(c => c.id)
  const removedIds = candidates.filter(c => !c.checked).map(c => c.id)

  return (
    <section className="card panel">
      <h2 className="panel-title">文件列表</h2>
      {candidates.length === 0 ? (
        <p className="empty">还没有素材。使用上方按钮选择文件或文件夹开始；移除列表不会删除磁盘上的原文件。</p>
      ) : (
        <>
          <div className="row" style={{ marginBottom: '.5rem' }}>
            <span className="hint" style={{ marginTop: 0 }}>
              已勾选 {snap.checkedCount} 个，共 {formatBytes(snap.checkedSize)}
            </span>
            <span style={{ flex: 1 }} />
            <button className="btn" disabled={running || removedIds.length === 0} onClick={() => void run(() => api.selectAll(true))}>
              全选
            </button>
            <button className="btn" disabled={running || checkedIds.length === 0} onClick={() => void run(() => api.selectAll(false))}>
              全不选
            </button>
            <button className="btn" disabled={running || removedIds.length === 0} onClick={() => void run(() => api.remove(removedIds))}>
              移除未勾选
            </button>
            <button
              className="btn"
              disabled={running}
              onClick={() => {
                if (window.confirm('清空列表？列表中的源文件不会被删除。')) void run(() => api.clear())
              }}
            >
              清空列表
            </button>
          </div>
          <table className="file-table">
            <thead>
              <tr>
                <th style={{ width: '2rem' }}></th>
                <th>文件名</th>
                <th>类型</th>
                <th>来源目录</th>
                <th style={{ textAlign: 'right' }}>大小</th>
                <th style={{ width: '3rem' }}></th>
              </tr>
            </thead>
            <tbody>
              {candidates.map(c => (
                <tr key={c.id}>
                  <td>
                    <input
                      type="checkbox"
                      checked={c.checked}
                      disabled={running}
                      onChange={e => void run(() => api.setChecked([c.id], e.target.checked))}
                      aria-label={`勾选 ${c.name}`}
                    />
                  </td>
                  <td>
                    <div className="file-name">{c.name}</div>
                    <div className="file-dir" title={c.path}>
                      {c.path}
                    </div>
                  </td>
                  <td>
                    <span className="badge">{kindLabel(c.kind)}</span>
                  </td>
                  <td>
                    <span className="file-dir">{c.dir}</span>
                  </td>
                  <td style={{ textAlign: 'right' }}>{formatBytes(c.size)}</td>
                  <td>
                    <button
                      className="btn btn-ghost"
                      disabled={running}
                      onClick={() => void run(() => api.remove([c.id]))}
                      aria-label={`移除 ${c.name}`}
                    >
                      移除
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </>
      )}
    </section>
  )
}
