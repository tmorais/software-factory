// Types of the /v1 read model the console consumes (internal/api/readmodel.go, internal/playbook/types.go).
// The server is the source of truth; api.ts checks the fields the console reads at runtime.

export interface RunInfo {
  workflow_id: string;
  run_id: string;
  status: string;
  start_time: string;
}

export interface Summary {
  id: string;
  repo: string;
  work_class: string;
  autonomy_level: string;
  status: string;
  run_id?: string;
  updated_at: string;
  budget_max_usd: number;
  temporal?: RunInfo;
}

export interface ListPage {
  items: Summary[];
  next_cursor?: string;
  temporal_visibility: string;
}

export interface RunState {
  status: string;
  reason?: string;
  spent_usd: number;
  autofixes: number;
  branch?: string;
  pr_number?: number;
  head_sha?: string;
  risk?: string;
  approver?: string;
  decision?: { by: string; approve: boolean; head_sha: string; proof_ref?: string };
  merge_sha?: string;
}

export interface WorkOrderRecord {
  temporal_url?: string;
  jaeger_url?: string;
  work_order: {
    id: string;
    tenant?: { org: string; team: string; project: string };
    target: { repo: string; base_branch: string };
    work_class: string;
    autonomy_level: string;
    intent_ref?: string;
    policy: { risk_ceiling: string; budget: { max_usd: number; tier?: string }; forbidden_paths?: string[] };
    plan?: { verification_command?: string };
    provenance: { requested_by: string; principal: string };
    created_at: string;
  };
  status: string;
  run_id?: string;
  updated_at: string;
  run?: RunState;
  queue?: { state: "waiting" | "landing"; position?: number; wait_ms?: number; slot_wait_ms?: number; held_ms?: number };
}

export interface AgentData {
  disabled: boolean;
  degraded: boolean;
  truncated: boolean;
  invocations: {
    model: string;
    input: number | null;
    output: number | null;
    count: number | null;
    tools: string[];
    trace: string;
  }[];
}

export interface TimelineEvent {
  type: string;
  sha?: string;
  at: string;
  attrs?: Record<string, string>;
}

export interface Timeline {
  work_order_id: string;
  events: TimelineEvent[];
  source: string;
}

/** One kill flag. An `error` means the state is unknown, which is treated as killed (invariant 3). */
export interface KillFlag {
  killed: boolean;
  error?: string;
}

export interface KillState extends KillFlag {
  work_class: string;
  reason?: string;
}

export interface Component {
  name: string;
  ok: boolean;
  detail?: string;
}

export interface System {
  checked_at?: string;
  temporal_ui?: string;
  kill_switch: KillState[];
  /** Not a work class. Absent means unknown, which is treated as killed (spec 218). */
  self_hosting_kill?: KillFlag;
  components: Component[];
}

/** GET /v1/stats (internal/api/stats.go). A null figure is unknown; 0 is a measured zero. */
export interface Rate {
  value: number | null;
  sample: number;
  reason: string;
}

export interface Stats {
  window: string;
  since: string;
  until: string;
  total: number;
  truncated: boolean;
  by_status: Record<string, number>;
  by_work_class: Record<string, number>;
  terminal: number;
  land_rate: Rate;
  auto_fix_rate: Rate;
  duration: { p50: number | null; p90: number | null; sample: number; reason: string };
  spend: { agent_usd: number | null; sample: number; reason: string };
}
