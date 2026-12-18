/** The public /v1 contract. Tokens and transient log responses stay in memory. */
export type ActionName =
  "retry" | "reset" | "sleep" | "wake" | "extend" | "delete";

export interface ScenarioInfo {
  name: string;
  digest: string;
  steps: string[];
  expected: string;
  hasSetup: boolean;
}
export interface ResetInputs {
  deploymentGeneration: number;
  commit: string;
  configDigest: string;
  seedDigest?: string;
  images: Record<string, string>;
  dependencies: string[];
  baselineCheck: boolean;
  smokeTests: number;
  publicRoutes: boolean;
}
export interface ResetPlan {
  inputs: ResetInputs;
  scenarios: ScenarioInfo[];
}
export interface ResetRun {
  deploymentDigest?: string;
  startedAt?: string;
  completedAt?: string;
  generation: number;
  request: {
    actor: string;
    nonce: number;
    inputs: ResetInputs;
    scenario?: ScenarioInfo;
    replayOf?: number;
  };
  requestedAt: string;
  updatedAt: string;
  phase: "Ready" | "Resetting" | "Failed" | "Superseded";
  code?: string;
  steps: NonNullable<EnvironmentStatus["steps"]>;
}
export interface ResetHistory {
  generation: number;
  version: number;
  plan?: ResetPlan;
  items: ResetRun[];
}
export interface Selection {
  scenario: ScenarioInfo;
  original?: ResetRun;
}

export interface RawSpec {
  scenario?: string;
  deploymentGeneration?: number;
  traceParent?: string;
  tenant?: string;
  repository?: string;
  pullRequest?: number;
  commit?: string;
  generation?: number;
  environmentID?: string;
  owner?: string;
  urlSuffix?: string;
  expiresAt?: string;
  desiredState?: "Running" | "Sleeping" | "Destroyed";
  resume?: boolean;
  resetNonce?: number;
  config?: {
    inline: string;
    sha256: string;
    bundle?: string;
    baseline?: string;
    baselineSHA256?: string;
    approvedBy?: string;
  };
  images?: Record<string, string>;
  data?: {
    configMap: string;
    key: string;
    approval: {
      sha256: string;
      approvedBy: string;
      reason: string;
      sanitised: boolean;
    };
  };
  /** Sample-only display metadata; the current live API does not expose branches. */
  branch?: string;
}

export interface EnvironmentStatus {
  observedGeneration?: number;
  deployedGeneration?: number;
  completedResetNonce?: number;
  phase?: string;
  namespace?: string;
  urls?: { service: string; url: string; primary?: boolean }[];
  steps?: {
    name: string;
    state: string;
    startedAt?: string;
    durationSeconds?: number;
    code?: string;
  }[];
  diagnoses?: {
    code: string;
    summary: string;
    suggestion: string;
    evidence?: string[];
    subject?: string;
    stage?: string;
  }[];
  lastError?: {
    code: string;
    message: string;
    step?: string;
    generation: number;
    retryable: boolean;
    at: string;
  };
  conditions?: {
    type: string;
    status: string;
    observedGeneration?: number;
    lastTransitionTime: string;
    reason: string;
    message: string;
  }[];
  operation?: {
    type: string;
    generation: number;
    resetNonce?: number;
    result: string;
    attempts?: number;
    startedAt: string;
    completedAt?: string;
    retryAfter?: string;
  };
}

export interface Environment {
  /** Kept in memory only for simulated actions. Never read on live connections. */
  demoRuns?: ResetRun[];
  demoBeforeSleep?: EnvironmentStatus;
  id: string;
  tenantID: string;
  repositoryID: string;
  clusterID: string;
  name: string;
  version: number;
  generation: number;
  resetNonce: number;
  desiredState: "Running" | "Sleeping" | "Destroyed";
  sleepAfterSeconds?: number;
  activityObservedAt?: string;
  idleSince?: string;
  phase: string;
  spec: RawSpec;
  status: EnvironmentStatus;
  expiresAt: string;
  createdAt: string;
  updatedAt: string;
}

export interface Event {
  id: number;
  environmentID: string;
  generation: number;
  type: string;
  message: string;
  data?: Record<string, unknown>;
  createdAt: string;
}

export interface Cluster {
  id: string;
  tenantID: string;
  name: string;
  tier: number;
  lastHeartbeat?: string;
}

interface LogRequest {
  id: string;
  environmentID: string;
  generation: number;
  workload: string;
  tail: number;
  state: "pending" | "completed" | "failed";
  expiresAt: string;
  text?: string;
  error?: string;
}

export class APIError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    public readonly code: string,
    public readonly requestID: string = "",
  ) {
    super(message);
    this.name = "APIError";
  }
}

const PAGE_SIZE = 100;
const MAX_PAGES = 50;
const object = (value: unknown): value is Record<string, unknown> =>
  typeof value === "object" && value !== null && !Array.isArray(value);
const invalidResponse = () =>
  new APIError(
    "The server returned an unexpected response. Refresh and try again.",
    502,
    "api.invalid_response",
  );
type Validator = (value: unknown) => boolean;
const string: Validator = (value) => typeof value === "string";
const boolean: Validator = (value) => typeof value === "boolean";
const integer: Validator = (value) =>
  typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
