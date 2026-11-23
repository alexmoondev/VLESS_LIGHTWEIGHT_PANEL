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
  host: string
  cpu_model?: string
  cpu_cores?: number
  os?: string
}

export interface PanelSettings {
  panel: { name: string; listen: string; admin_username: string }
  xray: { installed: boolean; version: string }
}

export interface Inbound {
  id: number
  port: number
  protocol: string
  tag: string
}
