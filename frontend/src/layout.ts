import { i18n } from './i18n'
import { icons } from './icons'
import { addonNavigation } from './addon-pages'
import { api, type Addon } from './api'
import { esc, $ } from './util'
import { panelName } from './branding'

export interface Shell {
  content: HTMLElement
  showAddons: (addons: Addon[]) => void
  destroy: () => void
}

interface NavItem {
  path: string
  key: string
  icon: (s?: number) => string
}

const navItems: NavItem[] = [
  { path: '/', key: 'nav.dashboard', icon: icons.dashboard },
  { path: '/nodes', key: 'nav.nodes', icon: icons.nodes },
  { path: '/inbounds', key: 'nav.inbounds', icon: icons.inbounds },
  { path: '/clients', key: 'nav.clients', icon: icons.clients },
  { path: '/subscription', key: 'custom.subscription', icon: icons.clients },
  { path: '/self-sni', key: 'custom.selfSNI', icon: icons.inbounds },
  { path: '/geo', key: 'ipDash.menu', icon: icons.nodes },
  { path: '/addons', key: 'addons.title', icon: icons.addons },
  { path: '/settings', key: 'nav.settings', icon: icons.settings },
]

// buildShell рисует каркас (сайдбар + область контента) в root
// и возвращает контейнер для текущей страницы.
export function buildShell(root: HTMLElement, currentPath: string, username: string): Shell {
  root.innerHTML = `
    <div class="shell">
      <aside class="sidebar">
        <div class="brand">
          <span class="brand-logo">${icons.nodes(22)}</span>
          <span class="brand-name" data-panel-brand>${esc(panelName())}</span>
        </div>
        <nav class="nav">
          ${navItems
            .map(
              (item) => `
            <a class="nav-link${item.path === currentPath ? ' active' : ''}" href="#${item.path}">
              ${item.icon()}
              <span>${esc(i18n.t(item.key))}</span>
            </a>`,
            )
            .join('')}
        </nav>
        <div class="sidebar-footer">
          <button class="btn ghost small" id="lang-toggle" title="${esc(i18n.t('common.language'))}">
            ${i18n.lang.toUpperCase()}
          </button>
          <div class="user-chip" title="${esc(username)}">${icons.clients(16)}<span>${esc(username)}</span></div>
          <button class="btn ghost small" id="logout-btn" title="${esc(i18n.t('common.logout'))}">
            ${icons.logout(16)}
          </button>
        </div>
      </aside>
      <main class="main" id="page-content"></main>
    </div>`

  $('#lang-toggle', root).addEventListener('click', () => i18n.toggle())
  $('#logout-btn', root).addEventListener('click', async () => {
    try {
      await api.logout()
    } finally {
      window.dispatchEvent(new Event('auth:logout'))
    }
  })

  const settingsLink = $('.nav-link[href="#/settings"]', root)
  return {
    content: $('#page-content', root),
    showAddons: (addons) => {
      for (const addon of addons) {
        const page = addonNavigation(addon)
        if (!page) continue
        const active = page.path === currentPath
        settingsLink.insertAdjacentHTML('beforebegin', `
          <a class="nav-link${active ? ' active' : ''}" href="#${esc(page.path)}"${active ? ' aria-current="page"' : ''}>
            ${icons.addons()} <span>${esc(page.navTitle)}</span>
          </a>`)
      }
    },
    destroy: () => {},
  }
}
