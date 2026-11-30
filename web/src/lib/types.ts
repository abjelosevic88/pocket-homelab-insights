export interface User { id: number; email: string; name: string; role: 'admin' | 'member'; created_at: string }
export interface APIToken { id: number; user_id: number; name: string; prefix: string; last_used_at: string | null; created_at: string }

export interface Settings {
  title: string
  date_format: string
  time_format: string
  week_start: number
  nightly_pull: boolean
  car_categories: number[]
  pull_window_start: number
  pull_window_hours: number
  pull_max_bytes: number
  notify_url: string
  notify_format: string
  notify_configured: boolean
  setup_complete: boolean
  base_url: string
  core_configured: boolean
  core_registered: boolean
}

export type SourceState = 'never' | 'complete' | 'missing' | 'revoked' | 'running'

export interface Pull {
  id: number; app: string; trigger: string; started_at: string; finished_at: string; state: SourceState | 'running'; reason: string
  bytes: number; records: number; dropped: number; truncated: boolean; date_min: string; date_max: string; schema: string; snapshot_id: number | null
}

export interface Snapshot { id: number; app: string; pull_id: number; day: string; records: number; date_min: string; date_max: string; schema: string; published_at: string; compacted_at: string }

export interface Source {
  app: string; name: string; reason: string; state: SourceState; detail: string; hidden: boolean; hidden_reason: string
  snapshot_id: number | null; last_pull_at: string; last_complete_at: string; next_pull_at: string; demo: boolean
  readable: boolean; why?: string; snapshot?: Snapshot; inspection?: { verdict: 'clean' | 'forbidden'; at: string }; last_pull?: Pull
}

export interface Notice { id: number; app: string; kind: string; text: string; created_at: string; read: boolean }

export interface Line {
  key: string; app: 'garage' | 'money'; record_id: string; date: string; title: string; detail: string; vehicle: string; kind: string
  amount: number; original?: string; url: string; note?: string; with?: Line[]
}
export interface Pair { key: string; garage: Line; money: Line; amount: number; outcome: '' | 'same' | 'separate' }
export interface Month { month: string; confirmed: number; unresolved: number }
export interface Group { name: string; amount: number; count: number }
export interface CarView {
  currency: string; from: string; to: string; confirmed: number; unresolved: number; left_out: number
  lines: Line[]; pending: Pair[]; decided: Pair[]; excluded: Line[]; months: Month[]; by_vehicle: Group[]; by_kind: Group[]
  parts: { garage_and_money: number; garage_only: number; money_only: number; same_by_review: number }
  car_categories: { id: number; name: string; chosen: boolean }[]
}
export interface Stamp { app: string; name: string; state: string; detail?: string; as_of: string; stale: boolean; demo?: boolean; snapshot: number }
export interface Blocked { app: string; name: string; why: string }
export interface CarResponse { available: boolean; blocked?: Blocked[]; sources: Stamp[] | null; view?: CarView; categories?: { id: number; parent_id: number; name: string; kind: string }[] }

export interface Coverage {
  from: string; to: string; dates: string[]
  apps: { app: string; name: string; state: string; why?: string; counts: number[]; days: ('records' | 'zero' | 'stale' | 'hidden')[]; upto: string }[]
}

export interface Inspection {
  verdict: 'clean' | 'forbidden'; at: string
  report: { verdict: string; bytes: number; note: string; paths: { path: string; kind: string; count: number; max_len?: number; kept: boolean }[]; flags: { path: string; reason: string; len: number }[] }
}
