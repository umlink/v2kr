// Human-readable summary for dialog outcomes (additions, skips, reasons).

export type Outcome = {
  added: number
  duplicates: number
  unsupported: number
  subdirs?: number
  dir?: string
  emptyReason?: string
  errorMessage?: string
}

export function describeOutcome(result: Outcome): string | null {
  if (result.errorMessage) return result.errorMessage
  if (result.emptyReason) return result.emptyReason
  const parts: string[] = []
  if (result.added > 0) parts.push(`已添加 ${result.added} 个文件`)
  if (result.duplicates > 0) parts.push(`跳过重复 ${result.duplicates} 个`)
  if (result.unsupported > 0) parts.push(`忽略不支持的格式 ${result.unsupported} 个`)
  if (result.subdirs) parts.push(`未扫描子目录 ${result.subdirs} 个`)
  if (result.dir) parts.push(`输出目录已设为 ${result.dir}`)
  return parts.length > 0 ? parts.join('；') : null
}
