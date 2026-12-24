import logItemStyles from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/index.less";
import { formatContextTime } from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/ContextLog";
import contextStyles from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/ContextLog/index.less";
import {
  getContextAnchor,
  getContextLevel,
  getContextMessage,
  getContextStack,
  getLevelColor,
  getLogText,
  isAnchorLog,
  isErrorLog,
} from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/ContextLog/utils";
import api, {
  AIAnalyzeEvidence,
  LogsContextResponse,
} from "@/services/dataLogs";
import {
  ApartmentOutlined,
  ExperimentOutlined,
  ExportOutlined,
  ReloadOutlined,
} from "@ant-design/icons";
import { useModel } from "@umijs/max";
import {
  Alert,
  Button,
  Drawer,
  Empty,
  message,
  Segmented,
  Select,
  Space,
  Spin,
  Tag,
  Tooltip,
  Typography,
} from "antd";
import classNames from "classnames";
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useIntl } from "umi";
import AIAnalysis from "./AIAnalysis";
import styles from "./index.less";
import { findLogService } from "./spanTree";
import SpanWaterfall from "./SpanWaterfall";
import useTraceConfig from "./useTraceConfig";
import {
  buildTraceUrl,
  getTraceField,
  getTraceService,
  getTraceServices,
  TRACE_DEFAULT_WINDOW,
  TRACE_LOGS_SIDE_SIZE,
  TRACE_WINDOW_OPTIONS,
} from "./utils";

const SERVICE_COLORS = [
  "blue",
  "green",
  "purple",
  "cyan",
  "magenta",
  "geekblue",
  "volcano",
  "gold",
  "lime",
];

