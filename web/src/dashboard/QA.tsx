import { useEffect, useState } from "react";
import {
  ArrowRight,
  Check,
  CheckCircle2,
  Clock3,
  Copy,
  Play,
  RefreshCw,
  RotateCcw,
  XCircle,
} from "lucide-react";
import {
  demoPlan,
  type DashboardAPI,
  type Environment,
  type ResetHistory,
  type ResetInputs,
  type ResetRun,
  type ScenarioInfo,
  type Selection,
} from "./data";
import "./qa.css";

export function readRunLink() {
  const params = new URLSearchParams(window.location.search);
  const raw = params.get("run");
  const env = params.get("env");
  if (
    !env ||
    !raw ||
    !/^[1-9]\d*$/.test(raw) ||
    !Number.isSafeInteger(Number(raw))
  )
    return null;
  return { env, generation: Number(raw), tenant: params.get("tenant") };
}

function runURL(env: Environment, generation: number) {
  const url = new URL("/dashboard", window.location.origin);
  url.searchParams.set("env", env.id);
  url.searchParams.set("run", String(generation));
  url.searchParams.set("tenant", env.tenantID);
  return url.href;
}

export function useResetHistory(
  env: Environment | undefined,
  api: DashboardAPI | null,
  pinned: number | null,
) {
  const [state, setState] = useState<{
    api: DashboardAPI;
    id: string;
    data?: ResetHistory;
    comparison?: ResetRun;
    error?: string;
  }>();
  const [refresh, setRefresh] = useState(0);
  const id = env?.id;
  const version = env?.version;
  const generation = env?.generation;
  useEffect(() => {
    if (!api || !id) {
      // Release the prior connection and its tenant-scoped evidence when
      // the inspector closes or the user disconnects.
      setState(undefined);
      return;
    }
    const controller = new AbortController();
    const signal = controller.signal;
    const load = async () => {
      const h = await api.runs(id, signal);
      if (pinned && !h.items.some((r) => r.generation === pinned)) {
        const exact = await api.runs(id, signal, pinned);
        h.items.push(exact.items[0]);
      }
      const run = pinned
        ? h.items.find((r) => r.generation === pinned)
        : h.items[0];
      const source = run?.request.replayOf;
      let comparison = h.items.find((r) => r.generation === source);
      if (source && !comparison && !signal.aborted) {
        // Compare one prior result, even outside the page of 25 runs. Losing
        // access to the prior result must not hide the requested run.
        try {
          comparison = (await api.runs(id, signal, source)).items[0];
        } catch {
          comparison = undefined;
        }
      }
      if (!signal.aborted) setState({ api, id, data: h, comparison });
    };
    void load().catch((e) => {
      if (!signal.aborted)
        setState({
          api,
          id,
          error: e instanceof Error ? e.message : "Could not load run history.",
        });
    });
    return () => controller.abort();
  }, [api, id, version, generation, refresh, pinned]);
  const current = state?.id === id && state?.api === api ? state : undefined;
  const data =
    env && !api
      ? {
          version: env.version,
          generation: env.generation,
          plan: env.desiredState === "Running" ? demoPlan(env) : undefined,
          items: env.demoRuns || [],
        }
      : current?.data;
  const stale =
    data && (data.version !== version || data.generation !== generation);
  return {
    data,
    comparison: current?.comparison,
    plan: stale ? undefined : data?.plan,
    error: stale
      ? "The preview changed. Refresh before starting a run."
      : api
        ? current?.error
        : undefined,
    reload: () => setRefresh((n) => n + 1),
  };
}

const stores: Record<string, string> = {
  postgres: "PostgreSQL",
  redis: "Redis",
  rabbitmq: "RabbitMQ",
};
const stages: Record<string, string> = {
  preflight: "Check deployment inputs",
  "routes/close": "Withdraw routes",
  quiesce: "Stop writers",
  database: "Restore PostgreSQL",
  "dependencies/redis": "Replace Redis",
  "dependencies/rabbitmq": "Replace RabbitMQ",
  "baseline/check": "Check baseline",
  "scenario/prepare": "Prepare scenario",
  resume: "Resume workloads",
  "smoke/reset": "Smoke tests",
  "scenario/verify": "Verify scenario",
  "routes/open": "Publish routes",
};
const short = (value: string) => value.slice(0, 10);

export function Coverage({ inputs }: { inputs: ResetInputs }) {
  return (
    <div className="qa-coverage">
      <div>
        {inputs.dependencies.length
          ? inputs.dependencies.map((name) => (
              <span key={name}>{stores[name] || name}</span>
            ))
          : "No managed stores"}
      </div>
      <p>
        {inputs.baselineCheck ? "Baseline check enabled" : "No baseline check"}{" "}
        · {inputs.smokeTests} smoke {inputs.smokeTests === 1 ? "test" : "tests"}
      </p>
    </div>
  );
}

