import logItemStyles from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/index.less";
import api, { LogsContextResponse } from "@/services/dataLogs";
import { ColumnHeightOutlined, ReloadOutlined } from "@ant-design/icons";
import { useModel } from "@umijs/max";
import {
  Button,
  Drawer,
  Empty,
  message,
  Select,
  Space,
  Spin,
  Tag,
  Tooltip,
  Typography,
} from "antd";
import classNames from "classnames";
import moment from "moment";
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useIntl } from "umi";
import styles from "./index.less";
import {
  CONTEXT_DEFAULT_WINDOW,
  CONTEXT_MAX_SIZE,
  CONTEXT_PAGE_SIZE,
  CONTEXT_WINDOW_OPTIONS,
  getContextAnchor,
  getContextLevel,
  getContextMessage,
  getContextScopeFields,
  getContextStack,
  getDefaultScopeField,
  getLevelColor,
  isAnchorLog,
} from "./utils";

interface ContextLogProps {
  log: any;
}

export function formatContextTime(log: any) {
  if (log?._time_nanosecond_) {
    const t = moment(log._time_nanosecond_);
    if (t.isValid()) {
      return t.format("YYYY-MM-DD HH:mm:ss.SSS");
    }
  }
  if (log?._time_second_) {
    const t =
      typeof log._time_second_ === "number"
        ? moment.unix(log._time_second_)
        : moment(log._time_second_);
    if (t.isValid()) {
      return t.format("YYYY-MM-DD HH:mm:ss");
    }
  }
  return "-";
}

