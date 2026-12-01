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

// ---- stage 2: readiness, counting rules, project economics, timeline ----

export interface ReadinessItem { ok: boolean; need: boolean; text: string }
export interface Readiness { id: string; name: string; path: string; state: 'ready' | 'thin' | 'not_ready'; missing?: string; items: ReadinessItem[]; from?: string; to?: string; days: number }

export interface Rule { id: string; name: string; view: string; grain: string; date: string; currency: string; trace: string; joins: string; confirmed: string; unresolved: string; left_out: string; reads: string[] }

export interface WorkLine { key: string; app: 'time' | 'invoicing'; date: string; title: string; detail: string; client: string; project: string; minutes: number; billed?: string; url: string; note?: string; with?: WorkLine[] }
export interface WorkPair { key: string; time: WorkLine; invoicing: WorkLine; minutes: number; outcome: '' | 'same' | 'separate' }
export interface InvoiceLine { key: string; number: string; date: string; client: string; status: string; net: number; gross: number; paid: number; original?: string; minutes: number; sessions: number; rate: number; url: string; note?: string }
export interface ClientRow { key: string; name: string; url: string; no_client?: boolean; minutes: number; billed_minutes: number; unbilled_minutes: number; invoiced: number; gross: number; paid: number; invoices: number; sessions: number; rate: number; rate_minutes: number; projects: { name: string; minutes: number }[] }
export interface WorkMonth { month: string; minutes: number; unresolved: number; invoiced: number; paid: number }
export interface ProjectRow { record_id: string; project_id: number; name: string; time_client: string; billable: boolean; archived: boolean; path: string; chosen: string; suggested: string; suggested_why: string; minutes: number; sessions: number; client: string }
export interface ProjectView {
  currency: string; from: string; to: string
  minutes: number; unresolved_minutes: number; billed_minutes: number; unbilled_minutes: number
  invoiced: number; gross: number; paid: number; outstanding: number; rate: number; rate_minutes: number; rate_invoiced: number
  left_out: number; other_minutes: number; other_sessions: number
  clients: ClientRow[]; invoices: InvoiceLine[]; lines: WorkLine[]; pending: WorkPair[]; decided: WorkPair[]; excluded: WorkLine[]; excluded_invoices: InvoiceLine[]
  months: WorkMonth[]; projects: ProjectRow[]
  parts: { in_both: number; invoicing_only: number; time_only: number; same_by_review: number }
}
export interface ProjectResponse { available: boolean; readiness: Readiness; blocked?: Blocked[]; sources: Stamp[]; view?: ProjectView; rules: Rule[]; tier: string; all_clients?: { record_id: string; name: string; archived: boolean }[] }

export interface TimelineItem { key: string; app: string; record_id: string; date: string; ts: string; title: string; detail: string; kind: string; amount: number | null; currency: string; minutes: number | null; url: string; group_key: string; with?: TimelineItem[] }
export interface TimelineResponse { available: boolean; from: string; to: string; readiness: Readiness; tier: string; days?: { date: string; items: TimelineItem[] }[]; counts?: Record<string, number>; things?: number; blocked?: Blocked[] }

export interface CheckResult { kind: string; col?: string; where?: string; of?: string; warn?: boolean; doc: string; ok: boolean; bad: number; detail?: string }
export interface StepResult { name: string; layer: string; doc?: string; reads?: string[]; state: string; rows: number; ms: number; error?: string; checks: CheckResult[]; tier: string; apps: string[] }
export interface ModelsResponse { run: { id: number; state: string; started_at: string; finished_at: string; fingerprint: string }; version: string; ok: boolean; ms: number; sources: StepResult[]; steps: StepResult[]; failures: string[] | null; apps: Record<string, boolean> }

export interface PrivacyResponse { apps: { app: string; name: string; tier: string; default: string }[]; views: { name: string; tier: string }[]; never: string[]; meaning: Record<string, string>; note: string }

export interface Change { id: number; app: string; pull_id: number; day: string; added: number; deleted: number; total: number; added_ids: string[]; deleted_ids: string[]; at: string }
export interface StorageResponse { used: number; cap: number; apps: { app: string; name: string; bytes: number; snapshots: Snapshot[] }[]; changes: Change[]; retention: { daily_days: number; monthly_months: number; change_days: number; compaction: string } }
