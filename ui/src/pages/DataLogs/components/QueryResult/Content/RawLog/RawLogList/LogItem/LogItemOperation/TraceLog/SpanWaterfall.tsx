import contextStyles from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/ContextLog/index.less";
import api, { TraceKeyValue, TraceSpan } from "@/services/dataLogs";
import {
  CaretDownOutlined,
  CaretRightOutlined,
  ReloadOutlined,
} from "@ant-design/icons";
import { Alert, Button, Empty, Space, Spin, Tag, Typography } from "antd";
import moment from "moment";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useIntl } from "umi";
import styles from "./index.less";
import {
  buildSpanRows,
  spanBar,
  summarizeSpans,
  visibleSpanRows,
} from "./spanTree";

const MAX_ROWS = 1000;
const BAR_COLORS = [
  "#1677ff",
  "#52c41a",
  "#722ed1",
  "#13c2c2",
  "#eb2f96",
  "#fa8c16",
  "#2f54eb",
  "#a0d911",
];

const Field = ({ name, value }: { name: string; value?: string }) =>
  value ? (
    <div className={styles.spanField}>
      <span>{name}</span>
      <pre>{value}</pre>
    </div>
  ) : null;

const Fields = ({ items }: { items: TraceKeyValue[] | null }) => (
  <>
    {(items ?? []).map((item, index) => (
      <Field key={index} name={item.key} value={item.value} />
    ))}
  </>
);

interface SpanWaterfallProps {
  tableId: number;
  traceId: string;
  anchor?: string;
  onShowServiceLogs: (serviceCode: string) => void;
  // span to open and scroll to; a new object repeats the jump
  focus?: { key: string };
}

