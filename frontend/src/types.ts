// Типы данных, приходящие с бэкенда.

export interface Sample {
  time: number // unix ms
  cpu: number // %
  mem_used: number
  mem_total: number
  mem_percent: number
  swap_used: number
  swap_total: number
  swap_percent: number
  rx_rate: number // байт/с
  tx_rate: number // байт/с
}

export interface StatsSnapshot {
  current: Sample
  history: Sample[]
  cpu_model: string
  cpu_cores: number
  hostname: string
  os_name: string
  total_rx: number
  total_tx: number
}

export interface NodeInfo {
  id: string
  name: string
  type: string
  status: string
  error?: string
  host: string
  cpu_model?: string
  cpu_cores?: number
  os?: string
  inbound_count?: number
}

export interface PanelSettings {
  panel: PanelSettingsInput & { name: string; listen: string; admin_username: string; https_active: boolean; public_port?: number }
  xray: CoreStatus
}

export interface PanelSettingsInput {
  domain: string
  certificate_path: string
  private_key_path: string
  rotate_uid: boolean
  domain_only: boolean
  direct_https: boolean
}

export interface Inbound {
  panelManaged?: boolean
  port: number
  protocol: string
  tag: string
}

export interface InboundChoice extends Inbound {
  key: string
  node_name?: string
}

export interface CoreStatus {
  installed: boolean
  version: string
  state: string
  error?: string
}

export interface XrayConfiguration {
  config: XrayConfig
  profiles: Record<string, { sni: string; fingerprint: string }>
}

export interface XrayConfig {
  inbounds: XrayInbound[]
  [key: string]: unknown
}

export interface XrayInbound extends Inbound {
  listen?: string
  settings?: { decryption?: string; [key: string]: unknown }
  streamSettings?: {
    network?: string
    security?: string
    xhttpSettings?: { path?: string; host?: string; mode?: string; [key: string]: unknown }
    realitySettings?: {
      target?: string; dest?: string; privateKey?: string; shortIds?: string[]; serverNames?: string[]
      [key: string]: unknown
    }
    [key: string]: unknown
  }
  [key: string]: unknown
}

export interface InboundResponse extends XrayConfiguration {
  inbounds: Inbound[]
  core: CoreStatus
}

export interface ClientInput {
  name: string
  subscription_title?: string
  traffic_limit: number
  ip_limit: number
  hwid_limit: number
  expires_at: string | null
  reset_days: number
  inbounds: string[]
}

export interface SubscriptionAppearance {
  title: string
  description: string
  accent: string
  support_url: string
}

export interface ExternalInbound {
  id?: string
  name: string
  links: string[]
}

export interface Client extends ClientInput {
  online_ips: string[]
  ip_count: number
  id: string
  status: string
  traffic: number
  reset_at?: string
  device_count: number
  subscription: string
}

export interface ClientSnapshot {
  clients: Client[]
  blocked_ips: string[]
}

export interface IPGroup {
  prefix: string
  addresses: string[]
}

export interface IPDashboard {
  country_codes: string[]
  blocked_countries: string[]
  clients: { id: string; name: string; ip_count: number; online_count: number }[]
  client_id: string
  rows: { address: string; online: boolean }[]
  groups: IPGroup[]
}