function Recipe({ scenario }: { scenario: ScenarioInfo }) {
  return (
    <div className="qa-recipe">
      <p className="qa-label">Manual steps</p>
      <ol>
        {scenario.steps.map((step, i) => (
          <li key={i}>{step}</li>
        ))}
      </ol>
      <p className="qa-label">Expected result</p>
      <p>{scenario.expected}</p>
    </div>
  );
}

// Compare recorded inputs, never the mutable state behind a preview URL.
function inputChanges(before: ResetInputs, after: ResetInputs) {
  const changes: string[] = [];
  function add(
    label: string,
    oldValue: string | number,
    newValue: string | number,
  ) {
    if (oldValue !== newValue)
      changes.push(`${label} · ${oldValue} → ${newValue}`);
  }
  function digest(label: string, oldValue?: string, newValue?: string) {
    if (oldValue === newValue) return;
    const shorten = (v?: string) => (v ? short(v) : "none");
    // Do not obscure a change if the two hashes share the displayed prefix.
    if (shorten(oldValue) === shorten(newValue))
      add(label, oldValue || "none", newValue || "none");
    else add(label, shorten(oldValue), shorten(newValue));
  }
  digest("Commit", before.commit, after.commit);
  add(
    "Baseline generation",
    before.deploymentGeneration,
    after.deploymentGeneration,
  );
  digest("Configuration", before.configDigest, after.configDigest);
  digest("Approved data", before.seedDigest, after.seedDigest);
  const names = new Set([
    ...Object.keys(before.images),
    ...Object.keys(after.images),
  ]);
  for (const name of Array.from(names).sort())
    digest(`Image ${name}`, before.images[name], after.images[name]);
  add(
    "Managed stores",
    before.dependencies.join(", ") || "none",
    after.dependencies.join(", ") || "none",
  );
  add(
    "Baseline check",
    before.baselineCheck ? "on" : "off",
    after.baselineCheck ? "on" : "off",
  );
  add("Smoke tests", before.smokeTests, after.smokeTests);
  add(
    "Public routes",
    before.publicRoutes ? "on" : "off",
    after.publicRoutes ? "on" : "off",
  );
  return changes;
}

function compareRuns(before: ResetRun, after: ResetRun) {
  const outcome = (r: ResetRun) => (r.phase === "Ready" ? "Passed" : r.phase);
  const lines = [
    `Run ${before.generation} → ${after.generation} · ${outcome(before)} → ${outcome(after)}`,
  ];
  for (const step of after.steps) {
    const old = before.steps.find((s) => s.name === step.name);
    if (old && old.state !== step.state)
      lines.push(
        `${stages[step.name] || step.name} · ${old.state} → ${step.state}`,
      );
  }
  const changes = inputChanges(before.request.inputs, after.request.inputs);
  return [
    ...lines,
    ...(changes.length ? changes : ["Same recorded deployment inputs."]),
  ];
}

