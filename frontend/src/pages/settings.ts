import { i18n, type Lang } from '../i18n'
import { icons } from '../icons'
import { esc, $ } from '../util'
import { api, ApiError, type APIKey } from '../api'
import { colorModes, editorThemes, getAppearance, palettes, setAppearancePreference } from '../appearance'
import type { PanelSettings } from '../types'
import { setPanelName } from '../branding'
import { apiReference } from './api-reference'

const tr = (key: string) => esc(i18n.t('standalone.' + key))
const settingsTr = (key: string) => esc(i18n.t('settings.' + key))
const appearanceControls = [
  { field: 'mode', options: colorModes },
  { field: 'palette', options: palettes },
  { field: 'editor', options: editorThemes },
] as const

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
    </div>

    <section class="card settings-section">
      <h2>${settingsTr('appearance')}</h2>
      <div class="standalone-fields">
        ${appearanceControls.map(({ field, options }) => `
          <label class="field"><span>${settingsTr(field)}</span>
            <select data-appearance="${field}">
              ${options.map((value) => `<option value="${value}">${settingsTr(value)}</option>`).join('')}
            </select>
          </label>`).join('')}
      </div>
    </section>

    <form class="card settings-section" data-branding>
      <label class="field"><span>${esc(i18n.t('settings.panelName'))}</span>
        <input name="name" maxlength="80" placeholder="EZ-X" disabled>
      </label>
      <button class="btn primary" type="submit" disabled>${tr('save')}</button>
      <p data-branding-message role="status" hidden></p>
    </form>

    <form class="card settings-section" id="panel-network">
      <h2>${tr('panelTLS')}</h2>
      <fieldset disabled>
        <div class="standalone-fields">
          <label class="field"><span>${tr('domain')}</span>
            <input name="domain" placeholder="panel.example.com" required autocomplete="off" spellcheck="false">
            <small class="muted">${tr('domainHint')}</small>
          </label>
          <label class="field"><span>${tr('certificatePath')}</span>
            <input name="certificate_path" placeholder="/etc/ssl/panel/fullchain.pem" autocomplete="off" spellcheck="false">
          </label>
          <label class="field"><span>${tr('privateKeyPath')}</span>
            <input name="private_key_path" placeholder="/etc/ssl/panel/privkey.pem" autocomplete="off" spellcheck="false">
          </label>
        </div>
        <label class="settings-checkbox">
          <input name="direct_https" type="checkbox">
          <span>${tr('directHTTPS')}</span>
        </label>
        <label class="settings-checkbox"><input name="domain_only" type="checkbox"><span>${tr('domainOnly')}</span></label>
        <label class="settings-checkbox"><input name="rotate_uid" type="checkbox"><span>${tr('rotateUID')}</span></label>
        <p class="muted small">${tr('tlsHint')}</p>
        <button class="btn primary" type="submit">${tr('save')}</button>
      </fieldset>
      <button type="button" class="btn" data-restart>${tr('restartPanel')}</button>
      <p data-network-message role="status" hidden></p>
    </form>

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
    </div>
    <section class="card settings-section" data-api-keys>
      <h2>${settingsTr('apiKeys')}</h2>
      <form data-key-form>
        <fieldset disabled>
          <label class="field"><span>${settingsTr('keyName')}</span>
            <input name="name" required maxlength="80" autocomplete="off">
          </label>
          <button type="submit" class="btn primary">${settingsTr('createKey')}</button>
          <ul class="api-key-list" data-key-list></ul>
        </fieldset>
      </form>
      <div data-new-key hidden>
        <label class="field"><span>${settingsTr('keyOnce')}</span>
          <input readonly data-key-token autocomplete="off" spellcheck="false">
        </label>
        <button type="button" class="btn" data-copy-key>${settingsTr('copyKey')}</button>
      </div>
      <p data-key-status role="status" hidden></p>
    </section>
    <details class="card settings-section api-reference">
      <summary>${esc(i18n.t('settings.apiReference'))}</summary>
      <article lang="ru">${apiReference()}</article>
    </details>`

  const select = $('#lang-select', container) as HTMLSelectElement
  select.value = i18n.lang
  select.addEventListener('change', () => i18n.set(select.value as Lang))

  const appearance = getAppearance()
  for (const { field } of appearanceControls) {
    const control = $<HTMLSelectElement>(`[data-appearance=${field}]`, container)
    control.value = appearance[field]
    control.addEventListener('change', () => setAppearancePreference(field, control.value))
  }
  initAPIKeys($('[data-api-keys]', container))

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

  const network = $<HTMLFormElement>('#panel-network', container)
  const branding = $<HTMLFormElement>('[data-branding]', container)
  const nameInput = $<HTMLInputElement>('[name=name]', branding)
  const nameSubmit = $<HTMLButtonElement>('[type=submit]', branding)
  const nameMessage = $('[data-branding-message]', branding)
  const networkFields = $<HTMLFieldSetElement>('fieldset', network)
  const domain = $<HTMLInputElement>('[name=domain]', network)
  const cert = $<HTMLInputElement>('[name=certificate_path]', network)
  const key = $<HTMLInputElement>('[name=private_key_path]', network)
  const https = $<HTMLInputElement>('[name=direct_https]', network)
  const rotateUID = $<HTMLInputElement>('[name=rotate_uid]', network)
  const domainOnly = $<HTMLInputElement>('[name=domain_only]', network)
  const networkMessage = $('[data-network-message]', network)

  function showNetworkMessage(message: string, failed = false): void {
    networkMessage.textContent = message
    networkMessage.className = failed ? 'standalone-error' : 'muted'
    networkMessage.hidden = false
  }

  function showPanel(s: PanelSettings): void {
    domain.value = s.panel.domain
    cert.value = s.panel.certificate_path
    key.value = s.panel.private_key_path
    rotateUID.checked = rotateUID.defaultChecked = s.panel.rotate_uid
    domainOnly.checked = s.panel.domain_only
    https.checked = s.panel.direct_https
    $('#settings-kv', container).innerHTML = `
      <div><dt>${esc(i18n.t('settings.listen'))}</dt><dd><code>${s.panel.https_active ? 'HTTPS · ' : ''}${esc(s.panel.listen)}</code></dd></div>
      <div><dt>${esc(i18n.t('settings.adminUser'))}</dt><dd>${esc(s.panel.admin_username)}</dd></div>
      <div>
        <dt>${esc(i18n.t('settings.xray'))}</dt>
        <dd>${icons.nodes(14)} ${s.xray.installed ? esc(s.xray.version) : ''} <span class="pill ${s.xray.state === 'online' ? 'ok' : 'err'}">${esc(i18n.t('standalone.' + s.xray.state))}</span></dd>
      </div>`
  }

  branding.addEventListener('submit', async (event) => {
    event.preventDefault()
    nameInput.disabled = nameSubmit.disabled = true
    try {
      const { name } = await api.saveBranding(nameInput.value)
      setPanelName(name)
      nameInput.value = name
      nameMessage.textContent = i18n.t('standalone.saved')
      nameMessage.className = 'muted'
    } catch (error) {
      nameMessage.textContent = (error as Error).message
      nameMessage.className = 'standalone-error'
    } finally {
      nameMessage.hidden = false
      nameInput.disabled = nameSubmit.disabled = false
    }
  })

  network.addEventListener('submit', async (event) => {
    event.preventDefault()
    if (networkFields.disabled) return
    if (rotateUID.checked !== rotateUID.defaultChecked && !window.confirm(i18n.t('standalone.confirmRotateUID'))) return
    networkFields.disabled = true
    networkMessage.hidden = true
    try {
      const settings = await api.saveSettings({
        domain: domain.value,
        certificate_path: cert.value,
        private_key_path: key.value,
        rotate_uid: rotateUID.checked,
        domain_only: domainOnly.checked,
        direct_https: https.checked,
      })
      showPanel(settings)
      showNetworkMessage(i18n.t('standalone.saved'))
    } catch (error) {
      showNetworkMessage((error as Error).message, true)
    } finally {
      networkFields.disabled = false
    }
  })
  const restart = $<HTMLButtonElement>('[data-restart]', network)
  restart.addEventListener('click', async () => {
    if (!window.confirm(i18n.t('standalone.restartConfirm'))) return
    restart.disabled = true
    try {
      await api.restartPanel()
      showNetworkMessage(i18n.t('standalone.restarting'))
    } catch (err) { showNetworkMessage((err as Error).message, true) }
    finally { restart.disabled = false }
  })
  void api.settings().then((settings) => {
    showPanel(settings)
    nameInput.value = settings.panel.name
    nameInput.disabled = nameSubmit.disabled = false
    networkFields.disabled = false
  }).catch((error: Error) => showNetworkMessage(error.message, true))
}

function initAPIKeys(section: HTMLElement): void {
  const form = $<HTMLFormElement>('[data-key-form]', section)
  const fields = $<HTMLFieldSetElement>('fieldset', form)
  const input = $<HTMLInputElement>('[name=name]', form)
  const keyList = $('[data-key-list]', section)
  const newKey = $('[data-new-key]', section)
  const token = $<HTMLInputElement>('[data-key-token]', section)
  const status = $('[data-key-status]', section)
  let keys: APIKey[] = []
  const date = new Intl.DateTimeFormat(i18n.lang, { dateStyle: 'medium' })

  function showMessage(value: string, failed = false): void {
    status.textContent = value
    status.className = failed ? 'standalone-error' : 'muted'
    status.hidden = !value
  }

  function render(): void {
    keyList.innerHTML = keys.map((key) => `
      <li><div><strong>${esc(key.name)}</strong> <time class="muted" datetime="${esc(key.created_at)}">${esc(date.format(new Date(key.created_at)))}</time></div>
        <button type="button" class="btn ghost" data-revoke="${esc(key.id)}">${settingsTr('revokeKey')}</button>
      </li>`).join('')
  }

  async function run(operation: () => Promise<void>): Promise<void> {
    fields.disabled = true
    showMessage('')
    try {
      await operation()
      render()
    } catch (error) {
      showMessage((error as Error).message, true)
    } finally {
      fields.disabled = false
    }
  }

  form.addEventListener('submit', (event) => {
    event.preventDefault()
    if (fields.disabled || !input.value.trim()) return
    void run(async () => {
      const { token: secret, ...created } = await api.createAPIKey(input.value)
      keys.push(created)
      input.value = ''
      token.value = secret
      newKey.dataset.id = created.id
      newKey.hidden = false
    })
  })

  keyList.addEventListener('click', (event) => {
    const id = (event.target as HTMLElement).closest<HTMLButtonElement>('[data-revoke]')?.dataset.revoke
    if (!id || fields.disabled || !confirm(i18n.t('settings.confirmRevokeKey'))) return
    void run(async () => {
      keys = (await api.revokeAPIKey(id)).keys
      if (newKey.dataset.id === id) {
        newKey.hidden = true
        token.value = ''
      }
    })
  })

  $('[data-copy-key]', section).addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(token.value)
      showMessage(i18n.t('standalone.copied'))
    } catch {
      token.focus()
      token.select()
    }
  })

  void run(async () => { keys = (await api.listAPIKeys()).keys })
}