const ContextLogDrawer = ({
  log,
  open,
  onClose,
}: {
  log: any;
  open: boolean;
  onClose: () => void;
}) => {
  const i18n = useIntl();
  const { currentLogLibrary } = useModel("dataLogs");
  const tableId = currentLogLibrary?.id;
  const anchor = useMemo(() => getContextAnchor(log), [log]);
  const scopeFields = useMemo(() => getContextScopeFields(log), [log]);

  const [field, setField] = useState<string>(() => getDefaultScopeField(log));
  const [windowSeconds, setWindowSeconds] = useState<number>(
    CONTEXT_DEFAULT_WINDOW
  );
  const [beforeSize, setBeforeSize] = useState<number>(CONTEXT_PAGE_SIZE);
  const [afterSize, setAfterSize] = useState<number>(CONTEXT_PAGE_SIZE);
  const [data, setData] = useState<LogsContextResponse>();
  const [loading, setLoading] = useState<boolean>(false);

  const listRef = useRef<HTMLDivElement>(null);
  const anchorRef = useRef<HTMLDivElement>(null);
  // how to restore the scroll position after the next render
  const scrollModeRef = useRef<"anchor" | "keepBottom" | "none">("anchor");
  const distanceFromBottomRef = useRef<number>(0);
  const requestSeqRef = useRef<number>(0);

  const fetchContext = useCallback(async () => {
    if (!tableId || !anchor) {
      return;
    }
    const seq = ++requestSeqRef.current;
    setLoading(true);
    try {
      const res = await api.getLogsContext(tableId, {
        anchor,
        field: field || undefined,
        value: field ? String(log?.[field] ?? "") : undefined,
        before: beforeSize,
        after: afterSize,
        window: windowSeconds,
      });
      if (seq !== requestSeqRef.current) {
        return;
      }
      if (res?.code === 0) {
        setData(res.data);
      } else {
        scrollModeRef.current = "none";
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
  }, [tableId, anchor, field, windowSeconds, beforeSize, afterSize, log]);

  useEffect(() => {
    if (open) {
      void fetchContext();
    }
  }, [open, fetchContext]);

  const rows = useMemo(
    () => [...(data?.before ?? []), ...(data?.after ?? [])],
    [data]
  );

  // The anchor is the last row of "before" that matches the opened log;
  // fall back to the last "before" row (same or closest earlier time).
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
    const list = listRef.current;
    if (!list || !data) {
      return;
    }
    if (scrollModeRef.current === "anchor") {
      anchorRef.current?.scrollIntoView({ block: "center" });
    } else if (scrollModeRef.current === "keepBottom") {
      // earlier rows were prepended: keep the rows the user was looking at in place
      list.scrollTop = list.scrollHeight - distanceFromBottomRef.current;
    }
    scrollModeRef.current = "none";
  }, [data]);

  const resetAndScrollToAnchor = () => {
    scrollModeRef.current = "anchor";
    setBeforeSize(CONTEXT_PAGE_SIZE);
    setAfterSize(CONTEXT_PAGE_SIZE);
  };

  const loadEarlier = () => {
    const list = listRef.current;
    distanceFromBottomRef.current = list
      ? list.scrollHeight - list.scrollTop
      : 0;
    scrollModeRef.current = "keepBottom";
    setBeforeSize((size) =>
      Math.min(size + CONTEXT_PAGE_SIZE, CONTEXT_MAX_SIZE)
    );
  };

  const loadLater = () => {
    scrollModeRef.current = "none";
    setAfterSize((size) =>
      Math.min(size + CONTEXT_PAGE_SIZE, CONTEXT_MAX_SIZE)
    );
  };

  const beforeCount = data?.before?.length ?? 0;
  const afterCount = data?.after?.length ?? 0;
  const hasMoreEarlier = !!data && beforeCount >= beforeSize;
  const hasMoreLater = !!data && afterCount >= afterSize;

  const renderEdge = (side: "earlier" | "later") => {
    const size = side === "earlier" ? beforeSize : afterSize;
    const hasMore = side === "earlier" ? hasMoreEarlier : hasMoreLater;
    if (!data) {
      return null;
    }
    if (!hasMore) {
      return (
        <div className={styles.edge}>
          {i18n.formatMessage({
            id:
              side === "earlier"
                ? "log.context.noEarlier"
                : "log.context.noLater",
          })}
        </div>
      );
    }
    if (size >= CONTEXT_MAX_SIZE) {
      return (
        <div className={styles.edge}>
          {i18n.formatMessage(
            { id: "log.context.limitReached" },
            { max: CONTEXT_MAX_SIZE }
          )}
        </div>
      );
    }
    return (
      <div className={styles.edge}>
        <Button
          size="small"
          loading={loading}
          onClick={side === "earlier" ? loadEarlier : loadLater}
        >
          {i18n.formatMessage(
            {
              id:
                side === "earlier"
                  ? "log.context.loadEarlier"
                  : "log.context.loadLater",
            },
            { count: CONTEXT_PAGE_SIZE }
          )}
        </Button>
      </div>
    );
  };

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
      title={i18n.formatMessage({ id: "log.context.title" })}
      placement="right"
      width="72%"
      open={open}
      onClose={onClose}
      destroyOnClose
      bodyStyle={{ padding: 0, display: "flex", flexDirection: "column" }}
    >
      <div className={styles.toolbar}>
        <Space wrap size={12}>
          <Space size={6}>
            <span>{i18n.formatMessage({ id: "log.context.field" })}</span>
            <Select
              size="small"
              style={{ minWidth: 260 }}
              value={field}
              showSearch
              optionFilterProp="label"
              onChange={(value) => {
                setField(value);
                resetAndScrollToAnchor();
              }}
              options={[
                {
                  value: "",
                  label: i18n.formatMessage({ id: "log.context.field.none" }),
                },
                ...scopeFields.map((key) => ({
                  value: key,
                  label: `${key} = ${String(log?.[key])}`,
                })),
              ]}
            />
          </Space>
          <Space size={6}>
            <span>{i18n.formatMessage({ id: "log.context.window" })}</span>
            <Select
              size="small"
              style={{ width: 140 }}
              value={windowSeconds}
              onChange={(value) => {
                setWindowSeconds(value);
                resetAndScrollToAnchor();
              }}
              options={CONTEXT_WINDOW_OPTIONS.map((seconds) => ({
                value: seconds,
                label: windowLabel(seconds),
              }))}
            />
          </Space>
          <Button
            size="small"
            icon={<ReloadOutlined />}
            onClick={() => {
              scrollModeRef.current = "anchor";
              void fetchContext();
            }}
          >
            {i18n.formatMessage({ id: "log.context.refresh" })}
          </Button>
          {data ? (
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {i18n.formatMessage(
                { id: "log.context.summary" },
                { total: rows.length, cost: data.cost }
              )}
            </Typography.Text>
          ) : null}
        </Space>
      </div>

      <div className={styles.list} ref={listRef}>
        {!anchor ? (
          <Empty
            style={{ marginTop: 80 }}
            description={i18n.formatMessage({ id: "log.context.noAnchor" })}
          />
        ) : (
          <Spin spinning={loading && !data}>
            {renderEdge("earlier")}
            {rows.map((row, index) => {
              const level = getContextLevel(row);
              const stack = getContextStack(row);
              const isAnchor = index === anchorIndex;
              return (
                <div
                  key={index}
                  ref={isAnchor ? anchorRef : undefined}
                  className={classNames(styles.row, {
                    [styles.anchor]: isAnchor,
                  })}
                >
                  <div className={styles.time}>{formatContextTime(row)}</div>
                  <div className={styles.level}>
                    {level ? (
                      <Tag color={getLevelColor(level)}>{level}</Tag>
                    ) : null}
                  </div>
                  <div className={styles.content}>
                    {isAnchor ? (
                      <Tag color="orange" className={styles.anchorTag}>
                        {i18n.formatMessage({ id: "log.context.anchor" })}
                      </Tag>
                    ) : null}
                    <span className={styles.message}>
                      {getContextMessage(row)}
                    </span>
                    {stack ? <pre className={styles.stack}>{stack}</pre> : null}
                  </div>
                </div>
              );
            })}
            {renderEdge("later")}
          </Spin>
        )}
      </div>
    </Drawer>
  );
};

const ContextLog = ({ log }: ContextLogProps) => {
  const i18n = useIntl();
  const [open, setOpen] = useState<boolean>(false);
  return (
    <>
      <div className={logItemStyles.icon} onClick={() => setOpen(true)}>
        <Tooltip
          title={i18n.formatMessage({ id: "log.item.context" })}
          overlayInnerStyle={{ fontSize: 12 }}
        >
          <a>
            <ColumnHeightOutlined />
          </a>
        </Tooltip>
      </div>
      {open ? (
        <ContextLogDrawer
          log={log}
          open={open}
          onClose={() => setOpen(false)}
        />
      ) : null}
    </>
  );
};

export default ContextLog;
