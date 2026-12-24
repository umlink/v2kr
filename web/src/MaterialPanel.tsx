import { useEffect, useRef, useState } from 'react'
import { api } from './api'
import type { Snapshot } from './types'
import { describeOutcome, type Outcome } from './describe'

type Run = (action: () => Promise<unknown>, onDone?: () => void) => Promise<void>

type Props = {
  snap: Snapshot
  running: boolean
  run: Run
  onNotice: (n: string | null) => void
}

export function MaterialPanel({ snap, running, run, onNotice }: Props) {
  const pick = (action: () => Promise<{ result: Outcome }>) => {
    void run(async () => {
      const { result } = await action()
      onNotice(describeOutcome(result))
    })
  }
  return (
    <>
      <section className="card panel">
        <h2 className="panel-title">1 · 选择素材</h2>
        <div className="row">
          <button className="btn" disabled={running || snap.dialogBusy} onClick={() => pick(() => api.selectFiles())}>
            选择文件…
          </button>
          <button
            className="btn"
            disabled={running || snap.dialogBusy}
            onClick={() => pick(() => api.selectMaterialFolder())}
          >
            选择文件夹…
          </button>
        </div>
        <p className="hint">
          可多次选择，跨目录追加；文件夹仅扫描当前层，不含子目录。若浏览器拖入的文件无法取得位置，请使用上面的选择器。
        </p>
      </section>

      <OutputPanel snap={snap} running={running} run={run} onNotice={onNotice} />

      <section className="card panel">
        <h2 className="panel-title">3 · 压缩质量</h2>
        <QualityRow snap={snap} running={running} run={run} />
        <p className="hint">
          数值越低体积越小，越高越保留细节（1–100 的整数，不是压缩百分比）；PNG 为无损压缩，质量不影响结果。
        </p>
      </section>
    </>
  )
}

function OutputPanel({
  snap,
  running,
  run,
  onNotice,
}: {
  snap: Snapshot
  running: boolean
  run: Run
  onNotice: (n: string | null) => void
}) {
  const pick = (action: () => Promise<{ result: Outcome }>) => {
    void run(async () => {
      const { result } = await action()
      onNotice(describeOutcome(result))
    })
  }
  return (
    <section className="card panel">
      <h2 className="panel-title">2 · 输出目录</h2>
      <div className="row">
        <span className="output-path">
          {snap.outputDir || '（尚未确定：素材来自多个目录，请选择一个统一的输出目录）'}
        </span>
        <button
          className="btn"
          disabled={running || snap.dialogBusy}
          onClick={() => pick(() => api.pickOutputFolder())}
        >
          更改…
        </button>
      </div>
      <p className="hint">
        {!snap.outputExplicit
          ? '当前为默认位置：单一来源目录下的 v2kr 子目录，可随时更改。'
          : '使用你手动选择的目录；压缩结果不会覆盖原件和已有输出。'}
        {running ? '' : !snap.outputDir ? ' 开始压缩前必须先选择输出目录。' : ''}
      </p>
    </section>
  )
}

function QualityRow({ snap, running, run }: { snap: Snapshot; running: boolean; run: Run }) {
  const [value, setValue] = useState(String(snap.quality))
  const [invalid, setInvalid] = useState(false)
  const timer = useRef<number | null>(null)

  // Follow server-side quality changes (e.g. a rejected value keeps the old one).
  useEffect(() => {
    setValue(String(snap.quality))
    setInvalid(false)
  }, [snap.quality])

  const send = (raw: string, preset: string, immediate: boolean) => {
    const n = Number(raw)
    if (!Number.isInteger(n) || n < 1 || n > 100) {
      setInvalid(true)
      return
    }
    setInvalid(false)
    const doSend = () => void run(() => api.setQuality(n, preset))
    if (immediate) {
      doSend()
      return
    }
    if (timer.current !== null) window.clearTimeout(timer.current)
    timer.current = window.setTimeout(doSend, 250)
  }

  const numeric = Number.isFinite(Number(value)) && value !== '' ? Number(value) : 80

  return (
    <div className="quality-row">
      <input
        type="range"
        min={1}
        max={100}
        value={Math.min(100, Math.max(1, numeric))}
        disabled={running}
        onChange={e => {
          setValue(e.target.value)
          send(e.target.value, snap.preset, false)
        }}
        aria-label="质量滑块"
      />
      <input
        type="number"
        min={1}
        max={100}
        step={1}
        value={value}
        disabled={running}
        onChange={e => setValue(e.target.value)}
        onBlur={e => send(e.target.value, snap.preset, true)}
        onKeyDown={e => {
          if (e.key === 'Enter') send((e.target as HTMLInputElement).value, snap.preset, true)
        }}
        aria-label="质量数值"
        style={invalid ? { borderColor: 'var(--destructive)' } : undefined}
      />
      <label htmlFor="preset">视频预设</label>
      <select id="preset" value={snap.preset} disabled={running} onChange={e => send(value, e.target.value, true)}>
        {['fast', 'medium', 'slow', 'veryslow'].map(p => (
          <option key={p} value={p}>
            {p}
          </option>
        ))}
      </select>
      {invalid && <span className="hint" style={{ color: 'var(--destructive)' }}>质量必须是 1–100 的整数</span>}
    </div>
  )
}
