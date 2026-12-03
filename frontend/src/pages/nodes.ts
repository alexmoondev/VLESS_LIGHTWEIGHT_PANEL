import { api } from '../api'
import { i18n } from '../i18n'
import { icons } from '../icons'
import type { NodeInfo } from '../types'
import { $, esc } from '../util'

const tr = (key: string) => esc(i18n.t('nodes.' + key))

export function renderNodes(container: HTMLElement): () => void {
  container.innerHTML = `
    <header class="page-header">
      <h1>${tr('title')}</h1>
      <button class="btn primary" type="button" data-add>${tr('add')}</button>
    </header>
    <p role="status" class="standalone-error" data-status hidden></p>
    <div id="nodes-list" class="card-list">
      <div class="muted pad">${esc(i18n.t('common.loading'))}</div>
    </div>
    <dialog class="card standalone-dialog" data-add-dialog>
      <form>
        <h2>${tr('add')}</h2>
        <label class="field"><span>${tr('name')}</span><input name="name" maxlength="128" required></label>
        <label class="field"><span>${tr('origin')}</span><input type="url" name="origin" placeholder="https://node.example.com:3074" required></label>
        <label class="field"><span>${tr('token')}</span><input type="password" name="token" autocomplete="off" pattern="[0-9A-Fa-f]{64}" required></label>
        <div class="standalone-actions">
          <button class="btn primary" type="submit">${tr('add')}</button>
          <button class="btn ghost" type="button" data-close>${esc(i18n.t('standalone.cancel'))}</button>
        </div>
        <p role="status" class="standalone-error" data-form-status hidden></p>
      </form>
    </dialog>
    <dialog class="card standalone-dialog" data-port-dialog>
      <form>
        <h2>${tr('apiPort')}</h2>
        <label class="field"><span>${tr('apiPort')}</span>
          <input name="port" type="number" min="1" max="65535" step="1" required>
        </label>
        <p class="muted small">${tr('portHint')}</p>
        <div class="standalone-actions">
          <button class="btn primary" type="submit">${esc(i18n.t('standalone.save'))}</button>
          <button class="btn ghost" type="button" data-port-close>${esc(i18n.t('standalone.cancel'))}</button>
        </div>
        <p role="status" class="standalone-error" data-port-status hidden></p>
      </form>
    </dialog>`

  const list = $('#nodes-list', container)
  const dialog = $<HTMLDialogElement>('[data-add-dialog]', container)
  const portDialog = $<HTMLDialogElement>('[data-port-dialog]', container)
  const portForm = $<HTMLFormElement>('form', portDialog)
  const portInput = $<HTMLInputElement>('[name=port]', portForm)
  const portStatus = $('[data-port-status]', portForm)
  const portSubmit = $<HTMLButtonElement>('[type=submit]', portForm)
  const form = $<HTMLFormElement>('form', dialog)
  const pageStatus = $('[data-status]', container)
  const formStatus = $('[data-form-status]', dialog)
  let disposed = false
  let busy = false
  let sequence = 0
  let rendered = ''
  let nodeToChange = ''

  function showError(element: HTMLElement, error?: Error): void {
    element.textContent = error?.message ?? ''
    element.hidden = !error
  }

  function showNodes(nodes: NodeInfo[]): void {
    const next = nodes.map(renderNode).join('')
    if (next !== rendered) {
      list.innerHTML = next
      rendered = next
    }
  }

  async function refresh(): Promise<void> {
    if (disposed || busy || dialog.open || portDialog.open || document.hidden) return
    const request = ++sequence
    try {
      const { nodes } = await api.nodes()
      if (disposed || request !== sequence) return
      showError(pageStatus)
      showNodes(nodes)
    } catch (error) {
      if (!disposed && request === sequence) {
        if (!rendered) list.innerHTML = ''
        showError(pageStatus, error as Error)
      }
    }
  }

  $('[data-add]', container).onclick = () => {
    form.reset()
    showError(formStatus)
    dialog.showModal()
  }
  $('[data-close]', dialog).onclick = () => { if (!busy) dialog.close() }
  dialog.oncancel = (event) => { if (busy) event.preventDefault() }
  form.onsubmit = async (event) => {
    event.preventDefault()
    if (busy) return
    busy = true
    sequence++
    const submit = $<HTMLButtonElement>('[type=submit]', form)
    submit.disabled = true
    showError(formStatus)
    try {
      const fields = new FormData(form)
      const { nodes } = await api.addNode(String(fields.get('name')), String(fields.get('origin')), String(fields.get('token')))
      if (disposed) return
      form.reset()
      dialog.close()
      showNodes(nodes)
    } catch (error) {
      if (!disposed) showError(formStatus, error as Error)
    } finally {
      busy = false
      submit.disabled = false
    }
  }
  $('[data-port-close]', portDialog).onclick = () => { if (!busy) portDialog.close() }
  portDialog.oncancel = (event) => { if (busy) event.preventDefault() }
  portForm.onsubmit = async (event) => {
    event.preventDefault()
    if (busy) return
    busy = true
    sequence++
    portSubmit.disabled = true
    showError(portStatus)
    try {
      const { nodes } = await api.setNodePort(nodeToChange, portInput.valueAsNumber)
      if (!disposed) {
        portDialog.close()
        showNodes(nodes)
      }
    } catch (error) {
      if (!disposed) showError(portStatus, error as Error)
    } finally {
      portSubmit.disabled = busy = false
    }
  }
  list.onclick = async (event) => {
    const target = event.target as HTMLElement
    const port = target.closest<HTMLButtonElement>('button[data-port-node]')
    if (port && !busy) {
      nodeToChange = port.dataset.portNode!
      portInput.value = new URL(port.dataset.origin!).port || '443'
      showError(portStatus)
      portDialog.showModal()
      return
    }
    const button = target.closest<HTMLButtonElement>('button[data-remove]')
    if (!button || busy || !window.confirm(i18n.t('nodes.confirmRemove'))) return
    busy = true
    sequence++
    button.disabled = true
    showError(pageStatus)
    try {
      const { nodes } = await api.removeNode(button.dataset.remove!)
      if (!disposed) showNodes(nodes)
    } catch (error) {
      if (!disposed) showError(pageStatus, error as Error)
    } finally {
      busy = false
      button.disabled = false
    }
  }

  void refresh()
  const timer = window.setInterval(refresh, 5000)
  return () => {
    disposed = true
    window.clearInterval(timer)
  }
}

