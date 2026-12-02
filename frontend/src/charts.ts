// Простой canvas-график временных рядов (без зависимостей).

export interface Series {
  values: number[]
  color: string
}

export function drawChart(canvas: HTMLCanvasElement, series: Series[], maxHint?: number): void {
  const dpr = window.devicePixelRatio || 1
  const w = canvas.clientWidth
  const h = canvas.clientHeight
  if (w === 0 || h === 0) return
  canvas.width = Math.round(w * dpr)
  canvas.height = Math.round(h * dpr)

  const ctx = canvas.getContext('2d')
  if (!ctx) return
  ctx.scale(dpr, dpr)
  ctx.clearRect(0, 0, w, h)

  // Сетка
  ctx.strokeStyle = getComputedStyle(canvas).getPropertyValue('--border')
  ctx.lineWidth = 1
  for (let i = 1; i <= 3; i++) {
    const y = (h / 4) * i
    ctx.beginPath()
    ctx.moveTo(0, y)
    ctx.lineTo(w, y)
    ctx.stroke()
  }

  const all = series.flatMap((s) => s.values)
  if (all.length < 2) return
  const max = Math.max(maxHint ?? 0, ...all, 1e-9)

  for (const s of series) {
    if (s.values.length < 2) continue
    const n = s.values.length
    const px = (i: number) => (i / (n - 1)) * w
    const py = (v: number) => h - (v / max) * (h - 4) - 2

    // Заливка
    const grad = ctx.createLinearGradient(0, 0, 0, h)
    grad.addColorStop(0, s.color + '55')
    grad.addColorStop(1, s.color + '00')
    ctx.beginPath()
    ctx.moveTo(px(0), h)
    s.values.forEach((v, i) => ctx.lineTo(px(i), py(v)))
    ctx.lineTo(px(n - 1), h)
    ctx.closePath()
    ctx.fillStyle = grad
    ctx.fill()

    // Линия
    ctx.beginPath()
    s.values.forEach((v, i) => {
      if (i === 0) ctx.moveTo(px(i), py(v))
      else ctx.lineTo(px(i), py(v))
    })
    ctx.strokeStyle = s.color
    ctx.lineWidth = 1.8
    ctx.stroke()
  }
}
