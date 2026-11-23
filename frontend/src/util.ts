// Экранирование HTML для строк из внешних источников.
export function esc(s: string): string {
  return s
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;')
}

export function $<T extends HTMLElement = HTMLElement>(sel: string, root: ParentNode = document): T {
  const el = root.querySelector<T>(sel)
  if (!el) throw new Error(`element not found: ${sel}`)
  return el
}

export function fmtBytes(n: number, digits = 1): string {
  if (!Number.isFinite(n) || n < 0) return '—'
  if (n < 1024) return `${n} B`
  const units = ['KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  let v = n
  let i = -1
  do {
    v /= 1024
    i++
  } while (v >= 1024 && i < units.length - 1)
  return `${v.toFixed(digits)} ${units[i]}`
}

export function fmtRate(n: number): string {
  return `${fmtBytes(n)}/s`
}

export function fmtPct(n: number): string {
  return `${n.toFixed(1)}%`
}
