// Landing policy of the policy gate (ADR-0003, ADR-0018). Single source of truth for both
// profiles: `local` evaluates these files in process (Cedar Go); `aws` loads the same files into
// Amazon Verified Permissions / AgentCore Policy. Default is deny; the gate maps the outcome:
//   - a forbid fired            -> deny          (nobody may land this commit)
//   - a permit fired, no forbid -> allow-land    (green lane, no human)
//   - neither                   -> require-human (a human decides)
// Ceilings are NOT numbers in this file: charter.go (workorder.MaxAutonomy) is the source and is
// passed in as resource.max_autonomy_rank. Ranks: autonomy A0..A4 = 0..4, risk low/medium/high = 0..2.

// Green lane (invariant 5): autonomy >= A3, assessed risk low, within the Work Order's risk ceiling,
// and the autonomy level within the work class's charter ceiling.
@id("green-lane")
permit (
  principal == Factory::Approver::"green-lane",
  action == Factory::Action::"approve_land",
  resource
) when {
  resource.autonomy_rank >= 3 &&
  resource.autonomy_rank <= resource.max_autonomy_rank &&
  resource.risk_rank == 0 &&
  resource.risk_rank <= resource.risk_ceiling_rank
};

// Invariant 7: the agent never touches forbidden_paths.
@id("forbidden-paths")
forbid (
  principal,
  action == Factory::Action::"approve_land",
  resource
) when { resource.forbidden_hit_count > 0 };

// Invariant 7: the agent never weakens tests (deleted/shrunk test files, removed tests, skip markers).
@id("tests-weakened")
forbid (
  principal,
  action == Factory::Action::"approve_land",
  resource
) when { resource.tests_weakened_count > 0 };

// Invariant 7: the agent never changes how the change is verified (CI/verification definitions).
@id("verification-changed")
forbid (
  principal,
  action == Factory::Action::"approve_land",
  resource
) when { resource.verification_changed };
