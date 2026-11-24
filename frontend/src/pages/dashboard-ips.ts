import { api, ApiError } from '../api'
import { i18n } from '../i18n'
import type { IPDashboard } from '../types'
import { esc } from '../util'

const ipPollInterval = 5000
const tr = (key: string) => esc(i18n.t('ipDash.' + key))

export function renderIPDashboard(container: HTMLElement): () => void {
  const regions = new Intl.DisplayNames([i18n.lang], { type: 'region' })
  const geo = new Map<string, Record<string, string>>()
  const scannedRows = new Map<string, string>()
  const filters = new Set<string>()
  const countryName = (code: string) => regions.of(code) ?? code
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
    const visible = filters.size ? rows.filter(row => filters.has(countries?.[row.address] ?? '')) : rows
    const blocked = data?.blocked_countries ?? []
    const disabled = busy ? 'disabled' : ''
    const choices = (data?.country_codes ?? []).filter(code => !filters.has(code))
      .sort((a, b) => countryName(a).localeCompare(countryName(b), i18n.lang))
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
      ${data ? `<section class="dash-country">
        <h3>${tr('filter')}</h3>
        <div class="dash-country-controls">
          <select data-country aria-label="${tr('choose')}" ${disabled}>
            <option value="">${tr('choose')}</option>
            ${choices.map(code => `<option value="${code}">${esc(countryName(code))}</option>`).join('')}
          </select>
          ${['IR', 'UA'].filter(code => !filters.has(code)).map(code =>
            `<button type="button" class="btn small ghost" data-add="${code}" ${disabled}>+ ${esc(countryName(code))}</button>`).join('')}
          ${Array.from(filters, code => `<button type="button" class="btn small primary" data-remove="${code}"
            aria-label="${tr('removeFilter')} · ${esc(countryName(code))}" ${disabled}>${esc(countryName(code))} ×</button>`).join('')}
        </div>
        <div class="dash-country-controls">
          ${Array.from(filters).some(code => !blocked.includes(code)) ? `<button type="button" class="btn small" data-block-countries ${disabled}>${tr('blockCountries')}</button>` : ''}
          <span class="muted">${tr('blockedCountries')} · ${blocked.length || tr('none')}</span>
          ${blocked.map(code => `<button type="button" class="btn ghost small" data-unblock="${code}" ${disabled}
            aria-label="${tr('unblock')} · ${esc(countryName(code))}">${esc(countryName(code))} ×</button>`).join('')}
        </div>
      </section>` : ''}
      ${!filters.size && view?.groups.length ? `<section class="dash-ips-groups">
        <h3>${tr('groups')}</h3>
        <p class="muted">${tr('groupsHint')}</p>
        ${view.groups.map((group, index) => `
          <button type="button" class="btn ghost small" data-group="${index}" ${busy ? 'disabled' : ''}>
            <code>${esc(group.prefix)}</code> · ${tr('blockGroup')} (${group.addresses.length})
          </button>`).join('')}
      </section>` : ''}
      ${visible.length ? `<div class="dash-ips-scroll"><table>
        <thead><tr><th scope="col">IP</th><th scope="col">${tr('status')}</th>
          <th scope="col">${tr('country')}</th><th scope="col">${tr('actions')}</th></tr></thead>
        <tbody>${visible.map((row) => {
          const code = countries?.[row.address] ?? ''
          const name = /^[A-Z]{2}$/.test(code) ? regions.of(code) : undefined
          return `<tr><td><code>${esc(row.address)}</code></td>
            <td><span class="${row.online ? 'pill ok' : 'muted'}">${tr(row.online ? 'online' : 'seen')}</span></td>
            <td>${name ? esc(name) : '—'}</td><td>
              <button type="button" class="btn ghost small" data-address="${esc(row.address)}" ${busy ? 'disabled' : ''}>
                ${tr('block')}
              </button></td></tr>`
        }).join('')}</tbody>
      </table></div>` : `<p class="muted">${tr(rows.length && filters.size ? countries ? 'noMatches' : 'needGeo' : view ? 'empty' : data?.clients.length === 0 ? 'noClients' : 'loading')}</p>`}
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
      if (filters.size) scanIfNeeded()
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

  function scanIfNeeded(force = false): void {
    if (data?.client_id !== selected || !data.rows.length) return
    const key = JSON.stringify(data.rows.map(row => row.address).sort())
    if (!force && scannedRows.get(selected) === key) return
    scannedRows.set(selected, key)
    void operate(async () => {
      const result = await api.scanIPGeo(selected)
      geo.set(selected, result.countries)
    }, i18n.t('ipDash.scanning'), i18n.t('ipDash.geoError'))
  }

  function addFilter(code: string): void {
    filters.add(code)
    draw()
    scanIfNeeded()
  }

  container.addEventListener('change', event => {
    if (!busy && event.target instanceof HTMLSelectElement && event.target.matches('[data-country]') && event.target.value) {
      addFilter(event.target.value)
    }
  })

  container.addEventListener('click', (event) => {
    if (busy || !(event.target instanceof HTMLElement)) return
    const button = event.target.closest('button')
    if (!button) return
    if (button.dataset.add) return addFilter(button.dataset.add)
    if (button.dataset.remove) {
      filters.delete(button.dataset.remove)
      draw()
      return
    }
    if (button.hasAttribute('data-block-countries') || button.dataset.unblock) {
      if (!data) return
      const block = !button.dataset.unblock
      const codes = button.dataset.unblock ? [button.dataset.unblock] : [...filters].filter(code => !data!.blocked_countries.includes(code))
      if (codes.length && confirm(i18n.t(block ? 'ipDash.confirmBlockCountries' : 'ipDash.confirmUnblock') + '\n\n' + codes.map(countryName).join(', '))) {
        void operate(async () => {
          data = await api.setCountriesBlocked(selected, codes, block)
          selected = data.client_id
        }, i18n.t('ipDash.applying'), '')
      }
      return
    }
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
      scanIfNeeded(true)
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