function renderNode(node: NodeInfo): string {
  return `
    <div class="card node-card">
      <div class="node-head">
        <span class="stat-icon nodes">${icons.nodes(18)}</span>
        <div>
          <strong>${esc(node.name)}</strong>
          <div class="muted small">${esc(node.host)}</div>
        </div>
        <span class="pill ${node.status === 'online' ? 'ok' : 'err'}">${esc(i18n.t('standalone.' + node.status))}</span>
      </div>
      <dl class="kv">
        <div><dt>${tr('type')}</dt><dd><span class="pill accent">${tr(node.type === 'remote' ? 'remote' : 'local')}</span></dd></div>
        ${node.inbound_count === undefined ? '' : `<div><dt>${tr('inboundCount')}</dt><dd>${node.inbound_count}</dd></div>`}
        ${node.cpu_model ? `<div><dt>${esc(i18n.t('dash.cpuInfo'))}</dt><dd>${esc(node.cpu_model)}</dd></div>` : ''}
        ${node.cpu_cores ? `<div><dt>${esc(i18n.t('dash.cores'))}</dt><dd>${node.cpu_cores}</dd></div>` : ''}
        ${node.os ? `<div><dt>${esc(i18n.t('nodes.os'))}</dt><dd>${esc(node.os)}</dd></div>` : ''}
      </dl>
      ${node.error ? `<p class="standalone-error">${esc(node.error)}</p>` : ''}
      ${node.type === 'remote' ? `<div class="standalone-actions">
        <a class="btn" href="#/inbounds?node=${encodeURIComponent(node.id)}">${esc(i18n.t('inbounds.title'))}</a>
        <button class="btn" type="button" data-port-node="${esc(node.id)}" data-origin="${esc(node.host)}">${tr('apiPort')}</button>
        <button class="btn ghost" type="button" data-remove="${esc(node.id)}">${tr('remove')}</button>
      </div>` : ''}
    </div>`
}