function Evidence({
  env,
  run,
  original,
  plan,
  canRun,
  sample,
  onRun,
  onPin,
}: {
  env: Environment;
  run: ResetRun;
  original?: ResetRun;
  plan?: ResetHistory["plan"];
  canRun: boolean;
  sample: boolean;
  onRun: (s: Selection) => void;
  onPin: (n: number | null) => void;
}) {
  const [copied, setCopied] = useState<"link" | "report" | "">("");
  const [fallback, setFallback] = useState("");
  const { inputs, scenario, actor, nonce, replayOf } = run.request;
  const compatible =
    scenario &&
    plan?.scenarios.find(
      (q) => q.name === scenario.name && q.digest === scenario.digest,
    );
  const changed = plan && inputChanges(inputs, plan.inputs).length > 0;
  const comparison =
    original && original.generation === replayOf
      ? compareRuns(original, run)
      : [];
  const historical = env.generation !== run.generation;
  const link = runURL(env, run.generation);
  const failed = run.steps.find((step) => step.state === "failed");
  async function copy(kind: "link" | "report") {
    const text =
      kind === "link"
        ? link
        : [
            `Heimdall · ${env.name} · run ${run.generation} · ${run.phase}`,
            `Reset #${nonce} · deployment ${inputs.deploymentGeneration} · ${run.requestedAt}`,
            `Commit ${inputs.commit}`,
            `Configuration ${inputs.configDigest}`,
            run.deploymentDigest ? `Deployment ${run.deploymentDigest}` : "",
            run.startedAt ? `Started ${run.startedAt}` : "",
            run.completedAt ? `Completed ${run.completedAt}` : "",
            replayOf ? `Repeated from ${runURL(env, replayOf)}` : "",
            ...comparison,
            inputs.seedDigest ? `Approved data ${inputs.seedDigest}` : "",
            ...Object.entries(inputs.images).map(
              ([name, digest]) => `${name}@sha256:${digest}`,
            ),
            scenario
              ? `Scenario ${scenario.name} · ${scenario.digest}`
              : "Baseline only",
            ...(scenario?.steps.map((step, i) => `${i + 1}. ${step}`) || []),
            scenario ? `Expected result — ${scenario.expected}` : "",
            `Managed stores — ${inputs.dependencies.join(", ") || "none"}`,
            ...run.steps.map(
              (step) => `${step.name} · ${step.state} ${step.code || ""}`,
            ),
            run.code || "",
            link,
          ]
            .filter(Boolean)
            .join("\n");
    try {
      await navigator.clipboard.writeText(text);
      setFallback("");
      setCopied(kind);
    } catch {
      setFallback(text);
      setCopied("");
    }
  }
  return (
    <article
      className="qa-evidence"
      aria-label={`Run ${run.generation} evidence`}
    >
      <div className="qa-head">
        <h3>
          Run {run.generation} · {scenario?.name || "Baseline"}
        </h3>
        <span className={`qa-phase qa-${run.phase}`}>
          {run.phase === "Ready"
            ? sample
              ? "Simulated"
              : "Passed"
            : run.phase}
        </span>
      </div>
      <p>
        Reset #{nonce} · {actor} · {new Date(run.requestedAt).toLocaleString()}
      </p>
      {historical && (
        <p className="qa-warning">
          Historical evidence. The preview now targets generation{" "}
          {env.generation}.
        </p>
      )}
      {replayOf && (
        <section className="qa-comparison" aria-label="Run comparison">
          {comparison.length > 0 ? (
            <>
              <strong>{comparison[0]}</strong>
              <ul>
                {comparison.slice(1).map((line) => (
                  <li key={line}>{line}</li>
                ))}
              </ul>
            </>
          ) : (
            <p>Original run details unavailable.</p>
          )}
          <button className="fd-text-link" onClick={() => onPin(replayOf)}>
            View original run {replayOf} <ArrowRight size={13} />
          </button>
        </section>
      )}
      <details className="qa-inputs">
        <summary>
          Commit <code>{short(inputs.commit)}</code> · inputs
        </summary>
        <p>Baseline generation {inputs.deploymentGeneration}</p>
        {run.deploymentDigest && (
          <p>
            Deployment <code>{run.deploymentDigest}</code>
          </p>
        )}
        <p>
          Commit <code>{inputs.commit}</code>
        </p>
        <p>
          Configuration <code>{inputs.configDigest}</code>
        </p>
        {scenario && (
          <p>
            Recipe <code>{scenario.digest}</code>
          </p>
        )}
        {inputs.seedDigest && (
          <p>
            Approved data <code>{inputs.seedDigest}</code>
          </p>
        )}
        {Object.entries(inputs.images).map(([name, digest]) => (
          <p key={name}>
            {name} <code>sha256:{digest}</code>
          </p>
        ))}
        <Coverage inputs={inputs} />
        {run.startedAt && (
          <p>Started {new Date(run.startedAt).toLocaleString()}</p>
        )}
        {run.completedAt ? (
          <p>Completed {new Date(run.completedAt).toLocaleString()}</p>
        ) : (
          <p>Last report {new Date(run.updatedAt).toLocaleString()}</p>
        )}
      </details>
      {run.phase === "Failed" && (
        <p className="qa-warning" role="alert">
          {failed ? stages[failed.name] || failed.name : "Reset"} failed.{" "}
          {run.code || failed?.code}{" "}
          {failed?.name === "routes/open"
            ? "Data checks passed. Route publication is incomplete."
            : "Check the timeline and workload logs before another attempt."}
        </p>
      )}
      {run.phase === "Superseded" && (
        <p>A newer request replaced this run before completion.</p>
      )}
      {!run.steps.length && run.phase === "Resetting" && (
        <p role="status">Waiting for the agent to report progress…</p>
      )}
      <ul className="qa-steps">
        {run.steps.map((s, i) => (
          <li key={i} data-state={s.state}>
            {s.state === "succeeded" ? (
              <CheckCircle2 size={14} />
            ) : s.state === "failed" ? (
              <XCircle size={14} />
            ) : (
              <Clock3 size={14} />
            )}
            <span>{stages[s.name] || s.name}</span>
            <span>
              {s.state}
              {s.durationSeconds ? ` · ${s.durationSeconds}s` : ""}
            </span>
          </li>
        ))}
      </ul>
      {scenario && <Recipe scenario={scenario} />}
      {!sample && (
        <div className="qa-tools">
          <button className="fd-secondary" onClick={() => void copy("link")}>
            <Copy size={13} />
            Copy run link
          </button>
          <button className="fd-secondary" onClick={() => void copy("report")}>
            <Copy size={13} />
            Copy report
          </button>
        </div>
      )}
      {copied && (
        <p role="status">
          <Check size={13} /> {copied === "link" ? "Run link" : "Report"}{" "}
          copied. Access requires a tenant token.
        </p>
      )}
      {fallback && (
        <textarea
          aria-label="Copy manually"
          readOnly
          value={fallback}
          onFocus={(e) => e.target.select()}
        />
      )}
      {scenario && plan && !compatible && (
        <p className="qa-warning">
          This recipe has changed or is unavailable. Choose a current scenario
          for a fresh run.
        </p>
      )}
      {compatible && (
        <button
          className="fd-secondary qa-full"
          disabled={!canRun}
          onClick={() => onRun({ scenario: compatible, original: run })}
        >
          <RotateCcw size={14} />
          {changed ? "Repeat on current revision" : "Run again"}
        </button>
      )}
    </article>
  );
}