const date: Validator = (value) =>
  typeof value === "string" && Number.isFinite(Date.parse(value));
const optional = (
  record: Record<string, unknown>,
  key: string,
  validate: Validator,
): boolean => record[key] === undefined || validate(record[key]);
const requiredStrings = (
  record: Record<string, unknown>,
  keys: string[],
): boolean => keys.every((key) => string(record[key]));
const optionalStrings = (
  record: Record<string, unknown>,
  keys: string[],
): boolean => keys.every((key) => optional(record, key, string));
const arrayOf =
  (validate: Validator): Validator =>
  (value) =>
    Array.isArray(value) && value.every(validate);
const desiredState: Validator = (value) =>
  value === "Running" || value === "Sleeping" || value === "Destroyed";

function isRawSpec(value: unknown): value is RawSpec {
  if (
    !object(value) ||
    !optionalStrings(value, [
      "traceParent",
      "scenario",
      "tenant",
      "repository",
      "commit",
      "environmentID",
      "owner",
      "urlSuffix",
      "branch",
    ]) ||
    !["pullRequest", "generation", "resetNonce", "deploymentGeneration"].every(
      (key) => optional(value, key, integer),
    ) ||
    !optional(value, "expiresAt", date) ||
    !optional(value, "desiredState", desiredState) ||
    !optional(value, "resume", boolean)
  )
    return false;
  if (
    !optional(
      value,
      "images",
      (images) => object(images) && Object.values(images).every(string),
    )
  )
    return false;
  if (
    !optional(
      value,
      "config",
      (config) =>
        object(config) &&
        requiredStrings(config, ["inline", "sha256"]) &&
        optionalStrings(config, [
          "bundle",
          "baseline",
          "baselineSHA256",
          "approvedBy",
        ]),
    )
  )
    return false;
  return optional(
    value,
    "data",
    (data) =>
      object(data) &&
      requiredStrings(data, ["configMap", "key"]) &&
      object(data.approval) &&
      requiredStrings(data.approval, ["sha256", "approvedBy", "reason"]) &&
      boolean(data.approval.sanitised),
  );
}

function isEnvironmentStatus(value: unknown): value is EnvironmentStatus {
  if (
    !object(value) ||
    !optionalStrings(value, ["phase", "namespace"]) ||
    !["observedGeneration", "deployedGeneration", "completedResetNonce"].every(
      (key) => optional(value, key, integer),
    )
  )
    return false;
  if (
    !optional(
      value,
      "urls",
      arrayOf(
        (url) =>
          object(url) &&
          requiredStrings(url, ["service", "url"]) &&
          optional(url, "primary", boolean),
      ),
    )
  )
    return false;
  if (
    !optional(
      value,
      "steps",
      arrayOf(
        (step) =>
          object(step) &&
          requiredStrings(step, ["name", "state"]) &&
          optional(step, "startedAt", date) &&
          optional(step, "durationSeconds", integer) &&
          optional(step, "code", string),
      ),
    )
  )
    return false;
  if (
    !optional(
      value,
      "diagnoses",
      arrayOf(
        (diagnosis) =>
          object(diagnosis) &&
          requiredStrings(diagnosis, ["code", "summary", "suggestion"]) &&
          optionalStrings(diagnosis, ["subject", "stage"]) &&
          optional(diagnosis, "evidence", arrayOf(string)),
      ),
    )
  )
    return false;
  if (
    !optional(
      value,
      "lastError",
      (error) =>
        object(error) &&
        requiredStrings(error, ["code", "message"]) &&
        optional(error, "step", string) &&
        integer(error.generation) &&
        boolean(error.retryable) &&
        date(error.at),
    )
  )
    return false;
  if (
    !optional(
      value,
      "conditions",
      arrayOf(
        (condition) =>
          object(condition) &&
          requiredStrings(condition, ["type", "reason", "message"]) &&
          typeof condition.status === "string" &&
          ["True", "False", "Unknown"].includes(condition.status) &&
          optional(condition, "observedGeneration", integer) &&
          date(condition.lastTransitionTime),
      ),
    )
  )
    return false;
  return optional(
    value,
    "operation",
    (operation) =>
      object(operation) &&
      requiredStrings(operation, ["type", "result"]) &&
      integer(operation.generation) &&
      ["resetNonce", "attempts"].every((key) =>
        optional(operation, key, integer),
      ) &&
      date(operation.startedAt) &&
      ["completedAt", "retryAfter"].every((key) =>
        optional(operation, key, date),
      ),
  );
}

const fingerprint: Validator = (v) =>
  typeof v === "string" && /^[0-9a-f]{64}$/.test(v);
