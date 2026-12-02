import { api, ApiError } from '../api'
import { i18n } from '../i18n'
import { icons } from '../icons'
import { esc, $ } from '../util'
import { panelName } from '../branding'

const langNames: Record<string, string> = { ru: 'Русский', en: 'English' }

export function renderLogin(root: HTMLElement, onOk: () => void): () => void {
  root.innerHTML = `
    <div class="login-wrap">
      <div class="login-card">
        <h1 data-panel-brand>${esc(panelName())}</h1>
        <p class="muted">${esc(i18n.t('login.subtitle'))}</p>
        <form id="login-form" novalidate>
          <label class="field">
            <span>${esc(i18n.t('login.username'))}</span>
            <input name="username" autocomplete="username" required autofocus />
          </label>
          <label class="field">
            <span>${esc(i18n.t('login.password'))}</span>
            <input type="password" name="password" autocomplete="current-password" required />
          </label>
          <div class="form-error" id="login-error" hidden></div>
          <button class="btn primary block" type="submit" id="login-submit">
            ${esc(i18n.t('login.submit'))}
          </button>
        </form>
        <div class="lang-switch">
          <button class="btn ghost small lang-btn" id="login-lang" title="${esc(i18n.t('common.language'))}">
            ${icons.globe(14)}<span>${langNames[i18n.lang] ?? i18n.lang.toUpperCase()}</span>
          </button>
        </div>
      </div>
    </div>`

  const form = $('#login-form', root) as HTMLFormElement
  const errorEl = $('#login-error', root)
  const submitBtn = $('#login-submit', root) as HTMLButtonElement
  const langBtn = $('#login-lang', root) as HTMLButtonElement

  langBtn.addEventListener('click', () => i18n.toggle())

  const onSubmit = async (e: Event) => {
    e.preventDefault()
    errorEl.hidden = true
    submitBtn.disabled = true
    submitBtn.textContent = '…'
    const data = new FormData(form)
    try {
      const res = await api.login(String(data.get('username') ?? ''), String(data.get('password') ?? ''))
      username(res.username)
      onOk()
    } catch (err) {
      errorEl.textContent =
        err instanceof ApiError && err.status === 401
          ? i18n.t('login.error')
          : esc(String(err instanceof Error ? err.message : err))
      errorEl.hidden = false
      submitBtn.disabled = false
      submitBtn.textContent = i18n.t('login.submit')
    }
  }

  // Заглушка-коллбек, чтобы имя пользователя сохранить (не критично)
  function username(name: string) {
    window.sessionStorage.setItem('plp_username', name)
  }

  form.addEventListener('submit', onSubmit)
  return () => form.removeEventListener('submit', onSubmit)
}
