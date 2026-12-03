import type { TelegramAccess } from '../api'
import { api } from '../api'
import { i18n } from '../i18n'
import { $, esc } from '../util'
import { localDate, numberField } from './clients'

const GiB = 1024 ** 3

export async function editTelegramAccess(dialog: HTMLDialogElement, access: TelegramAccess, save: (value: TelegramAccess) => void): Promise<void> {
  const t = (key: string) => esc(i18n.t('standalone.' + key))
  dialog.innerHTML = `
    <form>
      <h2>${esc(i18n.t('addons.subscriptionSettings'))}</h2>
      <div class="standalone-fields">
        <label class="field"><span>${t('expires')}</span><input name="expires" type="datetime-local" value="${localDate(access.expires_at)}"></label>
        ${numberField('trafficLimit', access.traffic_limit / GiB, 'any', '1000000')}
        ${numberField('ipLimit', access.ip_limit, '1', '1000')}
        ${numberField('hwidLimit', access.hwid_limit, '1', '1000')}
        ${numberField('resetDays', access.reset_days, '1', '3650')}
      </div>
      <p class="muted small">${t('limitsHint')}</p>
      <fieldset class="standalone-bindings">
        <legend>${t('bindings')}</legend>
        <div data-bindings role="status">${esc(i18n.t('common.loading'))}</div>
      </fieldset>
      <div class="standalone-actions">
        <button class="btn primary" type="submit" disabled>${t('save')}</button>
        <button class="btn ghost" type="button" data-cancel>${t('cancel')}</button>
      </div>
      <p class="standalone-error" role="status" hidden></p>
    </form>`
  const form = $<HTMLFormElement>('form', dialog)
  const status = $('[role=status].standalone-error', form)
  $('[data-cancel]', form).addEventListener('click', () => dialog.close())
  dialog.showModal()
  try {
    const { choices } = await api.inboundSummary()
    if (!dialog.isConnected || !dialog.open || !form.isConnected) return
    const bindings = $('[data-bindings]', form)
    const listed = choices.filter((choice) => choice.protocol !== 'external')
    bindings.innerHTML = listed.map((inbound) => `<label>
      <input type="checkbox" name="inbounds" value="${esc(inbound.key)}" ${access.inbounds.includes(inbound.key) ? 'checked' : ''}>
      <span>${esc([inbound.node_name, inbound.tag, inbound.port].filter(Boolean).join(' · '))}</span>
    </label>`).join('')
    if (!listed.length) bindings.textContent = i18n.t('addons.selectInbound')
    $<HTMLButtonElement>('[type=submit]', form).disabled = !listed.length
    form.addEventListener('submit', (event) => {
      event.preventDefault()
      const data = new FormData(form)
      const inbounds = data.getAll('inbounds').map(String)
      if (!inbounds.length) {
        status.textContent = i18n.t('addons.selectInbound')
        status.hidden = false
        return
      }
      const expires = String(data.get('expires') ?? '')
      save({
        inbounds,
        expires_at: expires ? new Date(expires).toISOString() : null,
        traffic_limit: Math.round(Number(data.get('trafficLimit')) * GiB),
        ip_limit: Number(data.get('ipLimit')),
        hwid_limit: Number(data.get('hwidLimit')),
        reset_days: Number(data.get('resetDays')),
      })
      dialog.close()
    })
  } catch (error) {
    status.textContent = (error as Error).message
    status.hidden = false
  }
}
