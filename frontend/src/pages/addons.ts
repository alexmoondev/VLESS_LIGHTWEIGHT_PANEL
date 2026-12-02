import { addonPages } from '../addon-pages'
import type { Addon } from '../api'
import { i18n } from '../i18n'
import { $, esc } from '../util'

export function renderAddons(container: HTMLElement, catalog: Promise<Addon[]>): () => void {
  container.innerHTML = `
    <header class="page-header"><h1>${esc(i18n.t('addons.title'))}</h1></header>
    <section class="card settings-section">
      <h2>${esc(i18n.t('addons.installed'))}</h2>
      <div data-addons-list role="status">${esc(i18n.t('common.loading'))}</div>
    </section>`
  const list = $('[data-addons-list]', container)
  let disposed = false

  void catalog.then((addons) => {
    if (disposed) return
    if (addons.length === 0) {
      list.innerHTML = `<p class="muted">${esc(i18n.t('addons.empty'))}</p>`
      return
    }
    list.innerHTML = `<ul class="addon-list">${addons.map((addon) => {
      const page = addonPages.find(({ id }) => id === addon.id)
      const name = esc(page ? i18n.t(page.title) : addon.name)
      return `<li>${page ? `<a href="#${page.path}">${name}</a>` : `<strong>${name}</strong>`}
        <span class="muted">${esc(addon.version)}</span></li>`
    }).join('')}</ul>`
  }).catch((error: Error) => {
    if (!disposed) list.textContent = error.message
  })

  return () => { disposed = true }
}
