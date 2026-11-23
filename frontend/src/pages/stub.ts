import { i18n } from '../i18n'
import { icons } from '../icons'
import { esc } from '../util'

// Общая заглушка для будущих разделов.
export function renderStub(container: HTMLElement, titleKey: string, desc: string): void {
  container.innerHTML = `
    <header class="page-header">
      <div>
        <h1>${esc(i18n.t(titleKey))}</h1>
        <p class="muted">${esc(desc)}</p>
      </div>
    </header>
    <div class="empty-state card">
      <div class="empty-icon">${icons.settings(34)}</div>
      <h2>${esc(i18n.t('common.comingSoon'))}</h2>
      <p class="muted">${esc(i18n.t('common.comingSoonDesc'))}</p>
    </div>`
}
