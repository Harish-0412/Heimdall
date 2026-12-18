import { useEffect, useState, type FormEvent } from "react";
import {
  Calculator,
  ChevronDown,
  RefreshCw,
  Settings2,
  TriangleAlert,
} from "lucide-react";
import {
  type Budget,
  type DashboardAPI,
  type Rates,
  type Quotas,
  type UsageReport,
  type UsageItem,
} from "./data";
import "./usage.css";

const number = (v: number) =>
  v.toLocaleString("en-US", { maximumFractionDigits: 2 });
export const usd = (v: number) =>
  v > 0 && v < 0.01
    ? "<$0.01"
    : v.toLocaleString("en-US", {
        style: "currency",
        currency: "USD",
        maximumFractionDigits: 2,
      });
const rateLabels: Record<keyof Rates, string> = {
  cpuMicrosPerCoreHour: "CPU per core-hour",
  memoryMicrosPerGiBHour: "Memory per GiB-hour",
  storageMicrosPerGiBHour: "Storage per GiB-hour",
  clusterMicrosPerHour: "Fixed cost per cluster-hour",
  nodeMicrosPerHour: "Node pool per cluster-hour",
};
const quotaLabels: Record<keyof Quotas, string> = {
  maxEnvironments: "Previews",
  maxCpuMilli: "CPU (millicores)",
  maxMemoryMi: "Memory (MiB)",
  maxStorageMi: "Storage (MiB)",
};
const messages: Record<UsageReport["status"], string> = {
  unpriced:
    "No prices are configured. An administrator can enter hourly rates to see estimates.",
  unlimited: "Usage is priced with no monthly cap.",
  healthy: "The forecast is within the monthly budget.",
  warning: "Estimated spend has reached the alert threshold.",
  projected: "Reservations through expiry reach the monthly limit.",
  exceeded: "Estimated spend has reached the monthly limit.",
  incomplete:
    "Some allocations could not be priced. Totals cover only verified resources.",
};
const priced = (r: UsageReport) =>
  Object.values(r.budget.rates).some((n) => n > 0);
export const hasBudgetAlert = (r: UsageReport) =>
  ["incomplete", "warning", "exceeded", "projected"].includes(r.status);
export const budgetMessage = (r: UsageReport) => messages[r.status];
export const hourly = (r: UsageReport) =>
  priced(r) ? usd(r.totals.hourlyUSD) : "Unpriced";

interface Snapshot {
  api: DashboardAPI;
  month: string;
  report?: UsageReport;
  error?: string;
}
export function useUsage(
  api: DashboardAPI | null,
  tenant: string | undefined,
  refresh: string | null,
  month = "",
) {
  const [snapshot, setSnapshot] = useState<Snapshot>();
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    if (!api) {
      setSnapshot(undefined);
      return;
    }
    const abort = new AbortController();
    api
      .usage(month, abort.signal)
      .then((report) => {
        if (tenant && report.tenantID !== tenant)
          throw new Error("Usage belongs to a different workspace.");
        if (!abort.signal.aborted) setSnapshot({ api, month, report });
      })
      .catch((err: unknown) => {
        if (!abort.signal.aborted)
          setSnapshot({
            api,
            month,
            error:
              err instanceof Error ? err.message : "Usage could not be loaded.",
          });
      });
    return () => abort.abort();
  }, [api, tenant, refresh, month, retry]);
  const current =
    snapshot?.api === api && snapshot.month === month ? snapshot : undefined;
  return {
    report: current?.report,
    error: current?.error,
    reload: () => setRetry((n) => n + 1),
  };
}

function Capacity({
  label,
  amount,
  limit,
  unit,
}: {
  label: string;
  amount: number;
  limit: number;
  unit: string;
}) {
  const percent = Math.round((100 * amount) / limit);
  return (
    <div className="uc-capacity">
      <span>
        {label}
        <strong>{percent}%</strong>
      </span>
      <progress
        max={limit}
        value={Math.min(amount, limit)}
        aria-label={label}
      />
      <small>
        {number(amount)} of {number(limit)} {unit}
      </small>
    </div>
  );
}