function isScenario(value: unknown): value is ScenarioInfo {
  return (
    object(value) &&
    typeof value.name === "string" &&
    /^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$/.test(value.name) &&
    fingerprint(value.digest) &&
    string(value.expected) &&
    boolean(value.hasSetup) &&
    Array.isArray(value.steps) &&
    value.steps.length > 0 &&
    value.steps.length <= 12 &&
    value.steps.every(string)
  );
}
function isResetInputs(value: unknown): value is ResetInputs {
  return (
    object(value) &&
    integer(value.deploymentGeneration) &&
    requiredStrings(value, ["commit", "configDigest"]) &&
    optional(value, "seedDigest", fingerprint) &&
    object(value.images) &&
    Object.values(value.images).every(fingerprint) &&
    arrayOf(string)(value.dependencies) &&
    integer(value.smokeTests) &&
    boolean(value.baselineCheck) &&
    boolean(value.publicRoutes)
  );
}
function isResetRun(value: unknown): value is ResetRun {
  return (
    object(value) &&
    integer(value.generation) &&
    object(value.request) &&
    string(value.request.actor) &&
    integer(value.request.nonce) &&
    optional(value.request, "replayOf", integer) &&
    isResetInputs(value.request.inputs) &&
    optional(value.request, "scenario", isScenario) &&
    date(value.requestedAt) &&
    date(value.updatedAt) &&
    optional(value, "deploymentDigest", fingerprint) &&
    optional(value, "startedAt", date) &&
    optional(value, "completedAt", date) &&
    optional(value, "code", string) &&
    typeof value.phase === "string" &&
    ["Ready", "Resetting", "Failed", "Superseded"].includes(value.phase) &&
    Array.isArray(value.steps) &&
    value.steps.length <= 64 &&
    value.steps.every(
      (s) =>
        object(s) &&
        requiredStrings(s, ["name", "state"]) &&
        optional(s, "durationSeconds", integer) &&
        optional(s, "code", string) &&
        optional(s, "startedAt", date),
    )
  );
}
function isHistory(value: unknown): value is ResetHistory {
  return (
    object(value) &&
    integer(value.generation) &&
    integer(value.version) &&
    optional(
      value,
      "plan",
      (p) =>
        object(p) &&
        isResetInputs(p.inputs) &&
        fingerprint(p.inputs.configDigest) &&
        Array.isArray(p.scenarios) &&
        p.scenarios.length <= 16 &&
        p.scenarios.every(isScenario),
    ) &&
    Array.isArray(value.items) &&
    value.items.length <= 25 &&
    value.items.every(isResetRun)
  );
}

function isEnvironment(value: unknown): value is Environment {
  if (!object(value)) return false;
  return (
    requiredStrings(value, [
      "id",
      "tenantID",
      "repositoryID",
      "clusterID",
      "name",
      "phase",
    ]) &&
    ["expiresAt", "createdAt", "updatedAt"].every((key) => date(value[key])) &&
    ["version", "generation", "resetNonce"].every((key) =>
      integer(value[key]),
    ) &&
    desiredState(value.desiredState) &&
    optional(value, "sleepAfterSeconds", integer) &&
    optional(value, "activityObservedAt", date) &&
    optional(value, "idleSince", date) &&
    isRawSpec(value.spec) &&
    isEnvironmentStatus(value.status)
  );
}

function isEvent(value: unknown): value is Event {
  return (
    object(value) &&
    integer(value.id) &&
    integer(value.generation) &&
    requiredStrings(value, ["environmentID", "type", "message"]) &&
    date(value.createdAt) &&
    optional(value, "data", object)
  );
}

function isLogRequest(value: unknown): value is LogRequest {
  return (
    object(value) &&
    requiredStrings(value, ["id", "environmentID", "workload"]) &&
    integer(value.generation) &&
    typeof value.tail === "number" &&
    Number.isInteger(value.tail) &&
    value.tail >= 1 &&
    value.tail <= 200 &&
    (value.state === "pending" ||
      value.state === "completed" ||
      value.state === "failed") &&
    date(value.expiresAt) &&
    optional(
      value,
      "text",
      (text) =>
        typeof text === "string" &&
        new TextEncoder().encode(text).length <= 16_384,
    ) &&
    optional(
      value,
      "error",
      (error) =>
        typeof error === "string" &&
        new TextEncoder().encode(error).length <= 256,
    )
  );
}

function delay(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) {
      reject(
        signal.reason ?? new DOMException("Request cancelled", "AbortError"),
      );
      return;
    }
    const abort = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", abort);
      reject(
        signal.reason ?? new DOMException("Request cancelled", "AbortError"),
      );
    };
    const timer = setTimeout(() => {
      signal.removeEventListener("abort", abort);
      resolve();
    }, ms);
    signal.addEventListener("abort", abort, { once: true });
  });
}