export function QAPanel({
  env,
  history,
  pinned,
  sample,
  onRun,
  onRefresh,
  onPin,
}: {
  env: Environment;
  history: ReturnType<typeof useResetHistory>;
  pinned: number | null;
  sample: boolean;
  onRun: (s: Selection) => void;
  onRefresh: () => void;
  onPin: (generation: number | null) => void;
}) {
  const [chosen, setChosen] = useState("");
  const { plan, data, error } = history;
  const scenario =
    plan?.scenarios.find((q) => q.name === chosen) || plan?.scenarios[0];
  const canRun =
    !!plan &&
    env.desiredState === "Running" &&
    !(env.spec.resume && env.phase === "Failed") &&
    ["Ready", "Degraded", "Failed"].includes(env.phase);
  const run = pinned
    ? data?.items.find((r) => r.generation === pinned)
    : data?.items[0];
  const evidence = run && (
    <Evidence
      key={run.generation}
      env={env}
      run={run}
      original={
        data?.items.find((r) => r.generation === run.request.replayOf) ??
        history.comparison
      }
      plan={plan}
      canRun={canRun}
      sample={sample}
      onRun={onRun}
      onPin={onPin}
    />
  );
  return (
    <div className="qa-panel">
      <div className="qa-head">
        <h3>{pinned ? "Run details" : "QA scenarios"}</h3>
        <button
          className="fd-icon"
          aria-label="Refresh QA runs"
          onClick={() => {
            history.reload();
            onRefresh();
          }}
        >
          <RefreshCw size={15} />
        </button>
      </div>
      {sample && (
        <p className="qa-warning">
          Sample workspace · Simulated results stay in this browser session.
        </p>
      )}
      {error && (
        <p className="qa-warning" role="alert">
          {error}
        </p>
      )}
      {!data && !error && <p role="status">Loading QA runs…</p>}
      {pinned && (
        <>
          <button className="fd-text-link" onClick={() => onPin(null)}>
            View all runs and scenarios <ArrowRight size={14} />
          </button>
          {evidence}
        </>
      )}
      {!pinned && data && (
        <>
          {plan && <Coverage inputs={plan.inputs} />}
          {scenario && plan ? (
            <div className="qa-setup">
              <label>
                Scenario
                <select
                  value={scenario.name}
                  onChange={(e) => setChosen(e.target.value)}
                >
                  {plan.scenarios.map((q) => (
                    <option key={q.name} value={q.name}>
                      {q.name}
                    </option>
                  ))}
                </select>
              </label>
              <p>
                {scenario.hasSetup
                  ? "Setup and verification"
                  : "Verification only"}{" "}
                · <code>{short(scenario.digest)}</code>
              </p>
              <Recipe scenario={scenario} />
              <button
                disabled={!canRun}
                className="fd-primary qa-full"
                onClick={() => onRun({ scenario })}
              >
                <Play size={14} />
                Run scenario
              </button>
              <p>
                Each run resets this shared preview. Use a fresh browser session
                for manual checks.
              </p>
            </div>
          ) : (
            <p>
              {plan
                ? "No scenarios declared. Add scenarios to heimdall.yaml and deploy the change."
                : "The reset plan is unavailable for this deployment."}
            </p>
          )}
          <div className="qa-head">
            <h3>Recent runs</h3>
            <span>{data.items.length}</span>
          </div>
          {!run && <p>No recorded runs for this preview yet.</p>}
          {evidence}
          {data.items.slice(1).map((r) => (
            <button
              className="qa-row"
              key={r.generation}
              onClick={() => onPin(r.generation)}
            >
              <span>
                #{r.generation} · {r.request.scenario?.name || "Baseline"}
              </span>
              <span>
                {r.phase} <ArrowRight size={13} />
              </span>
            </button>
          ))}
        </>
      )}
    </div>
  );
}
