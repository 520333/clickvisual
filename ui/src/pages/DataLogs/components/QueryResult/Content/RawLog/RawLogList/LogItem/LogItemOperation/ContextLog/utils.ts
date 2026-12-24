// Pure helpers for the log context drawer. Kept free of React/umi imports so they can be unit tested.

export const CONTEXT_PAGE_SIZE = 50;
export const CONTEXT_MAX_SIZE = 500;
// one-side window in seconds
export const CONTEXT_WINDOW_OPTIONS = [300, 3600, 6 * 3600, 24 * 3600];
export const CONTEXT_DEFAULT_WINDOW = 3600;

// Fields that usually identify "the same source" of a log, in priority order.
const PREFERRED_SCOPE_FIELDS = [
  "hostname",
  "_pod_name_",
  "pod_name",
  "_container_name_",
  "container_name",
  "host",
  "_node_name_",
  "node_name",
];

const MESSAGE_FIELDS = ["message", "msg", "content", "log", "_raw_log_"];
const LEVEL_FIELDS = ["level", "_level_", "severity", "lvl", "log_level"];
const STACK_FIELDS = ["stack_trace", "stacktrace", "exception"];
const TIME_FIELD_PREFIX = "_time_";
const MAX_SCOPE_VALUE_LENGTH = 256;

const isScalar = (value: unknown): value is string | number =>
  (typeof value === "string" && value !== "") ||
  (typeof value === "number" && Number.isFinite(value));

/**
 * The value the backend uses to locate the log in time.
 * _time_nanosecond_ is the precise one (DateTime64 / CV tables); _time_second_ is the fallback.
 */
export function getContextAnchor(log: Record<string, any> | undefined) {
  if (!log) {
    return undefined;
  }
  for (const key of ["_time_nanosecond_", "_time_second_"]) {
    const value = log[key];
    if (isScalar(value)) {
      return String(value);
    }
  }
  return undefined;
}

/**
 * Candidate fields to scope the context with (only top-level scalar fields),
 * preferred source fields first.
 */
export function getContextScopeFields(log: Record<string, any> | undefined) {
  if (!log) {
    return [];
  }
  const excluded = new Set([...MESSAGE_FIELDS, ...STACK_FIELDS]);
  const candidates = Object.keys(log).filter((key) => {
    const value = log[key];
    return (
      !key.startsWith(TIME_FIELD_PREFIX) &&
      !excluded.has(key) &&
      /^[A-Za-z_][A-Za-z0-9_]*$/.test(key) &&
      isScalar(value) &&
      String(value).length <= MAX_SCOPE_VALUE_LENGTH
    );
  });
  const preferred = PREFERRED_SCOPE_FIELDS.filter((key) =>
    candidates.includes(key)
  );
  const rest = candidates
    .filter((key) => !PREFERRED_SCOPE_FIELDS.includes(key))
    .sort((a, b) => a.localeCompare(b));
  return [...preferred, ...rest];
}

/** Default scope: the first preferred source field present in the log, or none. */
export function getDefaultScopeField(log: Record<string, any> | undefined) {
  if (!log) {
    return "";
  }
  return PREFERRED_SCOPE_FIELDS.find((key) => isScalar(log[key])) ?? "";
}

function firstText(log: Record<string, any>, keys: string[]) {
  for (const key of keys) {
    const value = log[key];
    if (value === undefined || value === null || value === "") {
      continue;
    }
    return typeof value === "string" ? value : JSON.stringify(value);
  }
  return "";
}

/** The main text field of a log, "" when it has none of the usual ones. */
export function getLogText(log: Record<string, any>) {
  return firstText(log, MESSAGE_FIELDS);
}

/** Whether a log reports a failure: by its level, or by its content when it has no level. */
export function isErrorLog(log: Record<string, any> | undefined) {
  if (!log) {
    return false;
  }
  const level = getContextLevel(log);
  if (level) {
    return /fatal|panic|crit|err/i.test(level);
  }
  return (
    getContextStack(log) !== "" ||
    /\b(error|fatal|panic)\b|exception/i.test(getContextMessage(log))
  );
}

export function getContextMessage(log: Record<string, any>) {
  const message = firstText(log, MESSAGE_FIELDS);
  if (message) {
    return message;
  }
  const rest: Record<string, any> = {};
  Object.keys(log).forEach((key) => {
    if (!key.startsWith(TIME_FIELD_PREFIX)) {
      rest[key] = log[key];
    }
  });
  return JSON.stringify(rest);
}

export function getContextLevel(log: Record<string, any>) {
  return firstText(log, LEVEL_FIELDS);
}

export function getContextStack(log: Record<string, any>) {
  return firstText(log, STACK_FIELDS);
}

export function getLevelColor(level: string) {
  const normalized = level.toLowerCase();
  if (/(fatal|panic|crit|error|err)/.test(normalized)) {
    return "red";
  }
  if (/warn/.test(normalized)) {
    return "orange";
  }
  if (/(debug|trace)/.test(normalized)) {
    return "default";
  }
  return "blue";
}

/** Whether a context row is the log the user opened the drawer from. */
export function isAnchorLog(
  row: Record<string, any>,
  anchorLog: Record<string, any>
) {
  return (
    getContextAnchor(row) === getContextAnchor(anchorLog) &&
    getContextMessage(row) === getContextMessage(anchorLog)
  );
}
