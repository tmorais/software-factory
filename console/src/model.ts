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
  merge_sha?: string;
}

export interface WorkOrderRecord {
  work_order: {
    id: string;
    target: { repo: string; base_branch: string };
    work_class: string;
    autonomy_level: string;
    intent_ref?: string;
    policy: { risk_ceiling: string; budget: { max_usd: number } };
    provenance: { requested_by: string; principal: string };
    created_at: string;
  };
  status: string;
  run_id?: string;
  updated_at: string;
  run?: RunState;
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

export interface KillState {
  work_class: string;
  killed: boolean;
  reason?: string;
  error?: string;
}

export interface Component {
  name: string;
  ok: boolean;
  detail?: string;
}

export interface System {
  kill_switch: KillState[];
  components: Component[];
}
