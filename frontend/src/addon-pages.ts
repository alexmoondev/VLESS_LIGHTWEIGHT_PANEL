import { api, ApiError } from './api'
import { i18n } from './i18n'

export const addonPages = [{
  id: 'telegram-bot',
  path: '/addons/telegram-bot',
  title: 'addons.telegram',
  navTitle: 'addons.telegramNav',
  async load() {
    try {
      const { settings } = await api.telegramAddon()
      const { renderTelegramAddon } = await import('./pages/telegram-addon')
      return (el: HTMLElement) => renderTelegramAddon(el, settings)
    } catch (error) {
      if (error instanceof ApiError && error.status === 404) {
        return (el: HTMLElement) => { el.textContent = i18n.t('addons.notInstalled') }
      }
      throw error
    }
  },
}]