const TraceLogDrawer = ({
  log,
  traceField,
  traceId,
  traceUrl,
  detailEnabled,
  aiEnabled,
  initialTab,
  open,
  onClose,
}: {
  log: any;
  traceField: string;
  traceId: string;
  traceUrl: string;
  detailEnabled: boolean;
  aiEnabled: boolean;
  initialTab: string;
  open: boolean;
  onClose: () => void;
}) => {
  const i18n = useIntl();
  const { currentLogLibrary } = useModel("dataLogs");
  const tableId = currentLogLibrary?.id;
  const anchor = useMemo(() => getContextAnchor(log), [log]);

  const [windowSeconds, setWindowSeconds] =
    useState<number>(TRACE_DEFAULT_WINDOW);
  const [data, setData] = useState<LogsContextResponse>();
  const [loading, setLoading] = useState<boolean>(false);
  const [tab, setTab] = useState<string>(initialTab);
  const [focusSpan, setFocusSpan] = useState<{ key: string }>();
  // row opened from the evidence of the AI analysis
  const [focusIndex, setFocusIndex] = useState<number>();
  const [serviceFilter, setServiceFilter] = useState<string>();
  const anchorRef = useRef<HTMLDivElement>(null);
  const focusRef = useRef<HTMLDivElement>(null);
  const requestSeqRef = useRef<number>(0);

  // All logs of one trace around the opened log: the context query scoped by the trace id field.
  const fetchTraceLogs = useCallback(async () => {
    if (!tableId || !anchor) {
      return;
    }
    const seq = ++requestSeqRef.current;
    setLoading(true);
    try {
      const res = await api.getLogsContext(tableId, {
        anchor,
        field: traceField,
        value: traceId,
        before: TRACE_LOGS_SIDE_SIZE,
        after: TRACE_LOGS_SIDE_SIZE,
        window: windowSeconds,
      });
      if (seq !== requestSeqRef.current) {
        return;
      }
      if (res?.code === 0) {
        setData(res.data);
        setFocusIndex(undefined);
      } else {
        message.error(res?.msg || "request failed");
      }
    } catch (e: any) {
      if (seq === requestSeqRef.current) {
        message.error(e?.message || "request failed");
      }
    } finally {
      if (seq === requestSeqRef.current) {
        setLoading(false);
      }
    }
  }, [tableId, anchor, traceField, traceId, windowSeconds]);

  useEffect(() => {
    if (open) {
      void fetchTraceLogs();
    }
  }, [open, fetchTraceLogs]);

  const rows = useMemo(
    () => [...(data?.before ?? []), ...(data?.after ?? [])],
    [data]
  );
  const services = useMemo(() => getTraceServices(rows), [rows]);
  const serviceColor = (service: string) =>
    SERVICE_COLORS[services.indexOf(service) % SERVICE_COLORS.length];

  const anchorIndex = useMemo(() => {
    const before = data?.before ?? [];
    for (let i = before.length - 1; i >= 0; i--) {
      if (isAnchorLog(before[i], log)) {
        return i;
      }
    }
    return before.length - 1;
  }, [data, log]);

  useLayoutEffect(() => {
    if (data) {
      (focusRef.current ?? anchorRef.current)?.scrollIntoView({
        block: "center",
      });
    }
  }, [data, tab, focusIndex]);

  const openEvidence = (evidence: AIAnalyzeEvidence) => {
    if (evidence.type === "span") {
      setFocusSpan({ key: evidence.spanKey });
      setTab("trace");
      return;
    }
    const sameTime = rows
      .map((row, index) => ({ row, index }))
      .filter(({ row }) => getContextAnchor(row) === evidence.time);
    // several logs can share a time, the summary starts with the message
    const found =
      sameTime.find(({ row }) =>
        evidence.summary.startsWith(getContextMessage(row).slice(0, 40))
      ) ?? sameTime[0];
    if (!found) {
      message.info(i18n.formatMessage({ id: "log.ai.evidenceNotFound" }));
      return;
    }
    setServiceFilter(undefined);
    setFocusIndex(found.index);
    setTab("logs");
  };

  const tabs = [
    ...(detailEnabled ? ["trace"] : []),
    "logs",
    ...(aiEnabled ? ["ai"] : []),
  ];

  const showServiceLogs = (serviceCode: string) => {
    const service = findLogService(serviceCode, services);
    if (!service) {
      message.info(
        i18n.formatMessage(
          { id: "log.trace.detail.noServiceLogs" },
          { service: serviceCode }
        )
      );
      return;
    }
    setServiceFilter(service);
    setTab("logs");
  };

  const truncated =
    !!data &&
    ((data.before?.length ?? 0) >= TRACE_LOGS_SIDE_SIZE ||
      (data.after?.length ?? 0) >= TRACE_LOGS_SIDE_SIZE);

  const windowLabel = (seconds: number) =>
    seconds < 3600
      ? i18n.formatMessage(
          { id: "log.context.window.minutes" },
          { n: seconds / 60 }
        )
      : i18n.formatMessage(
          { id: "log.context.window.hours" },
          { n: seconds / 3600 }
        );

  return (
    <Drawer
      title={
        <Space size={16}>
          {i18n.formatMessage({
            id: detailEnabled ? "log.trace.titleWithDetail" : "log.trace.title",
          })}
          {tabs.length > 1 ? (
            <Segmented
              size="small"
              value={tab}
              onChange={(value) => setTab(String(value))}
              options={tabs.map((item) => ({
                value: item,
                label: i18n.formatMessage({
                  id: item === "ai" ? "log.ai.title" : `log.trace.tab.${item}`,
                }),
              }))}
            />
          ) : null}
        </Space>
      }
      placement="right"
      width="72%"
      open={open}
      onClose={onClose}
      destroyOnClose
      bodyStyle={{ padding: 0, display: "flex", flexDirection: "column" }}
      extra={
        traceUrl ? (
          <Button
            type="primary"
            size="small"
            icon={<ExportOutlined />}
            href={traceUrl}
            target="_blank"
            rel="noopener noreferrer"
          >
            {i18n.formatMessage({ id: "log.trace.openSkywalking" })}
          </Button>
        ) : null
      }
    >
      {detailEnabled && tableId ? (
        <div
          className={styles.pane}
          style={{ display: tab === "trace" ? undefined : "none" }}
        >
          <SpanWaterfall
            tableId={tableId}
            traceId={traceId}
            anchor={anchor}
            onShowServiceLogs={showServiceLogs}
            focus={focusSpan}
          />
        </div>
      ) : null}
      {aiEnabled && tableId && anchor ? (
        <div
          className={styles.pane}
          style={{ display: tab === "ai" ? undefined : "none" }}
        >
          <AIAnalysis
            tableId={tableId}
            anchor={anchor}
            message={getLogText(log)}
            field={traceField}
            value={traceId}
            isTrace
            onOpenEvidence={openEvidence}
          />
        </div>
      ) : null}
      <div
        className={styles.pane}
        style={{ display: tab === "logs" ? undefined : "none" }}
      >
        <div className={contextStyles.toolbar}>
          <Space wrap size={12}>
            <Space size={6}>
              <span>{traceField}</span>
              <Typography.Text className={styles.traceId} copyable>
                {traceId}
              </Typography.Text>
            </Space>
            <Space size={6}>
              <span>{i18n.formatMessage({ id: "log.context.window" })}</span>
              <Select
                size="small"
                style={{ width: 140 }}
                value={windowSeconds}
                onChange={setWindowSeconds}
                options={TRACE_WINDOW_OPTIONS.map((seconds) => ({
                  value: seconds,
                  label: windowLabel(seconds),
                }))}
              />
            </Space>
            <Button
              size="small"
              icon={<ReloadOutlined />}
              onClick={() => void fetchTraceLogs()}
            >
              {i18n.formatMessage({ id: "log.context.refresh" })}
            </Button>
            {data ? (
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {i18n.formatMessage(
                  { id: "log.trace.summary" },
                  {
                    total: rows.length,
                    services: services.length,
                    cost: data.cost,
                  }
                )}
              </Typography.Text>
            ) : null}
          </Space>
        </div>

        {services.length > 0 ? (
          <div className={styles.services}>
            {services.map((service) => (
              <Tag
                key={service}
                color={serviceColor(service)}
                style={{
                  cursor: "pointer",
                  opacity:
                    serviceFilter && serviceFilter !== service
                      ? 0.4
                      : undefined,
                }}
                onClick={() =>
                  setServiceFilter(
                    serviceFilter === service ? undefined : service
                  )
                }
              >
                {service}
              </Tag>
            ))}
          </div>
        ) : null}

        {truncated ? (
          <Alert
            type="warning"
            showIcon
            banner
            message={i18n.formatMessage(
              { id: "log.trace.truncated" },
              { max: TRACE_LOGS_SIDE_SIZE }
            )}
          />
        ) : null}

        <div className={contextStyles.list}>
          {!anchor ? (
            <Empty
              style={{ marginTop: 80 }}
              description={i18n.formatMessage({ id: "log.context.noAnchor" })}
            />
          ) : (
            <Spin spinning={loading}>
              {data && rows.length === 0 ? (
                <Empty style={{ marginTop: 80 }} />
              ) : null}
              {rows.map((row, index) => {
                const level = getContextLevel(row);
                const stack = getContextStack(row);
                const service = getTraceService(row);
                const isAnchor = index === anchorIndex;
                if (serviceFilter && service !== serviceFilter) {
                  return null;
                }
                return (
                  <div
                    key={index}
                    ref={
                      index === focusIndex
                        ? focusRef
                        : isAnchor
                        ? anchorRef
                        : undefined
                    }
                    className={classNames(contextStyles.row, {
                      [contextStyles.anchor]: isAnchor || index === focusIndex,
                    })}
                  >
                    <div className={contextStyles.time}>
                      {formatContextTime(row)}
                    </div>
                    <div className={styles.service}>
                      {service ? (
                        <Tooltip title={service}>
                          <Tag color={serviceColor(service)}>{service}</Tag>
                        </Tooltip>
                      ) : null}
                    </div>
                    <div className={contextStyles.level}>
                      {level ? (
                        <Tag color={getLevelColor(level)}>{level}</Tag>
                      ) : null}
                    </div>
                    <div className={contextStyles.content}>
                      {isAnchor ? (
                        <Tag color="orange" className={contextStyles.anchorTag}>
                          {i18n.formatMessage({ id: "log.context.anchor" })}
                        </Tag>
                      ) : null}
                      <span className={contextStyles.message}>
                        {getContextMessage(row)}
                      </span>
                      {stack ? (
                        <pre className={contextStyles.stack}>{stack}</pre>
                      ) : null}
                    </div>
                  </div>
                );
              })}
            </Spin>
          )}
        </div>
      </div>
    </Drawer>
  );
};

