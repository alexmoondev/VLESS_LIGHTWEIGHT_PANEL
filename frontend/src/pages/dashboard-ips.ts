import { api, ApiError } from '../api'
import { i18n } from '../i18n'
import type { IPDashboard } from '../types'
import { esc } from '../util'

const ipPollInterval = 5000
const tr = (key: string) => esc(i18n.t('ipDash.' + key))

export function renderIPDashboard(container: HTMLElement): () => void {
  const regions = new Intl.DisplayNames([i18n.lang], { type: 'region' })
  const geo = new Map<string, Record<string, string>>()
  let data: IPDashboard | undefined
  let selected = ''
  let busy = false
  let alive = true
  let revision = 0
  let message = ''
  let error = false

  function draw(): void {
    const client = data?.clients.find((item) => item.id === selected)
    const view = data?.client_id === selected ? data : undefined
    const rows = view?.rows ?? []
    const countries = geo.get(selected)
    container.innerHTML = `
      <div class="dash-ips-head">
        <h2>${tr('title')}</h2>
        <button type="button" class="btn small" data-geo ${busy || !rows.length ? 'disabled' : ''}>${tr('scan')}</button>
      </div>
      ${data?.clients.length ? `<div class="dash-ips-users" role="group" aria-label="${tr('users')}">
        ${data.clients.map((user) => `
          <button type="button" class="btn small ${user.id === selected ? 'primary' : 'ghost'}"
            data-client="${esc(user.id)}" aria-pressed="${user.id === selected}" ${busy ? 'disabled' : ''}>
            ${esc(user.name)} <span title="${tr('total')}">${user.ip_count}</span>
          </button>`).join('')}
      </div>` : ''}
      ${client ? `<p class="muted dash-ips-count">
        ${tr('total')} <strong>${client.ip_count}</strong> · ${tr('online')} <strong>${client.online_count}</strong>
      </p>` : ''}
      ${view?.groups.length ? `<section class="dash-ips-groups">
        <h3>${tr('groups')}</h3>
        <p class="muted">${tr('groupsHint')}</p>
        ${view.groups.map((group, index) => `
          <button type="button" class="btn ghost small" data-group="${index}" ${busy ? 'disabled' : ''}>
            <code>${esc(group.prefix)}</code> · ${tr('blockGroup')} (${group.addresses.length})
          </button>`).join('')}
      </section>` : ''}
      ${rows.length ? `<div class="dash-ips-scroll"><table>
        <thead><tr><th scope="col">IP</th><th scope="col">${tr('status')}</th>
          <th scope="col">${tr('country')}</th><th scope="col">${tr('actions')}</th></tr></thead>
        <tbody>${rows.map((row) => {
          const code = countries?.[row.address] ?? ''
          const name = /^[A-Z]{2}$/.test(code) ? regions.of(code) : undefined
          return `<tr><td><code>${esc(row.address)}</code></td>
            <td><span class="${row.online ? 'pill ok' : 'muted'}">${tr(row.online ? 'online' : 'seen')}</span></td>
            <td>${name ? esc(name) : '—'}</td><td>
              <button type="button" class="btn ghost small" data-address="${esc(row.address)}" ${busy ? 'disabled' : ''}>
                ${tr('block')}
              </button></td></tr>`
        }).join('')}</tbody>
      </table></div>` : `<p class="muted">${tr(view ? 'empty' : data?.clients.length === 0 ? 'noClients' : 'loading')}</p>`}
      ${countries ? '<a class="muted dash-ips-attribution" href="https://db-ip.com" target="_blank" rel="noopener noreferrer">IP Geolocation by DB-IP</a>' : ''}
      <p class="${error ? 'error' : 'muted'} dash-ips-message" role="status">${esc(message)}</p>`
  }

  async function refresh(): Promise<void> {
    if (busy) return
    const version = ++revision
    try {
      const next = await api.dashboardIPs(selected)
      if (!alive || version !== revision || busy) return
      if (JSON.stringify(data) === JSON.stringify(next)) return
      if (!data) {
        message = ''
        error = false
      }
      selected = next.client_id
      data = next
      draw()
    } catch (err) {
      if (alive && version === revision && !data && !(err instanceof ApiError && err.status === 401)) {
        error = true
        message = i18n.t('ipDash.loadError')
        draw()
      }
    }
  }

  async function operate(task: () => Promise<void>, pendingMessage: string, errorMessage: string): Promise<void> {
    busy = true
    ++revision
    message = pendingMessage
    error = false
    draw()
    try {
      await task()
      message = ''
    } catch (err) {
      error = true
      message = errorMessage || (err instanceof ApiError ? err.message : i18n.t('ipDash.loadError'))
    } finally {
      busy = false
      if (alive) draw()
    }
  }

  container.addEventListener('click', (event) => {
    if (busy || !(event.target instanceof HTMLElement)) return
    const button = event.target.closest('button')
    if (!button) return
    const id = button.dataset.client
    if (id) {
      if (id === selected) return
      selected = id
      message = ''
      draw()
      void refresh()
      return
    }
    if (!selected || data?.client_id !== selected) return
    const group = data.groups[Number(button.dataset.group)]
    if (group) {
      const count = group.addresses.length
      if (confirm(`${group.prefix} · ${count}\n\n${i18n.t('ipDash.confirmGroup')}\n\n${group.addresses.join('\n')}`)) {
        void operate(async () => { data = await api.blockIPGroup(selected, group) }, i18n.t('ipDash.blocking'), '')
      }
    } else if (button.hasAttribute('data-geo')) {
      void operate(async () => {
        const result = await api.scanIPGeo(selected)
        geo.set(selected, result.countries)
      }, i18n.t('ipDash.scanning'), i18n.t('ipDash.geoError'))
    } else if (button.dataset.address) {
      const address = button.dataset.address
      if (confirm(`${address}\n\n${i18n.t('standalone.confirmBlockIP')}`)) {
        void operate(async () => {
          await api.setIPBlocked(address, true)
          data = await api.dashboardIPs(selected)
        }, i18n.t('ipDash.blocking'), '')
      }
    }
  })

  draw()
  void refresh()
  const timer = setInterval(refresh, ipPollInterval)
  return () => {
    alive = false
    clearInterval(timer)
  }
}
