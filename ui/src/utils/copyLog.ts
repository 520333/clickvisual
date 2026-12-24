/**
 * Text to copy for a log or one of its values: JSON is indented, anything else is kept as it is.
 * An empty string means there is nothing to copy.
 */
export const toCopyText = (value: any): string => {
  if (value === undefined || value === null || value === "") return "";
  if (typeof value !== "string") return JSON.stringify(value, null, 2);
  try {
    const parsed = JSON.parse(value);
    // numbers stay untouched, parsing would round long ids
    return typeof parsed === "object" && parsed !== null
      ? JSON.stringify(parsed, null, 2)
      : value;
  } catch {
    return value;
  }
};

/** The whole log with its raw log expanded. The log itself is still in use and is not changed. */
export const logToCopyText = (log: any): string => {
  if (typeof log !== "object" || log === null) return toCopyText(log);
  if (typeof log._raw_log_ !== "string") return toCopyText(log);
  try {
    return toCopyText({ ...log, _raw_log_: JSON.parse(log._raw_log_) });
  } catch {
    return toCopyText(log);
  }
};

/** The raw log, or the whole log for libraries without a _raw_log_ field */
export const rawLogToCopyText = (log: any): string =>
  toCopyText(log?._raw_log_) || logToCopyText(log);