/** The calls of one trace on a time axis, read from SkyWalking through the backend. */
const SpanWaterfall = ({
  tableId,
  traceId,
  anchor,
  onShowServiceLogs,
  focus,
}: SpanWaterfallProps) => {
  const i18n = useIntl();
  const [spans, setSpans] = useState<TraceSpan[]>();
  const [error, setError] = useState<string>("");
  const [loading, setLoading] = useState<boolean>(false);
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [opened, setOpened] = useState<string>();
  const requestSeqRef = useRef<number>(0);
  const openedRef = useRef<HTMLDivElement>(null);

  const fetchTrace = useCallback(async () => {
    const seq = ++requestSeqRef.current;
    setLoading(true);
    setError("");
    let failure = "";
    let result: TraceSpan[] | undefined;
    try {
      const res = await api.getTraceDetail(tableId, { traceId, anchor });
      if (res?.code === 0) {
        result = res.data?.spans ?? [];
      } else {
        failure = res?.msg || "request failed";
      }
    } catch (e: any) {
      failure = e?.message || "request failed";
    }
    if (seq !== requestSeqRef.current) {
      return;
    }
    setSpans(result);
    setError(failure);
    setLoading(false);
  }, [tableId, traceId, anchor]);

  useEffect(() => {
    void fetchTrace();
    return () => {
      requestSeqRef.current++;
    };
  }, [fetchTrace]);

  useEffect(() => {
    if (focus) {
      setCollapsed(new Set());
      setOpened(focus.key);
    }
  }, [focus]);

  useEffect(() => {
    if (focus && opened === focus.key) {
      openedRef.current?.scrollIntoView({ block: "center" });
    }
  }, [focus, opened]);

  const summary = useMemo(() => summarizeSpans(spans ?? []), [spans]);
  const allRows = useMemo(() => buildSpanRows(spans ?? []), [spans]);
  const rows = useMemo(
    () => visibleSpanRows(allRows, collapsed),
    [allRows, collapsed]
  );

  const toggle = (key: string) => {
    const next = new Set(collapsed);
    if (!next.delete(key)) {
      next.add(key);
    }
    setCollapsed(next);
  };

  return (
    <>
      <div className={contextStyles.toolbar}>
        <Space wrap size={12}>
          <Typography.Text className={styles.traceId} copyable>
            {traceId}
          </Typography.Text>
          <Button
            size="small"
            icon={<ReloadOutlined />}
            onClick={() => void fetchTrace()}
          >
            {i18n.formatMessage({ id: "log.context.refresh" })}
          </Button>
          {allRows.length > 0 ? (
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {i18n.formatMessage(
                { id: "log.trace.detail.summary" },
                {
                  spans: allRows.length,
                  services: summary.services.length,
                  duration: summary.duration,
                  errors: summary.errors,
                }
              )}
            </Typography.Text>
          ) : null}
        </Space>
      </div>
      {error ? (
        <Alert
          type="error"
          showIcon
          banner
          message={i18n.formatMessage({ id: "log.trace.detail.failed" })}
          description={error}
        />
      ) : null}
      {rows.length > MAX_ROWS ? (
        <Alert
          type="warning"
          showIcon
          banner
          message={i18n.formatMessage(
            { id: "log.trace.detail.truncated" },
            { max: MAX_ROWS }
          )}
        />
      ) : null}
      <div className={styles.spans}>
        <Spin spinning={loading}>
          {spans && spans.length === 0 ? (
            <Empty
              style={{ marginTop: 80 }}
              description={i18n.formatMessage({ id: "log.trace.detail.empty" })}
            />
          ) : null}
          {rows.slice(0, MAX_ROWS).map(({ key, span, depth, descendants }) => {
            const bar = spanBar(span, summary);
            const color =
              BAR_COLORS[
                summary.services.indexOf(span.serviceCode) % BAR_COLORS.length
              ];
            const name = span.endpointName || span.peer || span.type;
            return (
              <div key={key} ref={opened === key ? openedRef : undefined}>
                <div
                  className={styles.span}
                  onClick={() => setOpened(opened === key ? undefined : key)}
                >
                  <div
                    className={styles.spanName}
                    style={{ paddingLeft: Math.min(depth, 20) * 14 }}
                    title={`${span.serviceCode} ${name}`}
                  >
                    <span
                      className={styles.spanToggle}
                      onClick={(e) => {
                        e.stopPropagation();
                        if (descendants > 0) {
                          toggle(key);
                        }
                      }}
                    >
                      {descendants > 0 ? (
                        collapsed.has(key) ? (
                          <CaretRightOutlined />
                        ) : (
                          <CaretDownOutlined />
                        )
                      ) : null}
                    </span>
                    <Tag color={color}>{span.serviceCode}</Tag>
                    <span className={span.isError ? styles.spanError : ""}>
                      {name}
                    </span>
                  </div>
                  <div className={styles.spanTrack}>
                    <div
                      className={styles.spanBar}
                      style={{
                        left: `${bar.left}%`,
                        width: `${bar.width}%`,
                        background: span.isError ? "#cf1322" : color,
                      }}
                    />
                  </div>
                  <div className={styles.spanCost}>
                    {span.endTime - span.startTime} ms
                  </div>
                </div>
                {opened === key ? (
                  <div className={styles.spanDetail}>
                    <Button
                      size="small"
                      type="link"
                      style={{ padding: 0 }}
                      onClick={() => onShowServiceLogs(span.serviceCode)}
                    >
                      {i18n.formatMessage({
                        id: "log.trace.detail.serviceLogs",
                      })}
                    </Button>
                    <Field
                      name="Endpoint"
                      value={`${span.endpointName || "-"} (${span.type})`}
                    />
                    <Field
                      name={i18n.formatMessage({
                        id: "log.trace.detail.instance",
                      })}
                      value={span.serviceInstanceName}
                    />
                    <Field
                      name={i18n.formatMessage({ id: "log.trace.detail.peer" })}
                      value={span.peer}
                    />
                    <Field
                      name={i18n.formatMessage({
                        id: "log.trace.detail.component",
                      })}
                      value={span.component}
                    />
                    <Fields items={span.tags} />
                    {span.logs?.length ? (
                      <b>
                        {i18n.formatMessage({ id: "log.trace.detail.events" })}
                      </b>
                    ) : null}
                    {(span.logs ?? []).map((item, index) => (
                      <div key={index}>
                        <div>
                          {moment(item.time).format("YYYY-MM-DD HH:mm:ss.SSS")}
                        </div>
                        <Fields items={item.data} />
                      </div>
                    ))}
                  </div>
                ) : null}
              </div>
            );
          })}
        </Spin>
      </div>
    </>
  );
};

export default SpanWaterfall;
