import { api, type TelegramAccess, type TelegramAddon, type TelegramBuiltin, type TelegramCommand, type TelegramPlan, type TelegramSettings, type TelegramShop } from '../api'
import { i18n } from '../i18n'
import { $, esc } from '../util'
import { renderTelegramPayments } from './telegram-payments'
import { editTelegramAccess } from './telegram-access'
import { photoEditor } from './telegram-photo'

const maxCommands = 12
const maxPlans = 12
const tr = (key: string) => esc(i18n.t('addons.' + key))
const planNumbers = [
  ['stars', 0, 10000],
  ['days', 1, 3650],
  ['traffic_gib', 0, 1000000],
  ['ip_limit', 0, 1000],
  ['hwid_limit', 0, 1000],
] as const
const shopLinks = ['support_url', 'privacy_url', 'terms_url', 'offer_url'] as const

const builtins = ['start', 'help', 'trial', 'shop', 'support', 'subscription', 'paysupport'] as const
const keyboard = ['trial', 'shop', 'support']

export function renderTelegramAddon(container: HTMLElement, addon: TelegramAddon): () => void {
  container.innerHTML = `
    <header class="page-header"><h1>${tr('telegram')}</h1></header>
    <form class="card settings-section" data-token-form>
      <h3>${tr('serviceKeys')}</h3>
      <label class="field"><span>${tr('telegramToken')}</span>
        <input type="password" name="token" autocomplete="new-password" maxlength="160" required>
      </label>
      <button type="submit" class="btn primary">${tr('connectBot')}</button>
      <p data-token-status role="status" hidden></p>
    </form>
    <form class="card settings-section" data-telegram-form hidden>
      <fieldset>
        <label class="field"><span>${tr('template')}</span>
          <select name="template">
            <option value="basic">${tr('basicTemplate')}</option>
            <option value="shop">${tr('shopTemplate')}</option>
          </select>
        </label>
        <fieldset data-shop-fields hidden disabled>
          <div class="standalone-fields">
            <div class="field"><button type="button" class="btn" data-access>${tr('subscriptionSettings')}</button><small class="muted" data-access-summary></small></div>
            <label class="field"><span>${tr('trialHours')}</span>
              <input name="trial_hours" type="number" min="1" max="168" step="1" value="24" required>
            </label>
            ${shopLinks.map((key) => `<label class="field"><span>${tr(key)}</span>
              <input name="${key}" type="url" maxlength="2048" placeholder="https://…" spellcheck="false">
            </label>`).join('')}
          </div>
          <div data-payments></div>
          <h3>${tr('plans')}</h3>
          <p class="muted small">${tr('shopHint')}</p>
          <div class="addon-commands" data-plans></div>
          <button type="button" class="btn" data-add-plan>${tr('addPlan')}</button>
        </fieldset>
        <h3>${tr('commands')}</h3>
        <div class="addon-commands" data-builtins></div>
        <div class="addon-commands" data-commands></div>
        <button type="button" class="btn" data-add-command>${tr('addCommand')}</button>
        <div class="addon-preview">
          <label class="field"><span>${tr('testCommand')}</span>
            <input data-preview-command value="/start" maxlength="4000" autocomplete="off" spellcheck="false">
          </label>
          <button type="button" class="btn" data-preview-button>${tr('preview')}</button>
          <pre class="addon-reply" data-preview-output aria-live="polite" hidden></pre>
        </div>
        <button type="submit" class="btn primary">${tr('save')}</button>
      </fieldset>
      <p class="muted small">${tr('runtimeHint')} <code>sudo bash addons/telegram-bot/install.sh --apply</code></p>
      <p data-result role="status" hidden></p>
    </form>
    <dialog class="standalone-dialog" data-access-dialog></dialog>`

  const form = $<HTMLFormElement>('[data-telegram-form]', container)
  const fields = $<HTMLFieldSetElement>('fieldset', form)
  const tokenForm = $<HTMLFormElement>('[data-token-form]', container)
  const tokenInput = $<HTMLInputElement>('[name=token]', tokenForm)
  const tokenStatus = $('[data-token-status]', tokenForm)
  const commonCommands = $('[data-builtins]', form)
  const photos = new WeakMap<HTMLElement, ReturnType<typeof photoEditor>>()
  const template = $<HTMLSelectElement>('[name=template]', form)
  const shopFields = $<HTMLFieldSetElement>('[data-shop-fields]', form)
  const accessButton = $<HTMLButtonElement>('[data-access]', form)
  const accessSummary = $('[data-access-summary]', form)
  const accessDialog = $<HTMLDialogElement>('[data-access-dialog]', container)
  const payments = $('[data-payments]', form)
  const hours = $<HTMLInputElement>('[name=trial_hours]', form)
  const plans = $('[data-plans]', form)
  const addPlan = $<HTMLButtonElement>('[data-add-plan]', form)
  const commands = $('[data-commands]', form)
  const addCommand = $<HTMLButtonElement>('[data-add-command]', form)
  const testCommand = $<HTMLInputElement>('[data-preview-command]', form)
  const preview = $('[data-preview-output]', form)
  const result = $('[data-result]', form)
  let disposed = false
  let opened = !addon.setup_required
  let checking = false
  let subscriptionOrigin = addon.settings.shop?.subscription_origin ?? ""
  let access: TelegramAccess | undefined
  let legacyInbound = ''
  let readPayments: ReturnType<typeof renderTelegramPayments>
  let previewRequest = 0

  function showResult(message: string, failed = false): void {
    result.textContent = message
    result.className = failed ? 'standalone-error' : 'muted'
    result.hidden = !message
  }

  function setSetupState(current: TelegramAddon): void {
    form.hidden = !!current.setup_required
    fields.disabled = !!current.setup_required
    if (current.bot_username) {
      tokenStatus.textContent = i18n.t(current.setup_required ? 'addons.checkingBot' : 'addons.connectedBot') + ' @' + current.bot_username
      tokenStatus.className = 'muted'
      tokenStatus.hidden = false
    }
  }

  async function waitForBot(current: TelegramAddon): Promise<void> {
    if (checking) return
    checking = true
    try {
      for (let attempt = 0; current.setup_required && attempt < 24 && !disposed; attempt++) {
        await new Promise((resolve) => setTimeout(resolve, 750))
        if (disposed) return
        current = await api.telegramAddon()
      }
      if (disposed) return
      if (!opened && !current.setup_required) showSettings(current.settings)
      opened = !current.setup_required
      setSetupState(current)
      if (!opened) {
        tokenStatus.textContent = i18n.t('addons.botWaiting')
        tokenStatus.className = 'standalone-error'
      }
    } catch (error) {
      if (!disposed) { tokenStatus.textContent = (error as Error).message; tokenStatus.className = 'standalone-error' }
    } finally { checking = false }
  }

  tokenForm.addEventListener('submit', async (event) => {
    event.preventDefault()
    const submit = $<HTMLButtonElement>('[type=submit]', tokenForm)
    if (submit.disabled) return
    submit.disabled = true
    tokenStatus.textContent = i18n.t('addons.checkingBot')
    tokenStatus.className = 'muted'
    tokenStatus.hidden = false
    try {
      const current = await api.setupTelegramAddon(tokenInput.value.trim())
      if (disposed) return
      tokenInput.value = ''
      setSetupState(current)
      await waitForBot(current)
    } catch (error) {
      if (!disposed) {
        tokenStatus.textContent = (error as Error).message
        tokenStatus.className = 'standalone-error'
      }
    } finally {
      submit.disabled = false
    }
  })

  function renderBuiltins(settings: TelegramSettings): void {
    commonCommands.replaceChildren()
    const labels: Record<string, string> = { trial: 'trialLabel', shop: 'shopLabel', support: 'supportLabel' }
    for (const name of builtins) {
      const saved = settings.builtins?.[name] ?? {}
      const row = document.createElement('div')
      row.className = 'addon-command'
      row.dataset.builtin = name
      if (name !== 'start' && name !== 'help') row.dataset.shopCommand = ''
      row.innerHTML = `
        <h4>/${name}</h4>
        <div class="standalone-fields">
          ${keyboard.includes(name) ? `<label class="field"><span>${tr('buttonLabel')}</span>
            <input name="label" maxlength="64" placeholder="${tr(labels[name])}">
          </label>` : ''}
          <label class="field"><span>${tr('description')}</span><input name="description" maxlength="100"></label>
        </div>
        <label class="field"><span>${tr(name === 'start' ? 'welcome' : 'builtinIntro')}</span>
          <textarea class="editor-text" name="reply" rows="2" maxlength="4000" ${name === 'start' ? 'required' : ''}></textarea>
        </label>
        <div data-photo></div>`
      const label = row.querySelector<HTMLInputElement>('[name=label]')
      if (label) label.value = saved.label ?? ''
      $<HTMLInputElement>('[name=description]', row).value = saved.description ?? ''
      $<HTMLTextAreaElement>('[name=reply]', row).value = saved.reply ?? (name === 'start' ? settings.welcome : '')
      photos.set(row, photoEditor(row, saved.photo))
      commonCommands.append(row)
    }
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
        <textarea class="editor-text" name="reply" rows="2" maxlength="4000"></textarea>
      </label>
      <label class="field"><span>${tr('script')}</span>
        <textarea class="editor-text" name="script" rows="3" maxlength="4000" spellcheck="false"
          placeholder='size(args) == 0 ? "Привет!" : "Привет, " + args[0] + "!"'></textarea>
        <small class="muted">${tr('scriptHint')}</small>
      </label>
      <div data-photo></div>
      <button type="button" class="btn ghost" data-remove-command>${tr('remove')}</button>`
    const name = $<HTMLInputElement>('[name=name]', row)
    name.value = command.name ? '/' + command.name : ''
    $<HTMLInputElement>('[name=description]', row).value = command.description
    const reply = $<HTMLTextAreaElement>('[name=reply]', row)
    const script = $<HTMLTextAreaElement>('[name=script]', row)
    reply.value = command.reply
    script.value = command.script ?? ''
    reply.required = !script.value.trim()
    script.addEventListener('input', () => { reply.required = !script.value.trim() })
    photos.set(row, photoEditor(row, command.photo))
    commands.append(row)
    addCommand.disabled = commands.childElementCount >= maxCommands
    if (focus) name.focus()
  }

  function appendPlan(plan: TelegramPlan, focus = false): void {
    const row = document.createElement('div')
    row.className = 'addon-command'
    row.dataset.planId = plan.id
    row.innerHTML = `
      <div class="standalone-fields">
        <label class="field"><span>${tr('planName')}</span>
          <input name="plan_name" maxlength="32" required>
        </label>
        <label class="field"><span>${tr('rubPrice')}</span><input name="rub" type="number" min="0" max="1000000" step="0.01" required></label>
        ${planNumbers.map(([key, min, max]) => `<label class="field"${['traffic_gib', 'ip_limit', 'hwid_limit'].includes(key) ? ' data-legacy-limit' : ''}><span>${tr(key)}</span>
          <input name="${key}" type="number" min="${min}" max="${max}" step="1" required>
        </label>`).join('')}
      </div>
      <button type="button" class="btn ghost" data-remove-plan>${tr('removePlan')}</button>`
    const name = $<HTMLInputElement>('[name=plan_name]', row)
    name.value = plan.name
    $<HTMLInputElement>('[name=rub]', row).value = String((plan.rub_minor ?? 0) / 100)
    syncPlanLimits(row)
    for (const [key] of planNumbers) $<HTMLInputElement>(`[name=${key}]`, row).value = String(plan[key])
    plans.append(row)
    addPlan.disabled = plans.childElementCount >= maxPlans
    if (focus) name.focus()
  }

  function showSettings(settings: TelegramSettings): void {
    renderBuiltins(settings)
    subscriptionOrigin = settings.shop?.subscription_origin ?? ""
    template.value = settings.shop ? 'shop' : 'basic'
    legacyInbound = settings.shop?.trial_inbound ?? ''
    access = settings.shop?.access
    readPayments = renderTelegramPayments(payments, settings.shop?.payments)
    updateAccessSummary()
    hours.value = String(settings.shop?.trial_hours ?? 24)
    for (const key of shopLinks) {
      $<HTMLInputElement>(`[name=${key}]`, shopFields).value = settings.shop?.[key] ?? ''
    }
    plans.replaceChildren()
    addPlan.disabled = false
    for (const plan of settings.shop?.plans ?? []) appendPlan(plan)
    updateShop()
    commands.replaceChildren()
    addCommand.disabled = false
    for (const command of settings.commands) appendCommand(command)
    preview.hidden = true
    previewRequest++
  }

  function readSettings(): TelegramSettings {
    let welcome = ""
    const builtinSettings: Record<string, TelegramBuiltin> = {}
    for (const row of commonCommands.querySelectorAll<HTMLElement>('[data-builtin]')) {
      const name = row.dataset.builtin!
      const reply = $<HTMLTextAreaElement>('[name=reply]', row).value.trim()
      if (name === "start") welcome = reply
      builtinSettings[name] = {
        label: row.querySelector<HTMLInputElement>('[name=label]')?.value.trim() || undefined,
        description: $<HTMLInputElement>('[name=description]', row).value.trim() || undefined,
        reply: name !== "start" ? reply || undefined : undefined,
        photo: photos.get(row)?.(),
      }
    }
    const settings: TelegramSettings = {
      welcome,
      builtins: builtinSettings,
      commands: Array.from(commands.children, (row) => ({
        name: normalizeName($<HTMLInputElement>('[name=name]', row).value),
        description: $<HTMLInputElement>('[name=description]', row).value.trim(),
        reply: $<HTMLTextAreaElement>('[name=reply]', row).value.trim(),
        script: $<HTMLTextAreaElement>('[name=script]', row).value.trim() || undefined,
        photo: photos.get(row as HTMLElement)?.(),
      })),
    }
    if (template.value === 'shop') {
      const links = Object.fromEntries(shopLinks.map((key) => [
        key, $<HTMLInputElement>(`[name=${key}]`, shopFields).value.trim(),
      ])) as Pick<TelegramShop, typeof shopLinks[number]>
      settings.shop = {
        ...links, subscription_origin: subscriptionOrigin, trial_hours: hours.valueAsNumber, trial_inbound: access ? "" : legacyInbound,
        access, payments: readPayments(),
        plans: Array.from(plans.children, (element) => {
          const row = element as HTMLElement
          const numbers = Object.fromEntries(planNumbers.map(([key]) => [
            key, $<HTMLInputElement>(`[name=${key}]`, row).valueAsNumber || 0,
          ])) as Pick<TelegramPlan, typeof planNumbers[number][0]>
          return { id: row.dataset.planId!, rub_minor: Math.round($<HTMLInputElement>('[name=rub]', row).valueAsNumber * 100), name: $<HTMLInputElement>('[name=plan_name]', row).value.trim(), ...numbers }
        }),
      }
    }
    return settings
  }

  function updateShop(): void {
    const visible = template.value === 'shop'
    shopFields.hidden = shopFields.disabled = !visible
    for (const row of commonCommands.querySelectorAll<HTMLElement>('[data-shop-command]')) row.hidden = !visible

  }

  template.addEventListener('change', updateShop)
  function syncPlanLimits(parent: HTMLElement): void {
    for (const limit of parent.querySelectorAll<HTMLElement>('[data-legacy-limit]')) {
      limit.hidden = !!access
      $<HTMLInputElement>('input', limit).disabled = !!access
    }
  }

  function updateAccessSummary(): void {
    const count = access?.inbounds.length ?? (legacyInbound ? 1 : 0)
    accessSummary.textContent = count ? i18n.t('standalone.bindings') + ' · ' + count : i18n.t('addons.selectInbound')
    syncPlanLimits(plans)
  }

  accessButton.addEventListener('click', () => {
    void editTelegramAccess(accessDialog, access ?? {
      expires_at: null, traffic_limit: 0, ip_limit: 0, hwid_limit: 0, reset_days: 0,
      inbounds: legacyInbound ? [legacyInbound] : [],
    }, (value) => {
      access = value
      updateAccessSummary()
    })
  })
  addPlan.addEventListener('click', () => {
    const id = Array.from(crypto.getRandomValues(new Uint8Array(12)), (byte) => byte.toString(16).padStart(2, '0')).join('')
    appendPlan({ id, name: '', stars: 100, days: 30, traffic_gib: 0, ip_limit: 0, hwid_limit: 0 }, true)
  })
  plans.addEventListener('click', (event) => {
    const row = (event.target as HTMLElement).closest('[data-remove-plan]')?.closest('.addon-command')
    if (!row) return
    row.remove()
    addPlan.disabled = false
    addPlan.focus()
  })
  addCommand.addEventListener('click', () => appendCommand({ name: '', description: '', reply: '' }, true))
  commands.addEventListener('click', (event) => {
    const row = (event.target as HTMLElement).closest('[data-remove-command]')?.closest('.addon-command')
    if (!row) return
    row.remove()
    addCommand.disabled = false
    addCommand.focus()
  })

  $('[data-preview-button]', form).addEventListener('click', async () => {
    const request = ++previewRequest
    const settings = readSettings()
    const previewText = testCommand.value.trim()
    const buttonLabels = { trial: 'trialLabel', shop: 'shopLabel', support: 'supportLabel' } as const
    const buttonName = settings.shop && (['trial', 'shop', 'support'] as const).find((key) =>
      previewText === (settings.builtins?.[key]?.label || i18n.t('addons.' + buttonLabels[key])))
    const name = buttonName || normalizeName(previewText.split(/\s+/, 1)[0])
    const command = settings.commands.find((entry) => entry.name === name)
    if (command?.script) {
      preview.hidden = false
      preview.textContent = i18n.t('addons.previewRunning')
      try {
        const { reply } = await api.previewTelegramScript(command.script, previewText.startsWith('/') ? previewText : '/' + previewText)
        if (!disposed && request === previewRequest) preview.textContent = reply
      } catch (error) {
        if (!disposed && request === previewRequest) {
          preview.textContent = (error as Error).message + (command.reply ? '\n\n' + command.reply : '')
        }
      }
      return
    }
    const shopReplies: Record<string, string> = settings.shop
      ? { trial: 'trialPreview', shop: settings.shop.plans?.length ? 'shopPreview' : 'emptyShopPreview', support: 'supportPreview' }
      : {}
    let reply = name === 'start' ? settings.welcome
      : name === 'help' ? ['/start', '/help', ...Object.keys(shopReplies).map((command) => '/' + command + (settings.builtins?.[command]?.description ? ' — ' + settings.builtins[command].description : '')), ...settings.commands
        .filter((command) => command.name && command.description)
        .map((command) => `/${command.name} — ${command.description}`)].join('\n')
      : Object.hasOwn(shopReplies, name) ? i18n.t('addons.' + shopReplies[name])
      : command?.reply
    const intro = settings.builtins?.[name]?.reply
    if (!command && intro && reply) reply = intro + '\n\n' + reply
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
      const { settings: saved } = await api.saveTelegramAddon(settings)
      if (disposed) return
      showSettings(saved)
      showResult(i18n.t('addons.saved'))
    } catch (error) {
      if (!disposed) showResult((error as Error).message, true)
    } finally {
      fields.disabled = false
    }
  })

  showSettings(addon.settings)
  setSetupState(addon)
  if (addon.setup_required && addon.bot_username) void waitForBot(addon)
  return () => { disposed = true }
}

function normalizeName(value: string): string {
  return value.trim().replace(/^\//, '').toLowerCase()
}
