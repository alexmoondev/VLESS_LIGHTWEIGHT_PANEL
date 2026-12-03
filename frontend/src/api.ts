import type { ClientInput, ClientSnapshot, ExternalInbound, InboundChoice, InboundResponse, IPDashboard, IPGroup, NodeInfo, PanelSettings, PanelSettingsInput, SubscriptionAppearance, XrayConfiguration } from './types'

export interface APIKey {
  id: string
  name: string
  created_at: string
  scope?: 'telegram_trial'
}

export interface Addon {
  id: string
  name: string
  version: string
  ui?: string
}

export interface TelegramCommand {
  name: string
  description: string
  reply: string
  script?: string
  photo?: string
}

export interface TelegramBuiltin {
  label?: string
  description?: string
  reply?: string
  photo?: string
}

export interface TelegramSettings {
  builtins?: Record<string, TelegramBuiltin>
  welcome: string
  commands: TelegramCommand[]
  shop?: TelegramShop
}

export interface TelegramPlan {
  id: string
  name: string
  stars: number
  rub_minor?: number
  days: number
  traffic_gib: number
  ip_limit: number
  hwid_limit: number
}

export interface TelegramAccess {
  expires_at: string | null
  traffic_limit: number
  ip_limit: number
  hwid_limit: number
  reset_days: number
  inbounds: string[]
}

export interface TelegramGateway {
  enabled: boolean
  merchant?: string
  key_id?: string
  secret?: string
  has_secret?: boolean
}

export interface TelegramShop {
  access?: TelegramAccess
  payments?: { stars: boolean, gateways: Record<string, TelegramGateway> }
  plans?: TelegramPlan[]
  trial_inbound: string
  trial_hours: number
  subscription_origin: string
  support_url: string
  privacy_url: string
  terms_url: string
  offer_url: string
}

export type TelegramAddon = Addon & { settings: TelegramSettings, setup_required?: boolean, bot_username?: string }

const inboundPath = (nodeId?: string) => nodeId ? '/api/nodes/' + encodeURIComponent(nodeId) + '/inbounds' : '/api/inbounds'

// Мини-клиент API. Все запросы идут с cookie-сессией (same-origin).
// При 401 broadcast события, на которое подписан роутер.

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      ...init,
    })
  } catch {
    throw new ApiError(0, 'network error')
  }
  if (res.status === 401) {
    window.dispatchEvent(new Event('auth:unauthorized'))
    throw new ApiError(401, 'unauthorized')
  }
  if (!res.ok) {
    const body = await res.json().catch(() => ({}))
    throw new ApiError(res.status, (body as { error?: string }).error ?? `HTTP ${res.status}`)
  }
  return (await res.json()) as T
}

