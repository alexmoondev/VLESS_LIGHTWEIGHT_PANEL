import { loadAddonPage } from './addon-pages'
import { api, type Addon } from './api'
import { i18n } from './i18n'
import { buildShell } from './layout'
import { renderLogin } from './pages/login'
import { renderDashboard } from './pages/dashboard'
import { renderIPDashboard } from './pages/dashboard-ips'
import { renderNodes } from './pages/nodes'
import { renderInbounds } from './pages/inbounds'
import { renderClients } from './pages/clients'
import { renderSettings } from './pages/settings'
import { renderSelfSNI, renderSubscriptionAppearance } from './pages/presentation'
import { renderExternalInbounds } from './pages/external'
import { setPanelName } from './branding'

const app = document.getElementById('app')!

type PageRender = (el: HTMLElement) => void | (() => void)

function lazyPage(load: () => Promise<PageRender>): PageRender {
  return (el) => {
    let active = true
    let dispose: void | (() => void)
    el.textContent = i18n.t('common.loading')
    void load().then((renderPage) => {
      if (active) dispose = renderPage(el)
    }).catch(() => {
      if (active) el.textContent = i18n.t('addons.loadError')
    })
    return () => {
      active = false
      dispose?.()
    }
  }
}

const pages: Record<string, PageRender> = {
  '/': renderDashboard,
  '/geo': (el) => {
    const card = document.createElement('section')
    card.className = 'card dash-ips'
    el.append(card)
    return renderIPDashboard(card)
  },
  '/nodes': renderNodes,
  '/inbounds': renderInbounds,
  '/clients': renderClients,
  '/subscription': renderSubscriptionAppearance,
  '/self-sni': renderSelfSNI,
  '/inbounds/external': renderExternalInbounds,
  '/settings': renderSettings,
}

let authed: boolean | null = null
let username = ''
let cleanup: (() => void) | null = null
let renderSeq = 0
let addonCatalog: Promise<Addon[]> | undefined

function loadAddonCatalog(refresh: boolean): Promise<Addon[]> {
  if (addonCatalog && !refresh) return addonCatalog
  const pending = api.addons().then(({ addons }) => addons)
  addonCatalog = pending
  void pending.catch(() => {
    if (addonCatalog === pending) addonCatalog = undefined
  })
  return pending
}

function currentPath(): string {
  const h = location.hash.replace(/^#/, '')
  return h === '' || !h.startsWith('/') ? '/' : h
}

export function navigate(path: string): void {
  if (currentPath() === path) render()
  else location.hash = '#' + path
}

async function render(): Promise<void> {
  const seq = ++renderSeq
  const path = currentPath()
  cleanup?.()
  cleanup = null

  // Страница входа
  if (path === '/login') {
    if (authed) {
      navigate('/')
      return
    }
    app.innerHTML = ''
    app.className = 'login-root'
    const destroy = renderLogin(app, () => {
      authed = true
      navigate('/')
    })
    cleanup = typeof destroy === 'function' ? destroy : null
    return
  }

  // Защищённые страницы: проверяем сессию один раз
  if (authed === null) {
    try {
      const me = await api.me()
      authed = true
      username = me.username
    } catch {
      authed = false
    }
    if (seq !== renderSeq) return // пока проверяли — уже ушли на другой роут
  }
  if (!authed) {
    navigate('/login')
    return
  }

  const [page, query] = path.split('?', 2)
  const nodeId = new URLSearchParams(query).get('node') ?? undefined
  const addonPage = /^\/addons\/[a-z0-9][a-z0-9-]{0,62}$/.test(page)
  const catalog = loadAddonCatalog(page === '/addons' || addonPage)
  const renderPage = page === '/inbounds'
    ? (el: HTMLElement) => renderInbounds(el, nodeId)
    : page === '/addons'
      ? lazyPage(async () => {
        const { renderAddons } = await import('./pages/addons')
        return (el) => renderAddons(el, catalog)
      })
      : addonPage ? lazyPage(() => loadAddonPage(page, catalog)) : pages[page] ?? renderDashboard
  app.className = ''
  app.innerHTML = ''
  const shell = buildShell(app, page === '/inbounds/external' ? '/inbounds' : page, username || 'admin')
  void catalog.then((addons) => {
    if (seq === renderSeq) shell.showAddons(addons)
  }).catch(() => {})
  const pageCleanup = renderPage(shell.content)
  cleanup = () => {
    shell.destroy()
    if (typeof pageCleanup === 'function') pageCleanup()
  }
}

// Перерисовать всё (например, при смене языка).
export function rerender(): void {
  render()
}

async function doLogout(): Promise<void> {
  authed = null
  username = ''
  addonCatalog = undefined
  navigate('/login')
}

window.addEventListener('hashchange', render)
window.addEventListener('i18n:change', rerender)
window.addEventListener('auth:unauthorized', () => {
  if (authed !== false) {
    authed = false
    addonCatalog = undefined
    navigate('/login')
  }
})
window.addEventListener('auth:logout', doLogout)

// Обновить закэшированное имя пользователя (после смены учётных данных).
window.addEventListener('auth:username', (e) => {
  const detail = (e as CustomEvent<string>).detail
  if (detail) {
    username = detail
    rerender()
  }
})

// Первый рендер
render()
void api.branding().then(({ name }) => setPanelName(name)).catch(() => {})

// Экспортируем для страниц, которым нужно имя пользователя
export function getUsername(): string {
  return username || i18n.t('brand')
}
