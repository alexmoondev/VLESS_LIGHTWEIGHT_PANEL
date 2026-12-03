import { api, ApiError, type Addon } from './api'
import { i18n } from './i18n'

const builtinPages = [{
  id: 'telegram-bot',
  path: '/addons/telegram-bot',
  title: 'addons.telegram',
  navTitle: 'addons.telegramNav',
  async load() {
    try {
      const addon = await api.telegramAddon()
      const { renderTelegramAddon } = await import('./pages/telegram-addon')
      return (el: HTMLElement) => renderTelegramAddon(el, addon)
    } catch (error) {
      if (error instanceof ApiError && error.status === 404) {
        return (el: HTMLElement) => { el.textContent = i18n.t('addons.notInstalled') }
      }
      throw error
    }
  },
}]

export function addonNavigation(addon: Addon) {
  const page = builtinPages.find(({ id }) => id === addon.id)
  if (page) {
    return { path: page.path, title: i18n.t(page.title), navTitle: i18n.t(page.navTitle) }
  }
  if (addon.ui !== 'html') return
  return { path: '/addons/' + encodeURIComponent(addon.id), title: addon.name, navTitle: addon.name }
}

export async function loadAddonPage(path: string, catalog: Promise<Addon[]>) {
  const builtin = builtinPages.find((page) => page.path === path)
  if (builtin) return builtin.load()
  const addon = (await catalog).find((entry) => addonNavigation(entry)?.path === path)
  return (el: HTMLElement) => {
    if (!addon) {
      el.textContent = i18n.t('addons.notInstalled')
      return
    }
    const frame = document.createElement('iframe')
    frame.title = addon.name
    frame.className = 'addon-frame'
    frame.sandbox.add('allow-scripts')
    frame.referrerPolicy = 'no-referrer'
    frame.src = '/api/addons/' + encodeURIComponent(addon.id) + '/page'
    el.replaceChildren(frame)
  }
}
