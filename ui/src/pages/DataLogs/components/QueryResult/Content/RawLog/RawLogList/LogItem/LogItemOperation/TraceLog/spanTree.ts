// Pure helpers for the trace waterfall. Kept free of React/umi imports so they can be unit tested.
import type { TraceSpan } from "@/services/dataLogs";

export interface SpanRow {
  key: string;
  span: TraceSpan;
  depth: number;
  // number of spans below this one, at any level
  descendants: number;
}

export interface TraceSummary {
  start: number;
  duration: number;
  services: string[];
  errors: number;
}

const spanKey = (segmentId: string, spanId: number) => `${segmentId}:${spanId}`;

/**
 * Spans in display order, children right after their parent.
 * A span whose parent is not part of the result (not sampled, not reported yet) is shown as a root.
 */
export function buildSpanRows(spans: TraceSpan[]): SpanRow[] {
  const byKey = new Map<string, TraceSpan>();
  spans.forEach((span) =>
    byKey.set(spanKey(span.segmentId, span.spanId), span)
  );

  const children = new Map<string, string[]>();
  const roots: string[] = [];
  byKey.forEach((span, key) => {
    const candidates =
      span.parentSpanId >= 0
        ? [spanKey(span.segmentId, span.parentSpanId)]
        : (span.refs ?? []).map((ref) =>
            spanKey(ref.parentSegmentId, ref.parentSpanId)
          );
    const parent = candidates.find((item) => item !== key && byKey.has(item));
    if (parent === undefined) {
      roots.push(key);
    } else {
      children.set(parent, [...(children.get(parent) ?? []), key]);
    }
  });

  const byStart = (a: string, b: string) => {
    const x = byKey.get(a)!;
    const y = byKey.get(b)!;
    return x.startTime - y.startTime || x.spanId - y.spanId;
  };

  const rows: SpanRow[] = [];
  const visited = new Set<string>();
  // iterative: a deep trace must not overflow the stack
  const walk = (root: string) => {
    const stack: { key: string; depth: number; row?: number }[] = [
      { key: root, depth: 0 },
    ];
    while (stack.length) {
      const item = stack.pop()!;
      if (item.row !== undefined) {
        rows[item.row].descendants = rows.length - item.row - 1;
        continue;
      }
      if (visited.has(item.key)) {
        continue;
      }
      visited.add(item.key);
      stack.push({ ...item, row: rows.length });
      rows.push({
        key: item.key,
        span: byKey.get(item.key)!,
        depth: item.depth,
        descendants: 0,
      });
      [...(children.get(item.key) ?? [])]
        .sort(byStart)
        .reverse()
        .forEach((key) => stack.push({ key, depth: item.depth + 1 }));
    }
  };
  roots.sort(byStart).forEach(walk);
  // spans that only refer to each other have no root, still show them
  [...byKey.keys()].sort(byStart).forEach((key) => {
    if (!visited.has(key)) {
      walk(key);
    }
  });
  return rows;
}

/** Rows left after hiding everything below the collapsed ones. */
export function visibleSpanRows(rows: SpanRow[], collapsed: Set<string>) {
  const result: SpanRow[] = [];
  for (let i = 0; i < rows.length; i++) {
    result.push(rows[i]);
    if (collapsed.has(rows[i].key)) {
      i += rows[i].descendants;
    }
  }
  return result;
}

export function summarizeSpans(spans: TraceSpan[]): TraceSummary {
  let start = Infinity;
  let end = -Infinity;
  let errors = 0;
  const services: string[] = [];
  spans.forEach((span) => {
    start = Math.min(start, span.startTime);
    end = Math.max(end, span.endTime);
    if (span.isError) {
      errors++;
    }
    if (!services.includes(span.serviceCode)) {
      services.push(span.serviceCode);
    }
  });
  return spans.length
    ? { start, duration: Math.max(0, end - start), services, errors }
    : { start: 0, duration: 0, services, errors };
}

/** Position of a span on the time axis, in percent. */
export function spanBar(span: TraceSpan, summary: TraceSummary) {
  if (summary.duration <= 0) {
    return { left: 0, width: 100 };
  }
  const left = ((span.startTime - summary.start) / summary.duration) * 100;
  const width = ((span.endTime - span.startTime) / summary.duration) * 100;
  return { left, width: Math.max(0, Math.min(width, 100 - left)) };
}

/**
 * The service name in the logs that belongs to a SkyWalking service.
 * SkyWalking may add a "group::" prefix, logs may carry a pod name such as "order-7d9f-x2k".
 */
export function findLogService(serviceCode: string, logServices: string[]) {
  const name = (serviceCode.split("::").pop() ?? "")
    .split("|")[0]
    .toLowerCase();
  if (!name) {
    return undefined;
  }
  return (
    logServices.find((item) => item.toLowerCase() === name) ??
    logServices.find((item) => item.toLowerCase().startsWith(`${name}-`))
  );
}
