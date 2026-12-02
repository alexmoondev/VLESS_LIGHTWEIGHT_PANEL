import { api } from '../api'
import { panelName } from '../branding'
import { i18n } from '../i18n'
import { toastError, toastSuccess } from '../toast'
import type { SubscriptionAppearance } from '../types'
import { $, esc } from '../util'
import type { editHTML } from './ace'

const tr = (key: string) => esc(i18n.t('custom.' + key))
const save = () => esc(i18n.t('standalone.save'))
const saved = () => i18n.t('standalone.saved')

function message(node: HTMLElement, value: string, error = false): void {
  node.textContent = value
  node.className = error ? 'standalone-error' : 'muted'
  if (!value) return
  if (error) toastError(value)
  else toastSuccess(value)
}

export function renderSelfSNI(container: HTMLElement): () => void {
  container.innerHTML = `
    <header class="page-header"><h1>${tr('selfSNI')}</h1></header>
    <form class="card standalone-card">
      <p class="muted">${tr('selfSNIHelp')}</p>
      <fieldset class="editor-fields" disabled>
        <label class="field"><span>HTML</span>
          <textarea class="xray-json" name="html" spellcheck="false"></textarea>
        </label>
        <div class="xray-json" data-html-editor hidden></div>
        <div class="standalone-actions">
          <button class="btn primary" type="submit">${save()}</button>
          <button class="btn" type="button" data-preview>${tr('preview')}</button>
          <button class="btn ghost" type="button" data-reset disabled>${tr('restoreDefault')}</button>
          <a class="btn ghost" href="/" target="_blank" rel="noopener noreferrer">${tr('openSelfSNI')}</a>
        </div>
      </fieldset>
      <p class="muted" data-message role="status">${esc(i18n.t('common.loading'))}</p>
      <iframe class="self-sni-preview" title="${tr('preview')}" sandbox referrerpolicy="no-referrer" hidden></iframe>
    </form>`
  const form = $<HTMLFormElement>('form', container)
  const fields = $<HTMLFieldSetElement>('fieldset', form)
  const html = $<HTMLTextAreaElement>('textarea', form)
  const editorHost = $('[data-html-editor]', form)
  const preview = $<HTMLIFrameElement>('iframe', form)
  const reset = $<HTMLButtonElement>('[data-reset]', form)
  const status = $('[data-message]', form)
  let editor: ReturnType<typeof editHTML> | undefined
  let disposed = false
  const currentHTML = () => editor?.getValue() ?? html.value
  const setBusy = (busy: boolean) => {
    fields.disabled = busy
    editor?.setReadOnly(busy)
  }
  const show = (data: { html: string; custom: boolean }) => {
    html.value = data.html
    if (editor && editor.getValue() !== data.html) editor.setValue(data.html, -1)
    reset.disabled = !data.custom
    preview.hidden = true
  }
  const update = async (value: string) => {
    setBusy(true)
    try {
      show(await api.saveSelfSNI(value))
      message(status, saved())
    } catch (error) {
      message(status, (error as Error).message, true)
    } finally {
      setBusy(false)
    }
  }
  form.addEventListener('submit', (event) => {
    event.preventDefault()
    if (!fields.disabled) void update(currentHTML())
  })
  reset.addEventListener('click', () => void update(''))
  $('[data-preview]', form).addEventListener('click', () => {
    const policy = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data: https:; base-uri 'none'; form-action 'none'">`
    preview.srcdoc = '<!doctype html>' + policy + currentHTML().replace(/^\s*<!doctype\s+html\s*>/i, '')
    preview.hidden = false
  })
  void api.selfSNI().then((data) => {
    show(data)
    setBusy(false)
    message(status, '')
  }).catch((error: Error) => message(status, error.message, true))
  void import('./ace').then(async ({ editHTML }) => {
    await import('ace-builds/src-noconflict/mode-html')
    if (disposed) return
    const focused = document.activeElement === html
    editorHost.hidden = false
    editor = editHTML(editorHost, html.value)
    editor.setReadOnly(fields.disabled)
    $<HTMLLabelElement>('label', form).hidden = true
    if (focused) editor.focus()
  }).catch(() => {
    editorHost.hidden = true
  })
  return () => {
    disposed = true
    editor?.destroy()
    editor = undefined
  }
}

export function renderSubscriptionAppearance(container: HTMLElement): void {
  container.innerHTML = `
    <header class="page-header"><h1>${tr('subscription')}</h1></header>
    <form class="card standalone-card">
      <p class="muted">${tr('subscriptionHelp')}</p>
      <fieldset class="editor-fields" disabled>
        <label class="field"><span>${tr('subscriptionTitle')}</span>
          <input name="title" maxlength="80" placeholder="${esc(panelName())}">
        </label>
        <label class="field"><span>${tr('description')}</span>
          <textarea class="editor-text" name="description" rows="3" maxlength="400"></textarea>
        </label>
        <div class="standalone-fields">
          <label class="field"><span>${tr('accent')}</span><input name="accent" type="color" value="#6366f1"></label>
          <label class="field"><span>${tr('supportURL')}</span>
            <input name="support_url" type="url" maxlength="2048" placeholder="https://">
          </label>
        </div>
        <button class="btn primary" type="submit">${save()}</button>
      </fieldset>
      <p class="muted" data-message role="status">${esc(i18n.t('common.loading'))}</p>
      <section class="subscription-preview" aria-label="${tr('preview')}" hidden>
        <span class="muted">${tr('preview')}</span>
        <h2></h2>
        <p data-description></p>
      </section>
    </form>`
  const form = $<HTMLFormElement>('form', container)
  const fields = $<HTMLFieldSetElement>('fieldset', form)
  const title = $<HTMLInputElement>('[name=title]', form)
  const description = $<HTMLTextAreaElement>('[name=description]', form)
  const accent = $<HTMLInputElement>('[name=accent]', form)
  const supportURL = $<HTMLInputElement>('[name=support_url]', form)
  const status = $('[data-message]', form)
  const preview = $('.subscription-preview', form)
  const updatePreview = () => {
    preview.style.borderTopColor = accent.value
    $('h2', preview).textContent = title.value.trim() || panelName()
    $('[data-description]', preview).textContent = description.value.trim()
  }
  const fill = (data: SubscriptionAppearance) => {
    title.value = data.title
    description.value = data.description
    accent.value = data.accent || '#6366f1'
    supportURL.value = data.support_url
    updatePreview()
    preview.hidden = false
  }
  form.addEventListener('input', updatePreview)
  form.addEventListener('submit', async (event) => {
    event.preventDefault()
    fields.disabled = true
    try {
      fill(await api.saveSubscriptionAppearance({
        title: title.value, description: description.value, accent: accent.value, support_url: supportURL.value,
      }))
      message(status, saved())
    } catch (error) {
      message(status, (error as Error).message, true)
    } finally {
      fields.disabled = false
    }
  })
  void api.subscriptionAppearance().then((data) => {
    fill(data)
    fields.disabled = false
    message(status, '')
  }).catch((error: Error) => message(status, error.message, true))
}