export const api = {
  login: (username: string, password: string) =>
    request<{ username: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ username, password }),
    }),

  logout: () => request<{ ok: boolean }>('/api/auth/logout', { method: 'POST' }),

  me: () => request<{ username: string }>('/api/auth/me'),
  addons: () => request<{ addons: Addon[] }>('/api/addons'),
  telegramAddon: () => request<TelegramAddon>('/api/addons/telegram-bot'),
  setupTelegramAddon: (token: string) => request<TelegramAddon>('/api/addons/telegram-bot/setup', {
    method: 'POST', body: JSON.stringify({ token }),
  }),
  saveTelegramAddon: (settings: TelegramSettings) => request<TelegramAddon>('/api/addons/telegram-bot', {
    method: 'PUT', body: JSON.stringify(settings),
  }),
  previewTelegramScript: (script: string, text: string) => request<{ reply: string }>('/api/addons/telegram-bot/preview', {
    method: 'POST', body: JSON.stringify({ script, text }),
  }),
  listAPIKeys: () => request<{ keys: APIKey[] }>('/api/keys'),
  createAPIKey: (name: string, scope: string) => request<APIKey & { token: string }>('/api/keys', {
    method: 'POST', body: JSON.stringify({ name, scope }),
  }),
  revokeAPIKey: (id: string) => request<{ keys: APIKey[] }>('/api/keys/' + encodeURIComponent(id), { method: 'DELETE' }),
  branding: () => request<{ name: string }>('/api/branding'),
  saveBranding: (name: string) => request<{ name: string }>('/api/branding', {
    method: 'PUT', body: JSON.stringify({ name }),
  }),

  changeCredentials: (currentPassword: string, newUsername?: string, newPassword?: string) =>
    request<{ username: string }>('/api/auth/credentials', {
      method: 'POST',
      body: JSON.stringify({
        current_password: currentPassword,
        new_username: newUsername?.trim() || undefined,
        new_password: newPassword || undefined,
      }),
    }),

  stats: () => request<import('./types').StatsSnapshot>('/api/stats/system'),

  nodes: () => request<{ nodes: NodeInfo[] }>('/api/nodes'),
  setNodePort: (id: string, port: number) => request<{ nodes: NodeInfo[] }>('/api/nodes/' + encodeURIComponent(id) + '/port', {
    method: 'PUT', body: JSON.stringify({ port }),
  }),
  setNodeXHTTPPort: (id: string, tag: string, port: number) => request<{ nodes: NodeInfo[] }>('/api/nodes/' + encodeURIComponent(id) + '/xhttp-port', {
    method: 'PUT', body: JSON.stringify({ tag, port }),
  }),
  addNode: (name: string, origin: string, token: string) => request<{ nodes: NodeInfo[] }>('/api/nodes', {
    method: 'POST', body: JSON.stringify({ name, origin, token }),
  }),
  removeNode: (id: string) => request<{ nodes: NodeInfo[] }>('/api/nodes/' + encodeURIComponent(id), { method: 'DELETE' }),

  inbounds: (nodeId?: string) => request<InboundResponse>(inboundPath(nodeId)),
  inboundSummary: () => request<{ domain: string; choices: InboundChoice[] }>('/api/inbounds?summary'),
  saveInbounds: (config: XrayConfiguration, nodeId?: string) => request<InboundResponse>(inboundPath(nodeId), {
    method: 'PUT', body: JSON.stringify(config),
  }),
  realityKeys: () => request<{ private_key: string; short_id: string }>('/api/inbounds/reality', { method: 'POST' }),
  externalInbounds: () => request<{ entries: ExternalInbound[] }>('/api/inbounds/external'),
  saveExternalInbounds: (entries: ExternalInbound[]) => request<{ entries: ExternalInbound[] }>('/api/inbounds/external', {
    method: 'PUT', body: JSON.stringify({ entries }),
  }),
  importExternal: (source: string) => request<{ links: string[] }>('/api/inbounds/external/import', {
    method: 'POST', body: JSON.stringify({ source }),
  }),

  clients: () => request<ClientSnapshot>('/api/clients'),
  dashboardIPs: (clientId: string) => request<IPDashboard>('/api/dashboard/ips?client=' + encodeURIComponent(clientId)),
  setCountriesBlocked: (clientId: string, countries: string[], blocked: boolean) => request<IPDashboard>(
    '/api/dashboard/country-blocks?client=' + encodeURIComponent(clientId),
    { method: 'PUT', body: JSON.stringify({ countries, blocked }) },
  ),
  blockIPGroup: (clientId: string, group: IPGroup) => request<IPDashboard>(
    '/api/dashboard/ips/' + encodeURIComponent(clientId) + '/block',
    { method: 'PUT', body: JSON.stringify(group) },
  ),
  scanIPGeo: (clientId: string) => request<{ countries: Record<string, string> }>(
    '/api/dashboard/ips/' + encodeURIComponent(clientId) + '/geo', { method: 'POST' },
  ),
  setIPBlocked: (ip: string, blocked: boolean) => request<ClientSnapshot>('/api/clients/blocked-ip', {
    method: 'PUT', body: JSON.stringify({ ip, blocked }),
  }),
  saveClient: (client: ClientInput, id?: string) => request<ClientSnapshot>(
    id ? '/api/clients/' + encodeURIComponent(id) : '/api/clients',
    { method: id ? 'PUT' : 'POST', body: JSON.stringify(client) },
  ),
  removeClient: (id: string) => request<ClientSnapshot>('/api/clients/' + encodeURIComponent(id), { method: 'DELETE' }),
  resetClient: (id: string, kind: 'traffic' | 'devices') => request<ClientSnapshot>(
    '/api/clients/' + encodeURIComponent(id) + '/reset-' + kind, { method: 'POST' },
  ),

  settings: () => request<PanelSettings>('/api/settings'),
  setPanelPort: (port: number) => request<{ port: number; restart?: boolean }>('/api/settings/port', {
    method: 'PUT', body: JSON.stringify({ port }),
  }),
  selfSNI: () => request<{ html: string; custom: boolean }>('/api/settings/self-sni'),
  saveSelfSNI: (html: string) => request<{ html: string; custom: boolean }>('/api/settings/self-sni', {
    method: 'PUT', body: JSON.stringify({ html }),
  }),
  subscriptionAppearance: () => request<SubscriptionAppearance>('/api/settings/subscription'),
  saveSubscriptionAppearance: (settings: SubscriptionAppearance) => request<SubscriptionAppearance>('/api/settings/subscription', {
    method: 'PUT', body: JSON.stringify(settings),
  }),
  restartPanel: () => request('/api/settings/restart', {method: 'POST'}),
  saveSettings: (settings: PanelSettingsInput) => request<PanelSettings>('/api/settings', {
    method: 'PUT', body: JSON.stringify(settings),
  }),
}