interface TraceLogProps {
  log: any;
}

/** Shown only for logs that carry a real trace id. */
const TraceLog = ({ log }: TraceLogProps) => {
  const i18n = useIntl();
  const config = useTraceConfig();
  // the tab to open the drawer with, undefined while it is closed
  const [openTab, setOpenTab] = useState<string>();
  const trace = useMemo(() => getTraceField(log, config), [log, config]);
  if (!trace) {
    return null;
  }
  const traceUrl = buildTraceUrl(config.skywalkingUrl, trace.traceId);
  return (
    <>
      <div
        className={logItemStyles.icon}
        onClick={() => setOpenTab(config.detailEnabled ? "trace" : "logs")}
      >
        <Tooltip
          title={i18n.formatMessage({ id: "log.item.trace" })}
          overlayInnerStyle={{ fontSize: 12 }}
        >
          <a>
            <ApartmentOutlined />
          </a>
        </Tooltip>
      </div>
      {config.aiEnabled && isErrorLog(log) ? (
        <div className={logItemStyles.icon} onClick={() => setOpenTab("ai")}>
          <Tooltip
            title={i18n.formatMessage({ id: "log.ai.title" })}
            overlayInnerStyle={{ fontSize: 12 }}
          >
            <a>
              <ExperimentOutlined />
            </a>
          </Tooltip>
        </div>
      ) : null}
      {openTab ? (
        <TraceLogDrawer
          log={log}
          traceField={trace.field}
          traceId={trace.traceId}
          traceUrl={traceUrl}
          detailEnabled={config.detailEnabled}
          aiEnabled={config.aiEnabled}
          initialTab={openTab}
          open
          onClose={() => setOpenTab(undefined)}
        />
      ) : null}
    </>
  );
};

export default TraceLog;
