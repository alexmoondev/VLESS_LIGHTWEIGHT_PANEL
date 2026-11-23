import { i18n, type Lang } from '../i18n'
import { icons } from '../icons'
import { esc, $ } from '../util'
import { api, ApiError } from '../api'
import type { PanelSettings } from '../types'

export function renderSettings(container: HTMLElement): void {
  container.innerHTML = `
    <header class="page-header">
      <div>
        <h1>${esc(i18n.t('settings.title'))}</h1>
      </div>
    </header>

    <div class="card">
      <h2>${esc(i18n.t('settings.title'))}</h2>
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
    </div>

    <div class="card" style="margin-top: 18px">
      <h2>${esc(i18n.t('settings.account'))}</h2>
      <form id="creds-form" novalidate style="margin-top: 16px">
        <div class="field">
          <span>${esc(i18n.t('settings.currentPassword'))}</span>
          <input type="password" name="current_password" autocomplete="current-password" required />
        </div>
        <div class="field">
          <span>${esc(i18n.t('settings.newUsername'))}</span>
          <input type="text" name="new_username" autocomplete="off" />
        </div>
        <div class="field">
          <span>${esc(i18n.t('settings.newPassword'))}</span>
          <input type="password" name="new_password" autocomplete="new-password" />
        </div>
        <div class="field">
          <span>${esc(i18n.t('settings.confirmPassword'))}</span>
          <input type="password" name="confirm_password" autocomplete="new-password" />
        </div>
        <div class="form-error" id="creds-error" hidden></div>
        <div class="form-success" id="creds-success" hidden></div>
        <button class="btn primary" type="submit" id="creds-submit">
          ${esc(i18n.t('settings.saveCreds'))}
        </button>
      </form>
    </div>`

  const select = $('#lang-select', container) as HTMLSelectElement
  select.value = i18n.lang
  select.addEventListener('change', () => i18n.set(select.value as Lang))

  // --- Смена учётных данных ---
  const form = $('#creds-form', container) as HTMLFormElement
  const errEl = $('#creds-error', container)
  const okEl = $('#creds-success', container)
  const submitBtn = $('#creds-submit', container) as HTMLButtonElement

  const showErr = (msg: string) => {
    errEl.textContent = msg
    errEl.hidden = false
    okEl.hidden = true
  }

  form.addEventListener('submit', async (e) => {
    e.preventDefault()
    errEl.hidden = true
    okEl.hidden = true

    const data = new FormData(form)
    const current = String(data.get('current_password') ?? '')
    const newUsername = String(data.get('new_username') ?? '').trim()
    const newPassword = String(data.get('new_password') ?? '')
    const confirm = String(data.get('confirm_password') ?? '')

    if (!current) return
    if (newUsername && newUsername.length < 3) return showErr(i18n.t('settings.errUserShort'))
    if (newPassword && newPassword.length < 6) return showErr(i18n.t('settings.errPassShort'))
    if (newPassword && newPassword !== confirm) return showErr(i18n.t('settings.errMismatch'))

    submitBtn.disabled = true
    try {
      const res = await api.changeCredentials(current, newUsername || undefined, newPassword || undefined)
      window.dispatchEvent(new CustomEvent('auth:username', { detail: res.username }))
      okEl.textContent = `${i18n.t('settings.credsSaved')} (${res.username})`
      okEl.hidden = false
      errEl.hidden = true
      form.reset()
    } catch (err) {
      let msg: string
      if (err instanceof ApiError && err.status === 403) msg = i18n.t('settings.errWrongPass')
      else if (err instanceof ApiError && err.status === 400) {
        const m = (err as ApiError).message
        msg = m.includes('username') ? i18n.t('settings.errUserShort') : i18n.t('settings.errPassShort')
      } else msg = i18n.t('settings.errGeneric') + String(err instanceof Error ? err.message : err)
      showErr(msg)
    } finally {
      submitBtn.disabled = false
    }
  })

  // --- Информация о панели ---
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
        <dd>${icons.nodes(14)} ${s.xray.installed ? esc(s.xray.version) : ''} <span class="pill ${s.xray.state === 'online' ? 'ok' : 'err'}">${esc(i18n.t('standalone.' + s.xray.state))}</span></dd>
      </div>`
  })()
}
