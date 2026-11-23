import { i18n, type Lang } from '../i18n'
import { icons } from '../icons'
import { esc, $ } from '../util'
import { api } from '../api'
import type { PanelSettings } from '../types'

export function renderSettings(container: HTMLElement): void {
  container.innerHTML = `
    <header class="page-header">
      <div>
        <h1>${esc(i18n.t('settings.title'))}</h1>
      </div>
    </header>
    <div class="card">
      <dl class="kv settings-kv" id="settings-kv">
        <div class="muted pad">${esc(i18n.t('common.loading'))}</div>
      </dl>
      <div class="field">
        <span>${esc(i18n.t('settings.language'))}</span>
        <select id="lang-select">
          <option value="ru">Русский</option>
          <option value="en">English</option>
        </select>
      </div>
      <p class="muted small">${esc(i18n.t('settings.note'))}</p>
    </div>`

  const select = $('#lang-select', container) as HTMLSelectElement
  select.value = i18n.lang
  select.addEventListener('change', () => i18n.set(select.value as Lang))

  void (async () => {
    let s: PanelSettings
    try {
      s = await api.settings()
    } catch {
      return
    }
    $('#settings-kv', container).innerHTML = `
      <div><dt>${esc(i18n.t('settings.panelName'))}</dt><dd>${esc(s.panel.name)}</dd></div>
      <div><dt>${esc(i18n.t('settings.listen'))}</dt><dd><code>${esc(s.panel.listen)}</code></dd></div>
      <div><dt>${esc(i18n.t('settings.adminUser'))}</dt><dd>${esc(s.panel.admin_username)}</dd></div>
      <div>
        <dt>${esc(i18n.t('settings.xray'))}</dt>
        <dd>${icons.nodes(14)} ${s.xray.installed ? esc(s.xray.version) : `<span class="pill err">${esc(i18n.t('settings.notInstalled'))}</span>`}</dd>
      </div>`
  })()
}