function BudgetEditor({
  base,
  api,
  close,
  save,
}: {
  base: Budget;
  api: DashboardAPI;
  close: () => void;
  save: (b: Budget) => void;
}) {
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  const [mode, setMode] = useState(base.mode);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const value = (key: string, factor = 1) =>
      Math.round(Number(form.get(key)) * factor);
    const rates = { ...base.rates };
    for (const k of Object.keys(rateLabels) as (keyof Rates)[])
      rates[k] = value(k, 1_000_000);
    const quota = { ...base.quota };
    for (const k of Object.keys(quotaLabels) as (keyof Quotas)[])
      quota[k] = value(k);
    const monthlyLimitCents = value("limit", 100);
    if (monthlyLimitCents > 0 && !Object.values(rates).some((n) => n > 0)) {
      setError("Enter at least one hourly price before setting a monthly cap.");
      return;
    }
    setError("");
    setSubmitting(true);
    try {
      const updated = await api.setBudget({
        version: base.version,
        mode,
        monthlyLimitCents,
        alertPercent: value("percent"),
        rates,
        quota,
      });
      save(updated);
    } catch (err) {
      setError(
        err instanceof Error ? err.message : "The budget could not be updated.",
      );
    } finally {
      setSubmitting(false);
    }
  }
  return (
    <form
      className="uc-editor"
      aria-label="Edit tenant budget"
      onSubmit={(e) => void submit(e)}
    >
      <div className="uc-title">
        <h3>Budget settings</h3>
        <small>Revision {base.version}</small>
      </div>
      <fieldset disabled={submitting}>
        <legend>Monthly controls</legend>
        <div className="uc-inputs">
          <label>
            Mode
            <select
              value={mode}
              onChange={(e) =>
                setMode(e.target.value === "enforce" ? "enforce" : "observe")
              }
            >
              <option value="observe">Observe and alert</option>
              <option value="enforce">Enforce cap</option>
            </select>
          </label>
          <label>
            Monthly limit (USD)
            <input
              name="limit"
              required
              type="number"
              min={mode === "enforce" ? 0.01 : 0}
              max="10000000"
              step="0.01"
              defaultValue={base.monthlyLimitCents / 100}
            />
          </label>
          <label>
            Alert at (%)
            <input
              name="percent"
              required
              type="number"
              min="1"
              max="100"
              step="1"
              defaultValue={base.alertPercent}
            />
          </label>
        </div>
        <p>
          {mode === "enforce"
            ? "New or extended reservations that exceed the cap will be blocked. Existing previews can still sleep, expire or be deleted."
            : "Observe mode shows alerts without blocking new reservations. Set the limit to zero to disable budget alerts."}
        </p>
      </fieldset>
      <fieldset disabled={submitting}>
        <legend>Hourly prices in USD</legend>
        <div className="uc-inputs">
          {(Object.keys(rateLabels) as (keyof Rates)[]).map((k) => (
            <label key={k}>
              {rateLabels[k]}
              <input
                name={k}
                type="number"
                required
                min="0"
                max="1000"
                step="0.000001"
                defaultValue={base.rates[k] / 1_000_000}
              />
            </label>
          ))}
        </div>
        <p>
          These prices recalculate all months. Use zero for any component
          already included in another price, such as a node pool covered by
          compute rates.
        </p>
      </fieldset>
      <fieldset disabled={submitting}>
        <legend>Tenant quotas</legend>
        <div className="uc-inputs">
          {(Object.keys(quotaLabels) as (keyof Quotas)[]).map((k) => (
            <label key={k}>
              {quotaLabels[k]}
              <input
                name={k}
                type="number"
                required
                min="1"
                max={k === "maxEnvironments" ? 100000 : 2147483647}
                step="1"
                defaultValue={base.quota[k]}
              />
            </label>
          ))}
        </div>
        <p>
          Resource quotas apply in both modes. Sleeping previews still use a
          preview slot, retained dependencies and volumes.
        </p>
      </fieldset>
      {error && (
        <p role="alert" className="uc-alert">
          {error} Close the form and refresh to review the current settings.
        </p>
      )}
      <div className="uc-actions">
        <button
          className="fd-secondary"
          type="button"
          disabled={submitting}
          onClick={close}
        >
          Cancel
        </button>
        <button className="fd-primary" disabled={submitting}>
          {submitting ? "Saving…" : "Save budget"}
        </button>
      </div>
    </form>
  );
}

