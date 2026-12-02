import { api, type Addon, type TelegramCommand, type TelegramSettings } from '../api'
import { i18n } from '../i18n'
import { $, esc } from '../util'

const telegramID = 'telegram-bot'
const maxCommands = 12
const tr = (key: string) => esc(i18n.t('addons.' + key))

export function renderAddons(container: HTMLElement): () => void {
  container.innerHTML = `
    <header class="page-header"><h1>${tr('title')}</h1></header>
    <section class="card settings-section">
      <h2>${tr('installed')}</h2>
      <div data-addons-list role="status">${esc(i18n.t('common.loading'))}</div>
      <button type="button" class="btn primary" aria-controls="telegram-builder" aria-expanded="false" data-telegram-open disabled>${tr('install')}</button>
    </section>
    <form id="telegram-builder" class="card settings-section" data-telegram-form hidden>
      <h2>${tr('telegram')}</h2>
      <fieldset>
        <label class="field"><span>${tr('welcome')}</span>
          <textarea class="editor-text" name="welcome" rows="3" maxlength="4000" required></textarea>
        </label>
        <h3>${tr('commands')}</h3>
        <div class="addon-commands" data-commands></div>
        <button type="button" class="btn" data-add-command>${tr('addCommand')}</button>
        <div class="addon-preview">
          <label class="field"><span>${tr('testCommand')}</span>
            <input data-preview-command value="/start" maxlength="32" autocomplete="off" spellcheck="false">
          </label>
          <button type="button" class="btn" data-preview-button>${tr('preview')}</button>
          <pre class="addon-reply" data-preview-output aria-live="polite" hidden></pre>
        </div>
        <button type="submit" class="btn primary">${tr('save')}</button>
      </fieldset>
      <p class="muted small">${tr('runtimeHint')} <code>sudo bash addons/telegram-bot/install.sh --apply</code></p>
      <p data-result role="status" hidden></p>
    </form>`

  const installed = $('[data-addons-list]', container)
  const open = $<HTMLButtonElement>('[data-telegram-open]', container)
  const form = $<HTMLFormElement>('[data-telegram-form]', container)
  const fields = $<HTMLFieldSetElement>('fieldset', form)
  const welcome = $<HTMLTextAreaElement>('[name=welcome]', form)
  const commands = $('[data-commands]', form)
  const addCommand = $<HTMLButtonElement>('[data-add-command]', form)
  const testCommand = $<HTMLInputElement>('[data-preview-command]', form)
  const preview = $('[data-preview-output]', form)
  const result = $('[data-result]', form)
  let addons: Addon[] = []
  let disposed = false

  const telegramInstalled = () => addons.some((addon) => addon.id === telegramID)
  function renderList(): void {
    installed.innerHTML = addons.length === 0
      ? `<p class="muted">${tr('empty')}</p>`
      : `<ul class="addon-list">${addons.map((addon) => `<li><strong>${
          addon.id === telegramID ? tr('telegram') : esc(addon.name)
        }</strong> <span class="muted">${esc(addon.version)}</span></li>`).join('')}</ul>`
    open.textContent = i18n.t(telegramInstalled() ? 'addons.edit' : 'addons.install')
    open.disabled = false
  }

  function showResult(message: string, failed = false): void {
    result.textContent = message
    result.className = failed ? 'standalone-error' : 'muted'
    result.hidden = !message
  }

  function appendCommand(command: TelegramCommand, focus = false): void {
    const row = document.createElement('div')
    row.className = 'addon-command'
    row.innerHTML = `
      <div class="standalone-fields">
        <label class="field"><span>${tr('commandName')}</span>
          <input name="name" required placeholder="/support" maxlength="33" autocomplete="off" spellcheck="false">
        </label>
        <label class="field"><span>${tr('description')}</span>
          <input name="description" required maxlength="100">
        </label>
      </div>
      <label class="field"><span>${tr('reply')}</span>
        <textarea class="editor-text" name="reply" rows="2" required maxlength="4000"></textarea>
      </label>
      <button type="button" class="btn ghost" data-remove-command>${tr('remove')}</button>`
    const name = $<HTMLInputElement>('[name=name]', row)
    name.value = command.name ? '/' + command.name : ''
    $<HTMLInputElement>('[name=description]', row).value = command.description
    $<HTMLTextAreaElement>('[name=reply]', row).value = command.reply
    commands.append(row)
    addCommand.disabled = commands.childElementCount >= maxCommands
    if (focus) name.focus()
  }

  function showSettings(settings: TelegramSettings): void {
    welcome.value = settings.welcome
    commands.replaceChildren()
    addCommand.disabled = false
    for (const command of settings.commands) appendCommand(command)
    preview.hidden = true
  }

  function readSettings(): TelegramSettings {
    return {
      welcome: welcome.value.trim(),
      commands: Array.from(commands.children, (row) => ({
        name: normalizeName($<HTMLInputElement>('[name=name]', row).value),
        description: $<HTMLInputElement>('[name=description]', row).value.trim(),
        reply: $<HTMLTextAreaElement>('[name=reply]', row).value.trim(),
      })),
    }
  }

  open.addEventListener('click', async () => {
    if (!form.hidden) {
      welcome.focus()
      return
    }
    open.disabled = true
    try {
      const settings = telegramInstalled()
        ? (await api.telegramAddon()).settings
        : { welcome: i18n.t('addons.defaultWelcome'), commands: [] }
      if (disposed) return
      showSettings(settings)
      showResult('')
      form.hidden = false
      open.setAttribute('aria-expanded', 'true')
      welcome.focus()
    } catch (error) {
      if (!disposed) installed.textContent = (error as Error).message
    } finally {
      open.disabled = false
    }
  })

  addCommand.addEventListener('click', () => appendCommand({ name: '', description: '', reply: '' }, true))
  commands.addEventListener('click', (event) => {
    const row = (event.target as HTMLElement).closest('[data-remove-command]')?.closest('.addon-command')
    if (!row) return
    row.remove()
    addCommand.disabled = false
    addCommand.focus()
  })

  $('[data-preview-button]', form).addEventListener('click', () => {
    const settings = readSettings()
    const name = normalizeName(testCommand.value)
    const reply = name === 'start' ? settings.welcome
      : name === 'help' ? ['/start', '/help', ...settings.commands
        .filter((command) => command.name && command.description)
        .map((command) => `/${command.name} — ${command.description}`)].join('\n')
      : settings.commands.find((command) => command.name === name)?.reply
    preview.textContent = reply || i18n.t('addons.noReply')
    preview.hidden = false
  })

  form.addEventListener('submit', async (event) => {
    event.preventDefault()
    if (fields.disabled) return
    showResult('')
    const settings = readSettings()
    fields.disabled = true
    try {
      const { settings: saved, ...addon } = await api.saveTelegramAddon(settings)
      if (disposed) return
      addons = [...addons.filter(({ id }) => id !== addon.id), addon].sort((a, b) => a.id.localeCompare(b.id))
      renderList()
      showSettings(saved)
      showResult(i18n.t('addons.saved'))
    } catch (error) {
      if (!disposed) showResult((error as Error).message, true)
    } finally {
      fields.disabled = false
    }
  })

  void api.addons().then((data) => {
    if (disposed) return
    addons = data.addons
    renderList()
  }).catch((error: Error) => {
    if (!disposed) installed.textContent = error.message
  })
  return () => { disposed = true }
}

function normalizeName(value: string): string {
  return value.trim().replace(/^\//, '').toLowerCase()
}
