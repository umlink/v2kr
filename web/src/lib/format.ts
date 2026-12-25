// Byte and label formatting shared by the list, the results, and the stats.

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—'
  if (bytes < 1024) return `${bytes} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes
  let unit = 'B'
  for (const next of units) {
    if (value < 1024) break
    value /= 1024
    unit = next
  }
  return `${value >= 100 ? Math.round(value) : value.toFixed(1)} ${unit}`
}

export const kindLabels: Record<string, string> = {
  jpeg: 'JPEG',
  png: 'PNG',
  webp: 'WebP',
  video: '视频',
}

export function kindLabel(kind: string): string {
  return kindLabels[kind] ?? '不支持'
}

export const statusLabels: Record<string, string> = {
  pending: '待处理',
  running: '处理中',
  compressed: '成功',
  skipped: '跳过',
  failed: '失败',
  canceled: '未完成',
}