const rateKeys = [
  "cpuMicrosPerCoreHour",
  "memoryMicrosPerGiBHour",
  "storageMicrosPerGiBHour",
  "clusterMicrosPerHour",
  "nodeMicrosPerHour",
] as const;
const quotaKeys = [
  "maxEnvironments",
  "maxCpuMilli",
  "maxMemoryMi",
  "maxStorageMi",
] as const;
const totalKeys = [
  "runningHours",
  "sleepingHours",
  "unknownHours",
  "cpuCoreHours",
  "memoryGiBHours",
  "storageGiBHours",
  "computeUSD",
  "storageUSD",
  "clusterUSD",
  "nodesUSD",
  "estimatedUSD",
  "hourlyUSD",
] as const;
const budgetStates = [
  "unpriced",
  "unlimited",
  "healthy",
  "warning",
  "projected",
  "exceeded",
  "incomplete",
] as const;
export type Rates = Record<(typeof rateKeys)[number], number>;
export type Quotas = Record<(typeof quotaKeys)[number], number>;
export type UsageTotals = Record<(typeof totalKeys)[number], number>;
export interface Budget {
  version: number;
  mode: "observe" | "enforce";
  monthlyLimitCents: number;
  alertPercent: number;
  rates: Rates;
  quota: Quotas;
}
interface Allocation {
  cpuMilli: number;
  memoryMi: number;
  storageMi: number;
}
export interface UsageItem extends UsageTotals {
  environmentID: string;
  repositoryID: string;
  repository: string;
  pullRequest: number;
  clusterID: string;
  state: "running" | "released" | "sleeping" | "unknown";
  allocation: Allocation;
}
export interface UsageReport {
  tenantID: string;
  month: string;
  from: string;
  through: string;
  canEdit: boolean;
  budget: Budget;
  totals: UsageTotals;
  allocation: Allocation;
  items: UsageItem[];
  projectedUSD: number;
  status: (typeof budgetStates)[number];
  unmetered: number;
}
function isBudget(value: unknown): value is Budget {
  if (!object(value)) return false;
  const { quota, rates } = value;
  return (
    integer(value.version) &&
    value.version !== 0 &&
    (value.mode === "observe" || value.mode === "enforce") &&
    integer(value.monthlyLimitCents) &&
    integer(value.alertPercent) &&
    object(rates) &&
    rateKeys.every((k) => integer(rates[k])) &&
    object(quota) &&
    quotaKeys.every((k) => integer(quota[k]) && quota[k] !== 0)
  );
}
const nonNegative = (n: unknown) =>
  typeof n === "number" && Number.isFinite(n) && n >= 0;
const isAllocation = (v: unknown) =>
  object(v) &&
  ["cpuMilli", "memoryMi", "storageMi"].every((k) => integer(v[k]));
const isTotals = (v: unknown) =>
  object(v) && totalKeys.every((k) => nonNegative(v[k]));
function isUsage(value: unknown): value is UsageReport {
  return (
    object(value) &&
    string(value.tenantID) &&
    typeof value.month === "string" &&
    /^\d{4}-(0[1-9]|1[0-2])$/.test(value.month) &&
    date(value.from) &&
    date(value.through) &&
    boolean(value.canEdit) &&
    isBudget(value.budget) &&
    isTotals(value.totals) &&
    isAllocation(value.allocation) &&
    nonNegative(value.projectedUSD) &&
    integer(value.unmetered) &&
    budgetStates.some((s) => s === value.status) &&
    Array.isArray(value.items) &&
    value.items.every(
      (item: unknown) =>
        object(item) &&
        requiredStrings(item, [
          "environmentID",
          "repositoryID",
          "repository",
          "clusterID",
          "state",
        ]) &&
        ["running", "released", "sleeping", "unknown"].includes(
          String(item.state),
        ) &&
        integer(item.pullRequest) &&
        isAllocation(item.allocation) &&
        isTotals(item),
    )
  );
}

export class DashboardAPI {
  private readonly token: string;

  constructor(token: string) {
    this.token = token.trim();
  }

  private async request(
    path: string,
    options: RequestInit = {},
  ): Promise<unknown> {
    if (!this.token)
      throw new APIError(
        "Enter a dashboard access token to connect.",
        401,
        "auth.required",
      );
    const controller = new AbortController();
    const abort = () => controller.abort(options.signal?.reason);
    if (options.signal?.aborted) abort();
    else options.signal?.addEventListener("abort", abort, { once: true });
    const timer = setTimeout(
      () =>
        controller.abort(
          new APIError("The request timed out. Try again.", 408, "api.timeout"),
        ),
      15_000,
    );
    try {
      const headers = new Headers(options.headers);
      headers.set("Authorization", `Bearer ${this.token}`);
      headers.set("Accept", "application/json");
      if (options.body) headers.set("Content-Type", "application/json");
      const response = await fetch(`/v1${path}`, {
        ...options,
        headers,
        signal: controller.signal,
        credentials: "same-origin",
        cache: "no-store",
      });
      let body: unknown;
      try {
        body = await response.json();
      } catch {
        throw new APIError(
          "The server returned an unreadable response.",
          response.status,
          "api.invalid_response",
          response.headers.get("X-Request-ID") ?? "",
        );
      }
      if (!response.ok) {
        const detail = object(body) ? body : {};
        throw new APIError(
          typeof detail.message === "string"
            ? detail.message
            : "The request could not be completed.",
          response.status,
          typeof detail.code === "string" ? detail.code : "api.request_failed",
          typeof detail.requestID === "string"
            ? detail.requestID
            : (response.headers.get("X-Request-ID") ?? ""),
        );
      }
      return body;
    } catch (error) {
      if (controller.signal.aborted)
        throw (
          controller.signal.reason ??
          new DOMException("Request cancelled", "AbortError")
        );
      if (error instanceof APIError) throw error;
      throw new APIError(
        "Could not reach the control plane. Check your connection and try again.",
        0,
        "api.network",
      );
    } finally {
      clearTimeout(timer);
      options.signal?.removeEventListener("abort", abort);
    }
  }

