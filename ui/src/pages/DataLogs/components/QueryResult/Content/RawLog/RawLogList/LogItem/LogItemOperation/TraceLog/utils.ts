// Pure helpers for the trace logs drawer. Kept free of React/umi imports so they can be unit tested.

export interface TraceConfig {
  skywalkingUrl: string;
  detailEnabled: boolean;
  aiEnabled: boolean;
  fields: string[];
  ignoreValues: string[];
}

export const TRACE_ID_PLACEHOLDER = "{traceId}";

// Used until /api/v1/trace/config answers (or when it fails). Mirrors the backend defaults.
export const DEFAULT_TRACE_CONFIG: TraceConfig = {
  skywalkingUrl: "",
  detailEnabled: false,
  aiEnabled: false,
  fields: ["trace_id", "traceId", "traceid", "tid", "TID"],
  ignoreValues: ["N/A", "Ignored_Trace"],
};

// One request returns at most this many rows on each side of the anchor log.
export const TRACE_LOGS_SIDE_SIZE = 500;
// one-side window in seconds; a trace normally finishes within seconds, async consumers may lag
export const TRACE_WINDOW_OPTIONS = [300, 1800, 2 * 3600];
export const TRACE_DEFAULT_WINDOW = 1800;

const SERVICE_FIELDS = [
  "container_name",
  "_container_name_",
  "service",
  "service_name",
  "app",
  "application",
  "_pod_name_",
  "pod_name",
  "hostname",
];

const MAX_TRACE_ID_LENGTH = 256;

/** Merge the backend answer over the defaults, ignoring empty or malformed parts. */
export function normalizeTraceConfig(raw: any): TraceConfig {
  const strings = (value: any) =>
    Array.isArray(value)
      ? value.filter((item) => typeof item === "string" && item.trim() !== "")
      : [];
  const fields = strings(raw?.fields);
  const ignoreValues = strings(raw?.ignoreValues);
  return {
    skywalkingUrl:
      typeof raw?.skywalkingUrl === "string" ? raw.skywalkingUrl.trim() : "",
    detailEnabled: raw?.detailEnabled === true,
    aiEnabled: raw?.aiEnabled === true,
    fields: fields.length ? fields : DEFAULT_TRACE_CONFIG.fields,
    ignoreValues: ignoreValues.length
      ? ignoreValues
      : DEFAULT_TRACE_CONFIG.ignoreValues,
  };
}

/** Whether a value is a real trace id (not empty, not a placeholder such as N/A). */
export function isValidTraceId(value: unknown, config: TraceConfig) {
  if (typeof value !== "string") {
    return false;
  }
  const id = value.trim();
  return (
    id !== "" &&
    id.length <= MAX_TRACE_ID_LENGTH &&
    !config.ignoreValues.includes(id)
  );
}

/** The first configured field of the log that holds a real trace id. */
export function getTraceField(
  log: Record<string, any> | undefined,
  config: TraceConfig
): { field: string; traceId: string } | undefined {
  if (!log) {
    return undefined;
  }
  for (const field of config.fields) {
    const value = log[field];
    if (isValidTraceId(value, config)) {
      return { field, traceId: String(value).trim() };
    }
  }
  return undefined;
}

/** Whether a field name is one of the configured trace id fields. */
export function isTraceField(field: string | undefined, config: TraceConfig) {
  return !!field && config.fields.includes(field);
}

/**
 * Trace detail url in the tracing system, or "" when not configured.
 * Only http(s) templates are accepted; the trace id is url-encoded.
 */
export function buildTraceUrl(template: string, traceId: string) {
  if (!template || !template.includes(TRACE_ID_PLACEHOLDER) || !traceId) {
    return "";
  }
  if (!/^https?:\/\/[^/]/i.test(template)) {
    return "";
  }
  return template.split(TRACE_ID_PLACEHOLDER).join(encodeURIComponent(traceId));
}

/** The service a log comes from, for labelling rows of a cross-service trace. */
export function getTraceService(log: Record<string, any>) {
  for (const key of SERVICE_FIELDS) {
    const value = log[key];
    if (typeof value === "string" && value !== "") {
      return value;
    }
  }
  return "";
}

/** Distinct services in the order they first appear. */
export function getTraceServices(rows: Record<string, any>[]) {
  const services: string[] = [];
  rows.forEach((row) => {
    const service = getTraceService(row);
    if (service && !services.includes(service)) {
      services.push(service);
    }
  });
  return services;
}
