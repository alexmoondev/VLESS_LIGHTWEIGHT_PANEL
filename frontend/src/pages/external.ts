import { api } from '../api'
import { i18n } from '../i18n'
import { toastError, toastSuccess } from '../toast'
import type { ExternalInbound } from '../types'
import { $, esc } from '../util'

const tr = (key: string) => esc(i18n.t('custom.' + key))

export function renderExternalInbounds(container: HTMLElement): void {
  container.innerHTML = `
    <header class="page-header standalone-toolbar">
      <h1>${tr('external')}</h1>
      <a class="btn ghost" href="#/inbounds">${esc(i18n.t('inbounds.title'))}</a>
    </header>
    <form class="card standalone-card">
      <p class="muted">${tr('externalHelp')}</p>
      <fieldset class="editor-fields" disabled>
        <div class="external-list" data-list></div>
        <div class="standalone-actions">
          <button class="btn" type="button" data-add>${tr('addExternal')}</button>
          <button class="btn primary" type="submit">${esc(i18n.t('standalone.save'))}</button>
        </div>
      </fieldset>
      <p class="muted" data-status role="status">${esc(i18n.t('common.loading'))}</p>
    </form>`
  const form = $<HTMLFormElement>('form', container)
  const fields = $<HTMLFieldSetElement>('fieldset', form)
  const list = $('[data-list]', form)
  const status = $('[data-status]', form)

  function showMessage(value: string, failed = false): void {
    status.textContent = value
    status.className = failed ? 'standalone-error' : 'muted'
    if (!value) return
    if (failed) toastError(value)
    else toastSuccess(value)
  }

  function add(entry: ExternalInbound): HTMLElement {
    const row = document.createElement('section')
    row.className = 'external-entry'
    row.dataset.id = entry.id ?? ''
    row.innerHTML = `
      <div class="standalone-toolbar">
        <label class="field"><span>${tr('externalName')}</span>
          <input name="name" required maxlength="80" value="${esc(entry.name)}">
        </label>
        <button class="btn ghost" type="button" data-remove>${esc(i18n.t('standalone.removeInbound'))}</button>
      </div>
      <label class="field"><span>${tr('proxyLinks')}</span>
        <textarea class="editor-text mono" name="links" rows="4" spellcheck="false" required></textarea>
      </label>
      <div class="standalone-toolbar">
        <label class="field"><span>${tr('importSource')}</span>
          <textarea class="editor-text mono" name="source" rows="2" spellcheck="false" autocomplete="off"></textarea>
        </label>
        <button class="btn" type="button" data-import>${tr('importLinks')}</button>
      </div>
      <p data-import-status role="status" hidden></p>`
    const links = $<HTMLTextAreaElement>('[name=links]', row)
    const source = $<HTMLTextAreaElement>('[name=source]', row)
    const importStatus = $('[data-import-status]', row)
    links.value = entry.links.join('\n')
    $('[data-remove]', row).addEventListener('click', () => row.remove())
    $('[data-import]', row).addEventListener('click', async () => {
      if (!source.value.trim()) {
        source.focus()
        return
      }
      fields.disabled = true
      importStatus.hidden = true
      try {
        const result = await api.importExternal(source.value)
        links.value = result.links.join('\n')
        source.value = ''
        importStatus.textContent = i18n.t('custom.importDone')
        importStatus.className = 'muted'
      } catch (error) {
        importStatus.textContent = (error as Error).message
        importStatus.className = 'standalone-error'
      } finally {
        importStatus.hidden = false
        fields.disabled = false
      }
    })
    list.append(row)
    return row
  }

  function showEntries(entries: ExternalInbound[]): void {
    list.replaceChildren()
    for (const entry of entries) add(entry)
  }

  $('[data-add]', form).addEventListener('click', () => $<HTMLInputElement>('[name=name]', add({ name: '', links: [] })).focus())
  form.addEventListener('submit', async (event) => {
    event.preventDefault()
    const entries = Array.from(list.querySelectorAll<HTMLElement>('[data-id]'), (row) => ({
      id: row.dataset.id || undefined,
      name: $<HTMLInputElement>('[name=name]', row).value,
      links: $<HTMLTextAreaElement>('[name=links]', row).value.split('\n'),
    }))
    fields.disabled = true
    try {
      showEntries((await api.saveExternalInbounds(entries)).entries)
      showMessage(i18n.t('standalone.saved'))
    } catch (error) {
      showMessage((error as Error).message, true)
    } finally {
      fields.disabled = false
    }
  })
  void api.externalInbounds().then(({ entries }) => {
    showEntries(entries)
    fields.disabled = false
    showMessage('')
  }).catch((error: Error) => showMessage(error.message, true))
}