  async usage(month?: string, signal?: AbortSignal): Promise<UsageReport> {
    const response = await this.request(
      "/usage" + (month ? "?month=" + encodeURIComponent(month) : ""),
      { signal },
    );
    if (!isUsage(response) || (month && response.month !== month))
      throw invalidResponse();
    return response;
  }
  async setBudget(budget: Budget): Promise<Budget> {
    const response = await this.request("/budget", {
      method: "PUT",
      body: JSON.stringify(budget),
    });
    if (!isBudget(response) || response.version <= budget.version)
      throw invalidResponse();
    return response;
  }
  async environments(): Promise<Environment[]> {
    const all: Environment[] = [];
    const seen = new Set<string>();
    let after = "";
    for (let page = 0; page < MAX_PAGES; page++) {
      const response = await this.request(
        `/environments?limit=${PAGE_SIZE}${after ? `&after=${encodeURIComponent(after)}` : ""}`,
      );
      if (
        !object(response) ||
        !Array.isArray(response.items) ||
        response.items.length > PAGE_SIZE ||
        !response.items.every(isEnvironment)
      )
        throw invalidResponse();
      all.push(...response.items);
      if (response.next === undefined || response.next === "") return all;
      if (
        typeof response.next !== "string" ||
        seen.has(response.next) ||
        response.items.length === 0
      )
        throw invalidResponse();
      after = response.next;
      seen.add(after);
    }
    throw new APIError(
      "The environment list exceeded its page limit. No incomplete list has been shown.",
      413,
      "api.page_limit",
    );
  }

  async events(id: string): Promise<Event[]> {
    const all: Event[] = [];
    let after = 0;
    for (let page = 0; page < MAX_PAGES; page++) {
      const response = await this.request(
        `/environments/${encodeURIComponent(id)}/events?limit=${PAGE_SIZE}&after=${after}`,
      );
      if (
        !object(response) ||
        !Array.isArray(response.items) ||
        response.items.length > PAGE_SIZE ||
        !response.items.every(isEvent) ||
        !Number.isSafeInteger(response.next)
      )
        throw invalidResponse();
      const items = response.items;
      const next = response.next as number;
      if (
        items.some(
          (event, index) =>
            event.environmentID !== id ||
            event.id <= (index === 0 ? after : items[index - 1].id),
        ) ||
        next !== (items.at(-1)?.id ?? after)
      )
        throw invalidResponse();
      all.push(...items);
      // This endpoint returns the last event ID even on the final page.
      if (items.length < PAGE_SIZE) return all;
      after = next;
    }
    throw new APIError(
      "The timeline exceeded its page limit. No incomplete timeline has been shown.",
      413,
      "api.page_limit",
    );
  }

  async clusters(): Promise<Cluster[]> {
    const response = await this.request("/clusters");
    if (
      !Array.isArray(response) ||
      !response.every(
        (value) =>
          object(value) &&
          requiredStrings(value, ["id", "tenantID", "name"]) &&
          integer(value.tier) &&
          optional(value, "lastHeartbeat", date),
      )
    )
      throw invalidResponse();
    return response as Cluster[];
  }

  async runs(
    id: string,
    signal: AbortSignal,
    generation?: number,
  ): Promise<ResetHistory> {
    const path = `/environments/${encodeURIComponent(id)}/runs`;
    const value = await this.request(
      generation ? `${path}?generation=${generation}` : path,
      { signal },
    );
    if (
      !isHistory(value) ||
      (generation !== undefined &&
        (value.items.length !== 1 || value.items[0].generation !== generation))
    )
      throw invalidResponse();
    return value;
  }

  async act(
    env: Environment,
    action: ActionName,
    expiresAt?: string,
    selection?: Selection,
    idempotencyKey: string = crypto.randomUUID(),
  ): Promise<Environment> {
    if (
      action === "extend" &&
      (!expiresAt ||
        !Number.isFinite(Date.parse(expiresAt)) ||
        Date.parse(expiresAt) <= Date.parse(env.expiresAt))
    ) {
      throw new APIError(
        "Choose an expiry after the current expiry.",
        400,
        "api.invalid_expiry",
      );
    }
    const response = await this.request(
      `/environments/${encodeURIComponent(env.id)}/actions`,
      {
        method: "POST",
        headers: { "Idempotency-Key": idempotencyKey },
        body: JSON.stringify({
          action,
          ...(action === "reset" && selection
            ? {
                scenario: selection.scenario.name,
                replayOf: selection.original?.generation,
              }
            : {}),
          version: env.version,
          ...(action === "extend" ? { expiresAt } : {}),
        }),
      },
    );
    if (!isEnvironment(response) || response.id !== env.id)
      throw invalidResponse();
    return response;
  }

