import type { TelegramGateway, TelegramShop } from '../api'
import { i18n } from '../i18n'
import { $, esc } from '../util'

const gateways = [
  { id: 'cispay', name: 'cisPay', merchant: 'Shop ID', docs: 'https://cispay.app/developers' },
  { id: 'rollypay', name: 'RollyPay', docs: 'https://docs.rollypay.io/' },
  { id: 'platega', name: 'Platega', merchant: 'Merchant ID', docs: 'https://docs.platega.com/' },
  { id: 'shiftpay', name: 'ShiftPay', merchant: 'Project ID', key: 'Key ID', docs: 'https://shiftpay.cc/docs' },
  { id: 'anore', name: 'anore', merchant: 'Shop ID', docs: 'https://anore.cc/docs' },
  { id: 'lava', name: 'Lava.ru', merchant: 'Shop ID', docs: 'https://developer.lava.ru/' },
  { id: 'yookassa', name: 'ЮKassa', merchant: 'Shop ID', docs: 'https://yookassa.ru/developers' },
]

export function renderTelegramPayments(container: HTMLElement, saved?: TelegramShop['payments']): () => NonNullable<TelegramShop['payments']> {
  const t = (key: string) => esc(i18n.t('addons.' + key))
  container.innerHTML = `
    <h3>${t('paymentMethods')}</h3>
    <ul class="addon-commands addon-payment-list">
      <li class="addon-command"><label class="telegram-payment-toggle"><input data-stars type="checkbox" ${saved?.stars !== false ? 'checked' : ''}> Telegram Stars</label></li>
      ${gateways.map(({ id, name, merchant, key, docs }) => `
      <li class="addon-command" data-provider="${id}">
        <label class="telegram-payment-toggle"><input data-enabled type="checkbox"> ${name}</label>
        <div class="standalone-fields" data-credentials>
          ${merchant ? `<label class="field"><span>${merchant}</span><input data-merchant maxlength="512" autocomplete="off"></label>` : ''}
          ${key ? `<label class="field"><span>${key}</span><input data-key maxlength="512" autocomplete="off"></label>` : ''}
          <label class="field"><span>${t('gatewaySecret')}</span><input data-secret type="password" maxlength="512" autocomplete="new-password"></label>
          <a href="${docs}" target="_blank" rel="noopener noreferrer">${t('gatewayDocs')}</a>
        </div>
      </li>`).join('')}</ul>`
  const readers = gateways.map(({ id, merchant, key }) => {
    const row = $(`[data-provider=${id}]`, container)
    const enabled = $<HTMLInputElement>('[data-enabled]', row)
    const secret = $<HTMLInputElement>('[data-secret]', row)
    const merchantInput = merchant ? $<HTMLInputElement>('[data-merchant]', row) : null
    const keyInput = key ? $<HTMLInputElement>('[data-key]', row) : null
    const prior = saved?.gateways?.[id]
    enabled.checked = !!prior?.enabled
    if (merchantInput) merchantInput.value = prior?.merchant ?? ''
    if (keyInput) keyInput.value = prior?.key_id ?? ''
    if (prior?.has_secret) secret.placeholder = i18n.t('addons.gatewaySecretSaved')
    const credentials = $('[data-credentials]', row)
    const refresh = () => {
      credentials.hidden = !enabled.checked
      secret.required = enabled.checked && !(prior?.has_secret && (merchantInput?.value.trim() || '') === (prior.merchant || '') &&
        (keyInput?.value.trim() || '') === (prior.key_id || ''))
      if (merchantInput) merchantInput.required = enabled.checked && id !== 'anore'
      if (keyInput) keyInput.required = enabled.checked
    }
    row.addEventListener('change', refresh)
    row.addEventListener('input', refresh)
    refresh()
    return () => {
      const gateway: TelegramGateway = {
        enabled: enabled.checked, merchant: merchantInput?.value.trim(), key_id: keyInput?.value.trim(),
        secret: secret.value.trim() || undefined,
      }
      return [id, gateway] as const
    }
  })
  return () => ({ stars: $<HTMLInputElement>('[data-stars]', container).checked, gateways: Object.fromEntries(readers.map((read) => read())) })
}
