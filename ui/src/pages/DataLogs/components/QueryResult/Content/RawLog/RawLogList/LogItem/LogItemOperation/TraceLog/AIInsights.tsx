import { AIServiceMetrics, AITraceCompare } from "@/services/dataLogs";
import { Collapse, Table, Tag, Typography } from "antd";
import { useIntl } from "umi";
import styles from "./index.less";

const STATUS_COLORS = { slower: "red", new: "orange", missing: "default" };

export const formatMetric = (value: number | null, unit: string) => {
  if (value === null) {
    return "-";
  }
  switch (unit) {
    case "bytes":
      return `${Math.round(value / 1048576)} MB`;
    case "%":
      return `${value.toFixed(2)}%`;
    case "ms":
      return `${Math.round(value)} ms`;
    case "ms/min":
      return `${Math.round(value)} ms/min`;
    default:
      return String(Math.round(value));
  }
};

export const MetricsTables = ({ data }: { data: AIServiceMetrics[] }) => {
  const i18n = useIntl();
  const text = (id: string) => i18n.formatMessage({ id: `log.ai.${id}` });
  return (
    <Collapse size="small" className={styles.aiSection}>
      <Collapse.Panel key="metrics" header={<b>{text("metrics")}</b>}>
        {data.map((service, index) => (
          <div key={index} style={{ marginTop: 8 }}>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {[service.service, service.instance, service.endpoint]
                .filter(Boolean)
                .join(" / ")}
            </Typography.Text>
            <Table
              size="small"
              pagination={false}
              rowKey="name"
              dataSource={service.items}
              columns={[
                {
                  title: text("metrics.name"),
                  dataIndex: "name",
                  render: (name: string) =>
                    i18n.formatMessage({
                      id: `log.ai.metric.${name}`,
                      defaultMessage: name,
                    }),
                },
                {
                  title: text("metrics.recent"),
                  render: (_, item) => formatMetric(item.recent, item.unit),
                },
                {
                  title: text("metrics.before"),
                  render: (_, item) => formatMetric(item.before, item.unit),
                },
                {
                  title: text("metrics.range"),
                  render: (_, item) =>
                    `${formatMetric(item.min, item.unit)} ~ ${formatMetric(
                      item.max,
                      item.unit
                    )}`,
                },
              ]}
            />
          </div>
        ))}
      </Collapse.Panel>
    </Collapse>
  );
};

export const TraceCompareTable = ({ data }: { data: AITraceCompare }) => {
  const i18n = useIntl();
  const text = (id: string) => i18n.formatMessage({ id: `log.ai.${id}` });
  return (
    <div className={styles.aiSection}>
      <b>{text("compare")}</b>
      <div className={styles.aiText}>
        {i18n.formatMessage(
          { id: "log.ai.compare.summary" },
          {
            endpoint: data.endpoint,
            current: data.current,
            normal: data.normal,
            samples: data.samples,
          }
        )}
      </div>
      {data.steps.length > 0 ? (
        <Table
          size="small"
          pagination={false}
          style={{ marginTop: 8 }}
          rowKey={(item) => [item.service, item.type, item.name].join("|")}
          dataSource={data.steps}
          columns={[
            {
              title: text("compare.step"),
              render: (_, item) => (
                <>
                  <Tag color={STATUS_COLORS[item.status]}>
                    {text(`compare.${item.status}`)}
                  </Tag>
                  <Typography.Text type="secondary">
                    {item.service}
                  </Typography.Text>{" "}
                  <span style={{ wordBreak: "break-all" }}>{item.name}</span>
                </>
              ),
            },
            {
              title: text("compare.current"),
              width: 110,
              render: (_, item) =>
                item.status === "missing" ? "-" : `${item.currentSelf} ms`,
            },
            {
              title: text("compare.normal"),
              width: 110,
              render: (_, item) =>
                item.status === "new" ? "-" : `${item.normalSelf} ms`,
            },
            {
              title: text("compare.count"),
              width: 110,
              render: (_, item) => `${item.count} / ${item.normalCount}`,
            },
          ]}
        />
      ) : (
        <Typography.Text type="secondary">
          {text("compare.none")}
        </Typography.Text>
      )}
    </div>
  );
};