function Breakdown({ report }: { report: UsageReport }) {
  const t = report.totals;
  const values = [
    [
      "Compute",
      t.computeUSD,
      `${number(t.cpuCoreHours)} core-h · ${number(t.memoryGiBHours)} GiB-h`,
    ],
    ["Storage", t.storageUSD, `${number(t.storageGiBHours)} GiB-h`],
    ["Cluster", t.clusterUSD, "Fixed share"],
    ["Nodes", t.nodesUSD, "Node pool share"],
  ] as const;
  const cost = (n: number) => (priced(report) ? usd(n) : "—");
  return (
    <section className="uc-card" aria-label="Allocation breakdown">
      <div className="uc-title">
        <h3>Estimated allocation</h3>
        <small>USD · {report.month} UTC</small>
      </div>
      <div className="uc-main">
        <div>
          <small>Estimated spend</small>
          <strong>{cost(t.estimatedUSD)}</strong>
        </div>
        <div>
          <small>Through expiry this month</small>
          <strong>{cost(report.projectedUSD)}</strong>
        </div>
        <div>
          <small>Running hours</small>
          <strong>{number(t.runningHours)}</strong>
        </div>
        <div>
          <small>Sleeping hours</small>
          <strong>{number(t.sleepingHours)}</strong>
        </div>
      </div>
      <div className="uc-strip" aria-hidden="true">
        {values.map(([name, v]) => (
          <span
            key={name}
            style={{
              width: `${t.estimatedUSD ? (100 * v) / t.estimatedUSD : 0}%`,
            }}
          />
        ))}
      </div>
      <div className="uc-legend">
        {values.map(([name, v, info]) => (
          <div key={name}>
            <span>{name}</span>
            <b>{cost(v)}</b>
            <small>{info}</small>
          </div>
        ))}
      </div>
      <p>
        Estimates use requested resources over time and today’s prices. Occupied
        previews share cluster and node costs. CI jobs, network traffic and
        discounts are excluded.
      </p>
    </section>
  );
}