  async logs(
    env: Environment,
    workload: string,
    signal?: AbortSignal,
  ): Promise<string> {
    if (
      !/^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/.test(workload) ||
      workload.length > 63
    )
      throw new APIError(
        "Choose a declared application workload.",
        400,
        "api.invalid_workload",
      );
    const controller = new AbortController();
    const abort = () => controller.abort(signal?.reason);
    if (signal?.aborted) abort();
    else signal?.addEventListener("abort", abort, { once: true });
    const timer = setTimeout(
      () =>
        controller.abort(
          new APIError(
            "The agent did not return logs within 30 seconds. Request a new tail.",
            408,
            "logs.timeout",
          ),
        ),
      30_000,
    );
    try {
      let response = await this.request(
        `/environments/${encodeURIComponent(env.id)}/logs`,
        {
          method: "POST",
          body: JSON.stringify({ workload, tail: 100 }),
          signal: controller.signal,
        },
      );
      let requestID = "";
      for (;;) {
        if (!isLogRequest(response)) throw invalidResponse();
        const request = response;
        if (
          request.environmentID !== env.id ||
          request.generation !== env.generation ||
          request.workload !== workload ||
          (requestID && request.id !== requestID)
        ) {
          throw new APIError(
            "The environment changed while logs were being fetched. Refresh and request a new tail.",
            409,
            "logs.stale_generation",
          );
        }
        if (Date.parse(request.expiresAt) <= Date.now())
          throw new APIError(
            "This log request expired. Request a new tail.",
            410,
            "logs.expired",
          );
        if (request.state === "failed")
          throw new APIError(
            request.error || "The agent could not retrieve this log tail.",
            502,
            "logs.failed",
          );
        if (request.state === "completed") return request.text ?? "";
        requestID = request.id;
        await delay(1_000, controller.signal);
        response = await this.request(
          `/log-requests/${encodeURIComponent(requestID)}`,
          { signal: controller.signal },
        );
      }
    } finally {
      clearTimeout(timer);
      signal?.removeEventListener("abort", abort);
    }
  }
}

