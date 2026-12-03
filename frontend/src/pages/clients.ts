import { api, ApiError } from '../api'
import { i18n } from '../i18n'
import { toastError, toastSuccess } from '../toast'
import type { Client, ClientInput, ClientSnapshot, InboundChoice } from '../types'
import { $, esc, fmtBytes } from '../util'

const tr = (key: string) => esc(i18n.t('standalone.' + key))
const GiB = 1024 ** 3

export function renderClients(container: HTMLElement): () => void {
  container.innerHTML = `
    <header class="page-header standalone-toolbar">
      <h1>${esc(i18n.t('clients.title'))}</h1>
      <button type="button" class="btn primary" data-add disabled>${tr('addClient')}</button>
    </header>
    <p class="muted" data-message role="status">${esc(i18n.t('common.loading'))}</p>
    <div data-clients></div>
    <dialog class="card standalone-dialog"></dialog>`
  const list = $('[data-clients]', container)
  const message = $('[data-message]', container)
  const add = $<HTMLButtonElement>('[data-add]', container)
  const dialog = $<HTMLDialogElement>('dialog', container)
  let clients: Client[] = []
  let blockedIPs: string[] = []
  let descending = true
  let inbounds: InboundChoice[] = []
  let domain = ''
  let disposed = false
  let busy = false
  let ready = false
  let timer: number | undefined

  const initialize = async () => {
    try {
      const [data, config] = await Promise.all([api.clients(), api.inboundSummary()])
      if (disposed) return
      updateInbounds(config)
      clients = data.clients
      blockedIPs = data.blocked_ips
      renderList()
      timer = window.setInterval(refresh, 10000)
    } catch (error) {
      showMessage((error as Error).message, true)
    }
  }

  const refresh = async () => {
    if (disposed || busy || dialog.open || document.hidden || listEditing()) return
    try {
      const [data, config] = await Promise.all([api.clients(), api.inboundSummary()])
      if (disposed || dialog.open || busy || listEditing()) return
      const inboundsChanged = updateInbounds(config)
      if (inboundsChanged || JSON.stringify(data.clients) !== JSON.stringify(clients)
        || JSON.stringify(data.blocked_ips) !== JSON.stringify(blockedIPs)) {
        clients = data.clients
        blockedIPs = data.blocked_ips
        renderList()
      }
    } catch {
      // Existing values remain visible while the next refresh is pending.
    }
  }

  function updateInbounds(config: { domain: string; choices: InboundChoice[] }): boolean {
    const managed = config.choices.filter((inbound) =>
      inbound.protocol === 'external' || inbound.protocol === 'vless' || (inbound.protocol === 'hysteria' && inbound.panelManaged))
    const changed = config.domain !== domain || JSON.stringify(managed) !== JSON.stringify(inbounds)
    inbounds = managed
    domain = config.domain
    ready = inbounds.length > 0
    showMessage(ready ? '' : i18n.t(domain === '' ? 'standalone.domainHint' : 'standalone.noInbounds'))
    return changed
  }

  function listEditing(): boolean {
    return list.contains(document.activeElement) && !document.activeElement?.hasAttribute('data-sort')
  }

  function showMessage(text: string, failed = false, node = message): void {
    node.textContent = text
    node.hidden = text === ''
    node.className = failed ? 'standalone-error' : 'muted'
  }

  function inboundName(key: string): string {
    const inbound = inbounds.find((item) => item.key === key)
    return inbound ? [inbound.node_name, inbound.tag].filter(Boolean).join(' · ') : key
  }

  function renderList(): void {
    add.disabled = !ready || busy
    const sortFocused = list.contains(document.activeElement) && document.activeElement?.hasAttribute('data-sort')
    const sorted = [...clients].sort((a, b) =>
      (descending ? b.traffic - a.traffic : a.traffic - b.traffic) || a.name.localeCompare(b.name, i18n.lang))
    const table = sorted.length ? `
      <div class="card standalone-table">
        <table>
          <thead><tr>
            <th scope="col">${tr('name')}</th>
            <th scope="col" aria-sort="${descending ? 'descending' : 'ascending'}">
              <button class="btn ghost small" type="button" data-sort>${tr('traffic')} ${descending ? '↓' : '↑'}</button>
            </th>
            <th scope="col">${tr('onlineIPs')}</th>
            <th scope="col">${esc(i18n.t('ipDash.total'))}</th>
            <th scope="col">${tr('ipLimit')}</th><th scope="col">${tr('hwidLimit')}</th><th scope="col">${tr('expires')}</th>
            <th scope="col">${tr('bindings')}</th><th scope="col">${tr('subscription')}</th>
          </tr></thead>
          <tbody>${sorted.map(renderClient).join('')}</tbody>
        </table>
      </div>` : ready ? `<p class="muted">${tr('noClients')}</p>` : ''
    list.innerHTML = table + (blockedIPs.length ? `
      <section class="card blocked-ips">
        <h2>${tr('blockedIPs')}</h2>
        ${blockedIPs.map((ip) => renderIP(ip, false)).join('')}
      </section>` : '')
    if (sortFocused) list.querySelector<HTMLButtonElement>('[data-sort]')?.focus()
  }

  function renderIP(ip: string, block: boolean): string {
    return `<div class="client-ip">
      <code>${esc(ip)}</code>
      <button class="btn ghost small" type="button" data-ip="${esc(ip)}" data-block="${block}"
        aria-label="${tr(block ? 'blockIP' : 'unblockIP')} ${esc(ip)}"
        ${busy ? 'disabled' : ''}>${tr(block ? 'blockIP' : 'unblockIP')}</button>
    </div>`
  }

  function renderClient(client: Client): string {
    return `
      <tr data-id="${esc(client.id)}">
        <td><strong>${esc(client.name)}</strong><div><span class="pill ${client.status === 'active' ? 'ok' : 'err'}">${tr(client.status)}</span></div></td>
        <td>${esc(fmtBytes(client.traffic))} / ${client.traffic_limit ? esc(fmtBytes(client.traffic_limit)) : '∞'}
          ${client.reset_at ? `<div class="muted small">${tr('resetAt')} ${dateLabel(client.reset_at)}</div>` : ''}
        </td>
        <td>${client.online_ips.length}</td>
        <td>${client.ip_count}</td>
        <td>${client.ip_limit || '∞'}</td>
        <td>${client.hwid_limit ? client.device_count + ' / ' + client.hwid_limit : '∞'}</td>
        <td>${dateLabel(client.expires_at)}</td>
        <td>${client.inbounds.map((tag) => `<code>${esc(inboundName(tag))}</code>`).join('<br>')}</td>
        <td><div class="standalone-actions">
          <button class="btn small" type="button" data-action="copy">${tr('copy')}</button>
          <a class="btn ghost small" href="${esc(subscriptionURL(client))}" target="_blank" rel="noopener noreferrer">${esc(i18n.t('custom.openSubscription'))}</a>
          <button class="btn ghost small" type="button" data-action="edit">${tr('edit')}</button>
        </div></td>
      </tr>`
  }

  function dateLabel(value: string | null): string {
    return value ? esc(new Date(value).toLocaleString(i18n.lang, { dateStyle: 'short', timeStyle: 'short' })) : '—'
  }

  function openClient(client?: Client): void {
    dialog.innerHTML = `
      <form>
        <h2>${tr(client ? 'editClient' : 'addClient')}</h2>
        <div class="standalone-fields">
          <label class="field"><span>${tr('name')}</span><input name="name" required maxlength="128" autofocus value="${esc(client?.name ?? '')}"></label>
          <label class="field"><span>${esc(i18n.t('custom.clientTitle'))}</span><input name="subscription_title" maxlength="80" value="${esc(client?.subscription_title ?? '')}"></label>
          <label class="field"><span>${tr('expires')}</span><input name="expires" type="datetime-local" value="${localDate(client?.expires_at)}"></label>
          ${numberField('trafficLimit', client ? client.traffic_limit / GiB : 0, 'any')}
          ${numberField('ipLimit', client?.ip_limit ?? 0)}
          ${numberField('hwidLimit', client?.hwid_limit ?? 0, '1', '1000')}
          ${numberField('resetDays', client?.reset_days ?? 0, '1', '3650')}
        </div>
        <p class="muted small">${tr('limitsHint')}</p>
        <fieldset class="standalone-bindings"><legend>${tr('bindings')}</legend>
          ${inbounds.map((inbound) => `<label>
            <input type="checkbox" name="inbounds" value="${esc(inbound.key)}"
              ${(client ? client.inbounds.includes(inbound.key) : inbounds.length === 1) ? 'checked' : ''}>
            <span>${esc(inboundName(inbound.key))} · ${inbound.protocol === 'external' ? esc(i18n.t('custom.externalLabel')) : inbound.port}</span>
          </label>`).join('')}
        </fieldset>
        <div class="standalone-toolbar">
          <div class="standalone-actions">
            <button class="btn primary" type="submit">${tr('save')}</button>
            <button class="btn ghost" type="button" data-dialog="close">${tr('cancel')}</button>
          </div>
          <p data-dialog-message role="status" hidden></p>
        </div>
        ${client ? `<div class="standalone-actions">
          <button class="btn ghost" type="button" data-dialog="traffic">${tr('resetTraffic')}</button>
          ${client.hwid_limit > 0 ? `<button class="btn ghost" type="button" data-dialog="devices">${tr('resetDevices')}</button>` : ''}
          <button class="btn ghost standalone-error" type="button" data-dialog="delete">${tr('delete')}</button>
        </div>` : ''}
      </form>`
    const form = $<HTMLFormElement>('form', dialog)
    const status = $('[data-dialog-message]', dialog)
    form.addEventListener('submit', (event) => {
      event.preventDefault()
      const data = new FormData(form)
      const expires = String(data.get('expires') ?? '')
      const limit = Math.round(Number(data.get('trafficLimit')) * GiB)
      if (!Number.isSafeInteger(limit)) {
        const input = $<HTMLInputElement>('[name=trafficLimit]', form)
        input.setCustomValidity(i18n.t('standalone.trafficLimit'))
        input.reportValidity()
        return
      }
      const input: ClientInput = {
        name: String(data.get('name') ?? ''),
        subscription_title: String(data.get('subscription_title') ?? ''),
        expires_at: expires ? new Date(expires).toISOString() : null,
        traffic_limit: limit,
        ip_limit: Number(data.get('ipLimit')),
        hwid_limit: Number(data.get('hwidLimit')),
        reset_days: Number(data.get('resetDays')),
        inbounds: data.getAll('inbounds').map(String),
      }
      void update(() => api.saveClient(input, client?.id), 'saved', status)
    })
    const trafficLimit = $<HTMLInputElement>('[name=trafficLimit]', form)
    trafficLimit.addEventListener('input', () => trafficLimit.setCustomValidity(''))
    for (const button of dialog.querySelectorAll<HTMLButtonElement>('[data-dialog]')) {
      button.addEventListener('click', () => {
        const action = button.dataset.dialog
        if (action === 'close') dialog.close()
        if (action === 'delete' && client && confirm(i18n.t('standalone.confirmDelete'))) {
          void update(() => api.removeClient(client.id), 'deleted', status)
        }
        if ((action === 'traffic' || action === 'devices') && client
          && confirm(i18n.t(action === 'traffic' ? 'standalone.confirmTraffic' : 'standalone.confirmDevices'))) {
          void update(() => api.resetClient(client.id, action), 'saved', status)
        }
      })
    }
    dialog.showModal()
  }

  async function update(
    operation: () => Promise<ClientSnapshot>, result: string, status: HTMLElement,
  ): Promise<void> {
    if (busy) return
    busy = true
    add.disabled = true
    const buttons = Array.from(dialog.querySelectorAll<HTMLButtonElement>('button'))
    buttons.forEach((button) => { button.disabled = true })
    try {
      const data = await operation()
      clients = data.clients
      blockedIPs = data.blocked_ips
      if (disposed) return
      dialog.close()
      showMessage(i18n.t('standalone.' + result))
      toastSuccess(i18n.t('standalone.' + result))
    } catch (error) {
      const message = error instanceof ApiError && error.status === 409
        ? i18n.t('standalone.clientNameTaken') : (error as Error).message
      showMessage(message, true, status)
      toastError(message)
    } finally {
      busy = false
      buttons.forEach((button) => { button.disabled = false })
      if (!disposed) renderList()
    }
  }

  function subscriptionURL(client: Client): string {
    const sameHTTPSHost = location.protocol === 'https:' && location.hostname === domain
    const origin = !domain || sameHTTPSHost ? location.origin : 'https://' + domain
    return new URL(client.subscription, origin).href
  }

  async function copySubscription(client: Client): Promise<void> {
    const link = subscriptionURL(client)
    try {
      await navigator.clipboard.writeText(link)
      showMessage(i18n.t('standalone.copied'))
      toastSuccess(i18n.t('standalone.copied'))
    } catch {
      dialog.innerHTML = `<form method="dialog">
        <label class="field"><span>${tr('copyManual')}</span><input readonly value="${esc(link)}"></label>
        <button class="btn" type="submit">${tr('cancel')}</button>
      </form>`
      dialog.showModal()
      $<HTMLInputElement>('input', dialog).select()
    }
  }

  add.addEventListener('click', () => openClient())
  dialog.addEventListener('cancel', (event) => { if (busy) event.preventDefault() })
  list.addEventListener('click', (event) => {
    if (!(event.target instanceof HTMLElement) || busy) return
    if (event.target.closest('[data-sort]')) {
      descending = !descending
      renderList()
      return
    }
    const ipButton = event.target.closest<HTMLButtonElement>('[data-ip]')
    if (ipButton?.dataset.ip) {
      const ip = ipButton.dataset.ip
      const block = ipButton.dataset.block === 'true'
      if (confirm(ip + '\n' + i18n.t(block ? 'standalone.confirmBlockIP' : 'standalone.confirmUnblockIP'))) {
        void update(() => api.setIPBlocked(ip, block), 'saved', message)
      }
      return
    }
    const button = event.target.closest<HTMLButtonElement>('[data-action]')
    const id = button?.closest<HTMLTableRowElement>('tr')?.dataset.id
    const client = clients.find((item) => item.id === id)
    if (!client) return
    if (button?.dataset.action === 'edit') openClient(client)
    if (button?.dataset.action === 'copy') void copySubscription(client)
  })
  void initialize()

  return () => {
    disposed = true
    window.clearInterval(timer)
  }
}

export function numberField(name: string, value: number, step = '1', max = '2147483647'): string {
  return `<label class="field"><span>${tr(name)}</span>
    <input name="${name}" type="number" min="0" max="${max}" step="${step}" value="${value}" required>
  </label>`
}

export function localDate(value?: string | null): string {
  if (!value) return ''
  const date = new Date(value)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}