function Rows({ report }: { report: UsageReport }) {
  const [filter, setFilter] = useState("");
  const repos = Array.from(
    new Set(report.items.map((l) => l.repository)),
  ).sort();
  const selected = repos.includes(filter) ? filter : "";
  const items = report.items
    .filter((l) => !selected || l.repository === selected)
    .sort((a, b) => b.estimatedUSD - a.estimatedUSD);
  const cost = (n: number) => (priced(report) ? usd(n) : "—");
  const row = (line: UsageItem) => (
    <details className="uc-row" key={line.environmentID}>
      <summary>
        <span>
          <b>
            {line.repository} #{line.pullRequest}
          </b>
          <small>
            {number(line.runningHours)}h running · {number(line.sleepingHours)}h
            sleeping
            {line.state === "released"
              ? " · Released"
              : line.state === "unknown"
                ? " · Unmetered"
                : ""}
          </small>
        </span>
        <strong>{cost(line.estimatedUSD)}</strong>
        <ChevronDown size={16} />
      </summary>
      <dl>
        {[
          ["Preview", line.environmentID],
          ["Cluster", line.clusterID],
          ["CPU", number(line.cpuCoreHours) + " core-h"],
          ["Memory", number(line.memoryGiBHours) + " GiB-h"],
          ["Storage", number(line.storageGiBHours) + " GiB-h"],
          ["Shared costs", cost(line.clusterUSD + line.nodesUSD)],
          ["Unmetered time", number(line.unknownHours) + "h"],
          ["Hourly estimate", cost(line.hourlyUSD)],
        ].map(([label, value]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
    </details>
  );
  return (
    <section
      className="uc-card"
      aria-label="Usage by repository and pull request"
    >
      <div className="uc-title">
        <h3>By pull request</h3>
        <select
          aria-label="Filter usage by repository"
          value={selected}
          onChange={(e) => setFilter(e.target.value)}
        >
          <option value="">All repositories</option>
          {repos.map((repo) => (
            <option key={repo}>{repo}</option>
          ))}
        </select>
      </div>
      {items.length === 0 ? (
        <p>No recorded allocations in this month.</p>
      ) : (
        <>
          <div className="uc-subtotal">
            <span>
              {items.length} {items.length === 1 ? "preview" : "previews"}
            </span>
            <b>{cost(items.reduce((sum, l) => sum + l.estimatedUSD, 0))}</b>
          </div>
          {items.map(row)}
        </>
      )}
    </section>
  );
}

function SampleUsage({ connect }: { connect: () => void }) {
  const [hours, setHours] = useState(16);
  const active = 24 - hours;
  return (
    <section className="uc-card uc-example" aria-label="Sample cost calculator">
      <span className="fd-kicker">
        <Calculator size={16} /> SAMPLE CALCULATOR
      </span>
      <h2>What changes when a preview sleeps?</h2>
      <p>
        Try a day with an illustrative $0.18 hourly running cost and $0.06
        hourly cost for retained dependencies and storage. The example stays in
        this browser.
      </p>
      <div className="uc-main">
        <div>
          <small>Always running</small>
          <strong>{usd(24 * 0.18)}</strong>
        </div>
        <div>
          <small>With {hours}h asleep</small>
          <strong>{usd(active * 0.18 + hours * 0.06)}</strong>
        </div>
        <div>
          <small>Daily savings</small>
          <strong>{usd(hours * 0.12)}</strong>
        </div>
      </div>
      <label>
        Hours asleep per day <output>{hours}h</output>
        <input
          type="range"
          min="0"
          max="24"
          step="1"
          value={hours}
          onChange={(e) => setHours(Number(e.target.value))}
        />
      </label>
      <p>
        Connect your workspace to see measured allocation hours by repository
        and PR. Administrators can price resources, set quotas and enforce a
        monthly cap.
      </p>
      <button className="fd-primary" onClick={connect}>
        Connect workspace
      </button>
    </section>
  );
}

export function UsageView({
  api,
  current,
  connect,
}: {
  api: DashboardAPI | null;
  current: ReturnType<typeof useUsage>;
  connect: () => void;
}) {
  const [month, setMonth] = useState("");
  const [draft, setDraft] = useState<Budget | null>(null);
  const [saved, setSaved] = useState("");
  const historical = useUsage(
    month ? api : null,
    current.report?.tenantID,
    null,
    month,
  );
  const active = month ? historical : current;
  const r = active.report;
  const latest = current.report?.month || new Date().toISOString().slice(0, 7);
  if (!api)
    return (
      <div className="uc">
        <SampleUsage connect={connect} />
      </div>
    );
  const b = r?.budget;
  return (
    <div className="uc">
      <div className="uc-title">
        <label>
          UTC month{" "}
          <input
            type="month"
            aria-label="UTC month"
            min="2000-01"
            max={latest}
            disabled={!!draft}
            value={month || latest}
            onChange={(e) => {
              setMonth(e.target.value === latest ? "" : e.target.value);
              setSaved("");
            }}
          />
        </label>
        <div className="uc-actions">
          <button className="fd-secondary" onClick={active.reload}>
            <RefreshCw size={15} />
            Refresh usage
          </button>
          {r?.canEdit && !month && !draft && (
            <button
              className="fd-primary"
              onClick={() => {
                setDraft(r.budget);
                setSaved("");
              }}
            >
              <Settings2 size={16} />
              Edit budget
            </button>
          )}
        </div>
      </div>
      {saved && (
        <p className="uc-saved" role="status">
          {saved}
        </p>
      )}
      {draft && (
        <BudgetEditor
          base={draft}
          api={api}
          close={() => {
            setDraft(null);
            current.reload();
          }}
          save={(data) => {
            setDraft(null);
            current.reload();
            setSaved(
              `Budget revision ${data.version} saved. Usage estimates will refresh with these rates.`,
            );
          }}
        />
      )}
      {active.error ? (
        <p className="uc-alert" role="alert">
          Usage unavailable. {active.error}
        </p>
      ) : !r || !b ? (
        <p role="status">Loading allocation history…</p>
      ) : (
        <>
          <section
            className={`uc-budget ${hasBudgetAlert(r) ? "warn" : ""}`}
            aria-label="Monthly budget"
          >
            <div className="uc-title">
              <div>
                <span className="fd-kicker">
                  {month
                    ? "CURRENT PRICES · HISTORICAL USAGE"
                    : b.mode === "enforce"
                      ? "BUDGET ENFORCED"
                      : "OBSERVE MODE"}
                </span>
                <h3>
                  {b.monthlyLimitCents
                    ? `${usd(b.monthlyLimitCents / 100)} monthly cap`
                    : "No monthly cap"}
                </h3>
              </div>
              {b.monthlyLimitCents > 0 && <b>Alert at {b.alertPercent}%</b>}
            </div>
            {b.monthlyLimitCents > 0 && (
              <progress
                aria-label="Estimated spend against budget"
                max={b.monthlyLimitCents}
                value={Math.min(
                  b.monthlyLimitCents,
                  r.totals.estimatedUSD * 100,
                )}
              />
            )}
            <p>
              {hasBudgetAlert(r) && <TriangleAlert size={15} />}{" "}
              {budgetMessage(r)}{" "}
              {r.totals.unknownHours > 0 &&
                `${number(r.totals.unknownHours)} unmetered hours.`}
            </p>
            {b.mode === "enforce" && !month && (
              <p>
                New reservations must fit the remaining budget. Sleep and
                cleanup remain available.
              </p>
            )}
          </section>
          <Breakdown report={r} />
          {!month && (
            <section className="uc-card" aria-label="Tenant resource quotas">
              <div className="uc-title">
                <h3>Current reservations</h3>
                <small>Up to {number(b.quota.maxEnvironments)} previews</small>
              </div>
              <div className="uc-resources">
                <Capacity
                  label="CPU"
                  amount={r.allocation.cpuMilli}
                  limit={b.quota.maxCpuMilli}
                  unit="m"
                />
                <Capacity
                  label="Memory"
                  amount={r.allocation.memoryMi / 1024}
                  limit={b.quota.maxMemoryMi / 1024}
                  unit="GiB"
                />
                <Capacity
                  label="Storage"
                  amount={r.allocation.storageMi / 1024}
                  limit={b.quota.maxStorageMi / 1024}
                  unit="GiB"
                />
              </div>
              <p>
                Reservations fall when the agent confirms sleep or deletion.
                Managed data stays online during sleep. The current estimate is{" "}
                {priced(r)
                  ? usd(r.totals.hourlyUSD) + " per hour"
                  : "awaiting prices"}
                .
              </p>
            </section>
          )}
          <Rows report={r} />
          <details className="uc-card uc-rates">
            <summary>How this estimate is calculated</summary>
            <p>
              Each rate applies for one hour. Forecasts assume no further
              changes through the earlier of expiry or month end. Overdue
              previews continue to accrue cost until cleanup is confirmed. A
              price change recalculates previous months.
            </p>
            <dl>
              {(Object.keys(rateLabels) as (keyof Rates)[]).map((k) => (
                <div key={k}>
                  <dt>{rateLabels[k]}</dt>
                  <dd>${(b.rates[k] / 1_000_000).toFixed(6)}</dd>
                </div>
              ))}
            </dl>
          </details>
        </>
      )}
    </div>
  );
}
