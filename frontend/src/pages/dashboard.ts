import { api, ApiError } from '../api'
import { drawChart } from '../charts'
import { icons } from '../icons'
import { i18n } from '../i18n'
import type { StatsSnapshot } from '../types'
import { $, esc, fmtBytes, fmtPct, fmtRate } from '../util'
import { renderIPDashboard } from './dashboard-ips'

const POLL_MS = 2000
const COLOR = {
  cpu: '#ff7d2e',
  mem: '#ffa426',
  swap: '#ff5c6c',
  rx: '#ff7d2e',
  tx: '#ffd166',
}

export function renderDashboard(container: HTMLElement): () => void {
  container.innerHTML = `
    <header class="page-header">
      <div>
        <h1>${esc(i18n.t('dash.title'))}</h1>
        <p class="muted">${esc(i18n.t('dash.subtitle'))}</p>
      </div>
      <span class="pill live" id="dash-host">…</span>
    </header>

    <section class="card dash-ips" id="dash-ips"></section>

    <div class="stat-grid">
      <section class="card stat-card" id="card-cpu">
        <div class="stat-head">
          <span class="stat-icon cpu">${icons.cpu(18)}</span>
          <h2>${esc(i18n.t('dash.cpu'))}</h2>
          <span class="stat-value" id="cpu-val">—</span>
        </div>
        <div class="progress"><div class="progress-fill" id="cpu-bar"></div></div>
        <canvas class="stat-chart" id="cpu-chart"></canvas>
        <div class="stat-sub muted" id="cpu-sub"></div>
      </section>

      <section class="card stat-card" id="card-mem">
        <div class="stat-head">
          <span class="stat-icon mem">${icons.memory(18)}</span>
          <h2>${esc(i18n.t('dash.memory'))}</h2>
          <span class="stat-value" id="mem-val">—</span>
        </div>
        <div class="progress"><div class="progress-fill" id="mem-bar"></div></div>
        <canvas class="stat-chart" id="mem-chart"></canvas>
        <div class="stat-sub muted" id="mem-sub"></div>
      </section>

      <section class="card stat-card" id="card-swap">
        <div class="stat-head">
          <span class="stat-icon swap">${icons.swap(18)}</span>
          <h2>${esc(i18n.t('dash.swap'))}</h2>
          <span class="stat-value" id="swap-val">—</span>
        </div>
        <div class="progress"><div class="progress-fill" id="swap-bar"></div></div>
        <canvas class="stat-chart" id="swap-chart"></canvas>
        <div class="stat-sub muted" id="swap-sub"></div>
      </section>

      <section class="card stat-card" id="card-net">
        <div class="stat-head">
          <span class="stat-icon net">${icons.network(18)}</span>
          <h2>${esc(i18n.t('dash.network'))}</h2>
          <span class="net-rates">
            <span title="${esc(i18n.t('dash.rx'))}">↓ <b id="rx-val">—</b></span>
            <span title="${esc(i18n.t('dash.tx'))}">↑ <b id="tx-val">—</b></span>
          </span>
        </div>
        <canvas class="stat-chart tall" id="net-chart"></canvas>
        <div class="stat-sub muted" id="net-sub"></div>
      </section>
    </div>`

  const cpuChart = $('#cpu-chart', container) as HTMLCanvasElement
  const memChart = $('#mem-chart', container) as HTMLCanvasElement
  const swapChart = $('#swap-chart', container) as HTMLCanvasElement
  const netChart = $('#net-chart', container) as HTMLCanvasElement
  const stopIPDashboard = renderIPDashboard($('#dash-ips', container))

  let alive = true

  const update = async () => {
    let snap: StatsSnapshot
    try {
      snap = await api.stats()
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) return // роутер сам уводит на логин
      return
    }
    if (!alive) return

    const c = snap.current
    $('#dash-host', container).textContent = `${snap.hostname} · ${esc(snap.os_name)}`

    // CPU
    $('#cpu-val', container).textContent = fmtPct(c.cpu)
    setBar('cpu-bar', c.cpu)
    $('#cpu-sub', container).textContent = `${snap.cpu_model || '—'} · ${esc(i18n.t('dash.cores'))}: ${snap.cpu_cores}`

    // RAM
    $('#mem-val', container).textContent = fmtPct(c.mem_percent)
    setBar('mem-bar', c.mem_percent)
    $('#mem-sub', container).textContent = `${esc(i18n.t('dash.used'))} ${fmtBytes(c.mem_used)} / ${esc(i18n.t('dash.total'))} ${fmtBytes(c.mem_total)}`

    // Swap
    $('#swap-val', container).textContent = fmtPct(c.swap_percent)
    setBar('swap-bar', c.swap_percent)
    $('#swap-sub', container).textContent = `${esc(i18n.t('dash.used'))} ${fmtBytes(c.swap_used)} / ${esc(i18n.t('dash.total'))} ${fmtBytes(c.swap_total)}`

    // Network
    $('#rx-val', container).textContent = fmtRate(c.rx_rate)
    $('#tx-val', container).textContent = fmtRate(c.tx_rate)
    $('#net-sub', container).textContent = `${esc(i18n.t('dash.rxTotal'))} ${fmtBytes(snap.total_rx)} · ${esc(i18n.t('dash.txTotal'))} ${fmtBytes(snap.total_tx)}`

    const hist = snap.history
    drawChart(cpuChart, [{ values: hist.map((p) => p.cpu), color: COLOR.cpu }], 100)
    drawChart(memChart, [{ values: hist.map((p) => p.mem_percent), color: COLOR.mem }], 100)
    drawChart(swapChart, [{ values: hist.map((p) => p.swap_percent), color: COLOR.swap }], 100)
    drawChart(
      netChart,
      [
        { values: hist.map((p) => p.rx_rate), color: COLOR.rx },
        { values: hist.map((p) => p.tx_rate), color: COLOR.tx },
      ],
    )
  }

  const timer = setInterval(update, POLL_MS)
  void update()

  return () => {
    alive = false
    clearInterval(timer)
    stopIPDashboard()
  }
}

function setBar(id: string, percent: number): void {
  const bar = document.getElementById(id)
  if (!bar) return
  bar.style.width = `${Math.min(100, Math.max(0, percent))}%`
  bar.classList.toggle('warn', percent >= 60 && percent < 85)
  bar.classList.toggle('crit', percent >= 85)
}
