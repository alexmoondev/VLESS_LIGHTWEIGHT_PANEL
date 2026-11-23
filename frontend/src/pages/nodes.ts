import { api } from '../api'
import { i18n } from '../i18n'
import { icons } from '../icons'
import type { NodeInfo } from '../types'
import { $, esc } from '../util'

export function renderNodes(container: HTMLElement): void {
  container.innerHTML = `
    <header class="page-header">
      <div>
        <h1>${esc(i18n.t('nodes.title'))}</h1>
        <p class="muted">${esc(i18n.t('common.nodeStandalone'))}</p>
      </div>
    </header>
    <div class="banner info">${icons.nodes(18)}<span>${esc(i18n.t('nodes.banner'))}</span></div>
    <div id="nodes-list" class="card-list">
      <div class="muted pad">${esc(i18n.t('common.loading'))}</div>
    </div>
    <div class="banner soon">${icons.settings(18)}<span>${esc(i18n.t('nodes.comingSoon'))}</span></div>`

  void (async () => {
    try {
      const { nodes } = await api.nodes()
      $('#nodes-list', container).innerHTML = nodes.map(renderNode).join('')
    } catch {
      $('#nodes-list', container).innerHTML = `<div class="muted pad">…</div>`
    }
  })()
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
        <span class="pill ${node.status === 'online' ? 'ok' : 'err'}">${icons.download(12)} ${esc(node.status === 'online' ? i18n.t('nodes.statusOnline') : node.status)}</span>
      </div>
      <dl class="kv">
        <div><dt>${esc(i18n.t('nodes.type'))}</dt><dd><span class="pill accent">${esc(node.type)}</span></dd></div>
        ${node.cpu_model ? `<div><dt>${esc(i18n.t('dash.cpuInfo'))}</dt><dd>${esc(node.cpu_model)}</dd></div>` : ''}
        ${node.cpu_cores ? `<div><dt>${esc(i18n.t('dash.cores'))}</dt><dd>${node.cpu_cores}</dd></div>` : ''}
        ${node.os ? `<div><dt>${esc(i18n.t('nodes.os'))}</dt><dd>${esc(node.os)}</dd></div>` : ''}
      </dl>
    </div>`
}
