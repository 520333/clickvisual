import api from "@/services/dataLogs";
import { useEffect, useState } from "react";
import {
  DEFAULT_TRACE_CONFIG,
  normalizeTraceConfig,
  TraceConfig,
} from "./utils";

// Every log row and field menu asks for the config; fetch it once per page load.
let cached: TraceConfig | undefined;
let pending: Promise<TraceConfig> | undefined;

function loadTraceConfig(): Promise<TraceConfig> {
  if (cached) {
    return Promise.resolve(cached);
  }
  if (!pending) {
    pending = api
      .getTraceConfig()
      .then((res) => {
        cached =
          res?.code === 0
            ? normalizeTraceConfig(res.data)
            : DEFAULT_TRACE_CONFIG;
        return cached;
      })
      .catch(() => {
        // allow a retry on the next mount, keep working with the defaults meanwhile
        pending = undefined;
        return DEFAULT_TRACE_CONFIG;
      });
  }
  return pending;
}

export default function useTraceConfig(): TraceConfig {
  const [config, setConfig] = useState<TraceConfig>(
    cached ?? DEFAULT_TRACE_CONFIG
  );
  useEffect(() => {
    if (cached) {
      return;
    }
    let alive = true;
    void loadTraceConfig().then((value) => {
      if (alive) {
        setConfig(value);
      }
    });
    return () => {
      alive = false;
    };
  }, []);
  return config;
}