export function environmentMeta(env: Environment): {
  repository: string;
  branch: string;
  pr: number | null;
  commit: string;
  services: string[];
  visibility: string;
} {
  const spec = env.spec;
  // This is a display hint, not an authoritative YAML parser or policy check.
  const visibility =
    spec.config?.inline.match(
      /^\s+visibility:\s*(private|org|public)\s*(?:#.*)?$/m,
    )?.[1] ?? "Unknown";
  return {
    repository: spec.repository || env.repositoryID,
    branch: spec.branch || "Branch unavailable",
    pr: spec.pullRequest && spec.pullRequest > 0 ? spec.pullRequest : null,
    commit: spec.commit || "Commit unavailable",
    services: Object.keys(spec.images ?? {}).length
      ? Object.keys(spec.images ?? {})
      : [...new Set((env.status.urls ?? []).map((url) => url.service))],
    visibility,
  };
}

function sampleConfig(services: string[]): string {
  const image = (service: string) =>
    `ghcr.io/heimdall-demo/${service}@sha256:${"a".repeat(64)}`;
  const application = services.filter((service) => service !== "worker");
  const declarations = application.map(
    (service) =>
      `  ${service}:\n    image: ${image(service)}\n    port: ${service === "api" ? 8080 : 3000}${service === application[0] ? "\n    public: true\n    primary: true" : service === "api" ? "\n    public: true" : ""}`,
  );
  const worker = services.includes("worker")
    ? `workers:\n  worker:\n    image: ${image("worker")}\n    command: npm run worker\n    dependsOn: [api, postgres]\n`
    : "";
  const dependencies = services.includes("api")
    ? "dependencies:\n  postgres: {}\n  redis: {}\n  rabbitmq: {}\nmigrations:\n  service: api\n  command: npm run migrate\n"
    : services.includes("search")
      ? "dependencies:\n  redis: {}\n"
      : "";
  return `version: 1\nservices:\n${declarations.join("\n")}\n${worker}${dependencies}smokeTests:\n  - name: homepage\n    command: curl -f http://${application[0]}:3000/\npreview:\n  visibility: private\n  ttl: 24h\n`;
}

export function createDemoEnvironments(): Environment[] {
  const now = Date.now();
  const at = (minutes: number) =>
    new Date(now + minutes * 60_000).toISOString();
  const make = (
    repository: string,
    pr: number,
    phase: string,
    branch: string,
    commit: string,
    minutesOld: number,
    ttlMinutes: number,
    services: string[],
  ): Environment => {
    const id = `${repository}-${pr}`;
    const expiresAt = at(ttlMinutes);
    return {
      id,
      tenantID: "demo",
      repositoryID: `repo-${repository}`,
      clusterID: "demo-eu-1",
      name: `${repository}-pr-${pr}`,
      version: 3,
      generation: 1,
      resetNonce: 0,
      desiredState: "Running",
      phase,
      expiresAt,
      createdAt: at(-minutesOld),
      updatedAt: at(-1),
      spec: {
        tenant: "demo",
        repository,
        pullRequest: pr,
        commit,
        branch,
        generation: 1,
        environmentID: id,
        owner: "demo-team",
        urlSuffix: "preview.example.com",
        expiresAt,
        desiredState: "Running",
        config: { inline: sampleConfig(services), sha256: "a".repeat(64) },
        images: Object.fromEntries(
          services.map((service) => [
            service,
            `ghcr.io/heimdall-demo/${service}@sha256:${"a".repeat(64)}`,
          ]),
        ),
      },
      status: {
        observedGeneration: 1,
        phase,
        namespace: `preview-${repository}-${pr}`,
        steps: [],
        urls: [],
      },
    };
  };
  const readySteps: NonNullable<EnvironmentStatus["steps"]> = [
    { name: "guardrails/setup", state: "succeeded", durationSeconds: 8 },
    { name: "dependencies/start", state: "succeeded", durationSeconds: 22 },
    { name: "baseline-db/prepare", state: "succeeded", durationSeconds: 3 },
    { name: "baseline-db/migrate", state: "succeeded", durationSeconds: 12 },
    { name: "baseline-db/clone", state: "succeeded", durationSeconds: 5 },
    { name: "application/wave-1", state: "succeeded", durationSeconds: 24 },
    { name: "smoke/run", state: "succeeded", durationSeconds: 7 },
  ];
  const shopReady = make(
    "shopflow",
    184,
    "Ready",
    "feat/checkout-redesign",
    "9f3a27b7198866baffbb7ea90e4baa29a77bb037",
    38,
    21 * 60,
    ["web", "api", "worker"],
  );
  shopReady.status = {
    ...shopReady.status,
    deployedGeneration: 1,
    steps: readySteps.map((step) => ({ ...step })),
    urls: [
      {
        service: "web",
        url: "https://shopflow-pr-184.preview.example.com",
        primary: true,
      },
      {
        service: "api",
        url: "https://api-shopflow-pr-184.preview.example.com",
      },
    ],
  };
  const shopFailed = make(
    "shopflow",
    185,
    "Failed",
    "feat/discount-rules",
    "c742ad20c2f09768606c53a3c5fa785c593c4c44",
    12,
    23 * 60,
    ["web", "api", "worker"],
  );
  shopFailed.status = {
    ...shopFailed.status,
    steps: [
      ...readySteps.slice(0, 3).map((step) => ({ ...step })),
      {
        name: "baseline-db/migrate",
        state: "failed",
        durationSeconds: 11,
        code: "engine.job_failed",
      },
    ],
    lastError: {
      code: "engine.job_failed",
      message: "Migration job exited with code 1.",
      step: "baseline-db/migrate",
      generation: 1,
      retryable: false,
      at: at(-3),
    },
    diagnoses: [
      {
        code: "MIGRATION_FAILED",
        summary: "The discount migration references a missing column.",
        suggestion:
          "Fix the migration to use the current schema, push the commit, and wait for the new preview generation.",
        evidence: [
          "Migration 20261005_add_discount_rules.sql exited with code 1.",
          'column "discount_type" does not exist',
        ],
        subject: "migrate",
        stage: "baseline-db/migrate",
      },
    ],
  };
  const storefront = make(
    "storefront",
    42,
    "Provisioning",
    "feat/product-search",
    "46ae815d12b26a24c8a31c0869bcbd31a020a481",
    2,
    24 * 60,
    ["web", "search"],
  );
  storefront.status.steps = [
    { name: "guardrails/setup", state: "succeeded", durationSeconds: 7 },
    { name: "dependencies/start", state: "succeeded", durationSeconds: 16 },
    { name: "application/wave-1", state: "running", startedAt: at(-1) },
  ];
  const docs = make(
    "docs-site",
    28,
    "Ready",
    "docs/getting-started",
    "2c1efb9637c888ca0e98a0e2f24ca46548dfbfab",
    23 * 60,
    42,
    ["docs"],
  );
  docs.status = {
    ...docs.status,
    deployedGeneration: 1,
    steps: [
      { name: "guardrails/setup", state: "succeeded", durationSeconds: 6 },
      { name: "application/wave-1", state: "succeeded", durationSeconds: 15 },
      { name: "smoke/run", state: "succeeded", durationSeconds: 4 },
    ],
    urls: [
      {
        service: "docs",
        url: "https://docs-site-pr-28.preview.example.com",
        primary: true,
      },
    ],
  };
  return [shopReady, shopFailed, storefront, docs];
}

export function createDemoEvents(env: Environment): Event[] {
  const start = Date.parse(env.createdAt);
  const events: Event[] = [
    {
      id: 1,
      environmentID: env.id,
      generation: env.generation,
      type: "environment.created",
      message: "Sample pull request opened. Preview intent accepted.",
      createdAt: env.createdAt,
    },
  ];
  for (const [index, step] of (env.status.steps ?? []).entries()) {
    events.push({
      id: index + 2,
      environmentID: env.id,
      generation: env.generation,
      type: `step.${step.state}`,
      message: `${step.name}: ${step.state}`,
      data: {
        step: step.name,
        state: step.state,
        ...(step.code ? { code: step.code } : {}),
      },
      createdAt: new Date(start + (index + 1) * 10_000).toISOString(),
    });
  }
  if ((env.status.steps ?? []).length === 0)
    events.push({
      id: 2,
      environmentID: env.id,
      generation: env.generation,
      type: "environment.queued",
      message:
        "Sample action accepted. An agent must reconcile the desired state.",
      createdAt: env.updatedAt,
    });
  return events;
}

export function demoLogs(workload: string): string {
  const now = Date.now();
  const at = (secondsAgo: number) =>
    new Date(now - secondsAgo * 1_000).toISOString();
  return `[sample logs · ${workload} · secrets redacted]\n${at(18)} INFO starting ${workload}\n${at(17)} INFO database connection established\n${at(17)} INFO HTTP server listening on :3000\n${at(13)} INFO GET /health 200 3ms\n${at(6)} INFO GET / 200 18ms\n`;
}

/** Simulates accepted desired-state changes only; no deployment or repair is performed. */
export function demoPlan(env: Environment): ResetPlan {
  const shop = env.spec.repository === "shopflow";
  const services = environmentMeta(env).services;
  return {
    inputs: {
      deploymentGeneration: env.spec.deploymentGeneration || env.generation,
      commit: env.spec.commit || "",
      configDigest: env.spec.config?.sha256 || "",
      images: Object.fromEntries(
        services.map((name) => [name, "a".repeat(64)]),
      ),
      dependencies: services.includes("api")
        ? ["postgres", "rabbitmq", "redis"]
        : services.includes("search")
          ? ["redis"]
          : [],
      baselineCheck: shop,
      smokeTests: 1,
      publicRoutes: true,
    },
    scenarios: shop
      ? [
          {
            name: "catalog-cache",
            digest: "c".repeat(64),
            hasSetup: true,
            steps: [
              "Open the storefront in a fresh browser session.",
              "Reload and compare products with GET /api/products.",
            ],
            expected:
              "The storefront matches the catalog and Redis refills after a cache miss.",
          },
          {
            name: "order-validation",
            digest: "d".repeat(64),
            hasSetup: false,
            steps: [
              "Record GET /api/orders.",
              "POST an empty JSON object to /api/orders.",
              "Compare the order list.",
            ],
            expected:
              "HTTP 400, unchanged orders and no waiting notifications.",
          },
        ]
      : [],
  };
}

export function demoAction(
  env: Environment,
  action: ActionName,
  expiresAt?: string,
  selection?: Selection,
): Environment {
  const next = structuredClone(env);
  next.updatedAt = new Date().toISOString();
  next.version++;
  if (action === "extend") {
    if (
      !expiresAt ||
      !Number.isFinite(Date.parse(expiresAt)) ||
      Date.parse(expiresAt) <= Date.parse(env.expiresAt)
    )
      throw new APIError(
        "Choose an expiry after the current expiry.",
        400,
        "api.invalid_expiry",
      );
    next.expiresAt = expiresAt;
  } else {
    next.generation++;
    next.phase =
      action === "retry"
        ? "Pending"
        : action === "reset"
          ? "Resetting"
          : "Destroying";
    next.status = {};
    delete next.spec.scenario;
    delete next.spec.deploymentGeneration;
    delete next.spec.resume;
    if (action === "sleep" || action === "wake") {
      const sleep = action === "sleep";
      next.spec.deploymentGeneration =
        env.spec.deploymentGeneration ?? env.generation;
      next.phase = sleep ? "Sleeping" : "Ready";
      next.desiredState = sleep ? "Sleeping" : "Running";
      if (sleep) next.demoBeforeSleep = structuredClone(env.status);
      else next.spec.resume = true;
      next.status = {
        ...(sleep ? {} : env.demoBeforeSleep),
        namespace: env.status.namespace,
        phase: next.phase,
        deployedGeneration: next.generation,
        completedResetNonce: next.resetNonce,
        operation: {
          type: sleep ? "Sleep" : "Wake",
          generation: next.generation,
          result: "Succeeded",
          startedAt: next.updatedAt,
        },
      };
      if (!sleep) delete next.demoBeforeSleep;
    }
    if (action === "reset") {
      next.resetNonce++;
      const { inputs } = demoPlan(env);
      next.spec.deploymentGeneration = inputs.deploymentGeneration;
      next.spec.scenario = selection?.scenario.name;
      const steps: ResetRun["steps"] = selection
        ? [
            "preflight",
            "routes/close",
            "quiesce",
            "database",
            "dependencies/rabbitmq",
            "dependencies/redis",
            "baseline/check",
            ...(selection.scenario.hasSetup ? ["scenario/prepare"] : []),
            "resume",
            "smoke/reset",
            "scenario/verify",
            "routes/open",
          ].map((name) => ({ name, state: "succeeded" }))
        : [];
      const run: ResetRun = {
        generation: next.generation,
        requestedAt: next.updatedAt,
        updatedAt: next.updatedAt,
        phase: selection ? "Ready" : "Resetting",
        steps,
        request: {
          actor: "Sample reviewer",
          nonce: next.resetNonce,
          inputs,
          scenario: selection?.scenario,
          replayOf: selection?.original?.generation,
        },
      };
      next.demoRuns = [run, ...(env.demoRuns || [])].slice(0, 25);
      if (selection) {
        next.phase = "Ready";
        next.status = {
          phase: "Ready",
          steps,
          urls: env.status.urls,
          completedResetNonce: next.resetNonce,
          deployedGeneration: next.generation,
          operation: {
            type: "Reset",
            generation: next.generation,
            result: "Succeeded",
            resetNonce: next.resetNonce,
            startedAt: next.updatedAt,
          },
        };
      }
    }
    if (action === "delete") next.desiredState = "Destroyed";
  }
  next.spec = {
    ...next.spec,
    generation: next.generation,
    resetNonce: next.resetNonce,
    desiredState: next.desiredState,
    expiresAt: next.expiresAt,
  };
  return next;
}
