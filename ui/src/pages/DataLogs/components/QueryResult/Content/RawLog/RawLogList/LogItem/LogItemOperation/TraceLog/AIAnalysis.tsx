import api, { AIAnalyzeEvidence, AIAnalyzeResult } from "@/services/dataLogs";
import { ExperimentOutlined } from "@ant-design/icons";
import { Alert, Button, Space, Spin, Tag, Typography } from "antd";
import moment from "moment";
import { useEffect, useRef, useState } from "react";
import { useIntl } from "umi";
import styles from "./index.less";

const CONFIDENCE_COLORS: Record<string, string> = {
  high: "green",
  medium: "orange",
  low: "default",
};

const formatTime = (value: string) => {
  const time = moment(value, moment.ISO_8601);
  return time.isValid() ? time.format("YYYY-MM-DD HH:mm:ss.SSS") : value;
};

interface AIAnalysisProps {
  tableId: number;
  anchor: string;
  // only used by the backend to recognise the selected log, never sent to the model
  message: string;
  field?: string;
  value?: string;
  isTrace: boolean;
  onOpenEvidence?: (evidence: AIAnalyzeEvidence) => void;
}

/** Nothing is sent before the user presses the button. */
const AIAnalysis = ({
  tableId,
  anchor,
  message,
  field,
  value,
  isTrace,
  onOpenEvidence,
}: AIAnalysisProps) => {
  const i18n = useIntl();
  const [loading, setLoading] = useState<boolean>(false);
  const [error, setError] = useState<string>("");
  const [result, setResult] = useState<AIAnalyzeResult>();
  const aliveRef = useRef<boolean>(true);
  useEffect(() => {
    aliveRef.current = true;
    return () => {
      aliveRef.current = false;
    };
  }, []);

  const analyze = async (refresh: boolean) => {
    setLoading(true);
    setError("");
    let failure = "";
    let data: AIAnalyzeResult | undefined;
    try {
      const res = await api.analyzeLog(tableId, {
        anchor,
        message,
        field: field ?? "",
        value: value ?? "",
        isTrace,
        refresh,
      });
      if (res?.code === 0) {
        data = res.data;
      } else {
        failure = res?.msg || "request failed";
      }
    } catch (e: any) {
      failure = e?.message || "request failed";
    }
    if (!aliveRef.current) {
      return;
    }
    if (data) {
      setResult(data);
    }
    setError(failure);
    setLoading(false);
  };

  const list = (titleId: string, items: string[]) =>
    items.length > 0 ? (
      <div className={styles.aiSection}>
        <b>{i18n.formatMessage({ id: titleId })}</b>
        <ul>
          {items.map((item, index) => (
            <li key={index}>{item}</li>
          ))}
        </ul>
      </div>
    ) : null;

  return (
    <div className={styles.ai}>
      <Space wrap size={12}>
        <Button
          type="primary"
          icon={<ExperimentOutlined />}
          loading={loading}
          onClick={() => void analyze(!!result)}
        >
          {i18n.formatMessage({ id: result ? "log.ai.retry" : "log.ai.start" })}
        </Button>
        <Typography.Text type="secondary">
          {i18n.formatMessage({ id: "log.ai.notice" })}
        </Typography.Text>
      </Space>
      {error ? (
        <Alert
          type="error"
          showIcon
          message={error}
          style={{ marginTop: 12 }}
        />
      ) : null}
      <Spin
        spinning={loading}
        tip={i18n.formatMessage({ id: "log.ai.running" })}
      >
        <div style={{ minHeight: 120 }}>
          {result ? (
            <>
              <div className={styles.aiSection}>
                <Space>
                  <b>{i18n.formatMessage({ id: "log.ai.conclusion" })}</b>
                  <Tag color={CONFIDENCE_COLORS[result.confidence]}>
                    {i18n.formatMessage({
                      id: `log.ai.confidence.${result.confidence}`,
                    })}
                  </Tag>
                </Space>
                <div className={styles.aiText}>{result.conclusion}</div>
              </div>
              {result.evidence.length > 0 ? (
                <div className={styles.aiSection}>
                  <b>{i18n.formatMessage({ id: "log.ai.evidence" })}</b>
                  {result.evidence.map((item) => (
                    <div key={item.id} className={styles.aiEvidence}>
                      <Space wrap size={8}>
                        {onOpenEvidence ? (
                          <a onClick={() => onOpenEvidence(item)}>{item.id}</a>
                        ) : (
                          <span>{item.id}</span>
                        )}
                        <Typography.Text type="secondary">
                          {formatTime(item.time)}
                        </Typography.Text>
                        {item.service ? <Tag>{item.service}</Tag> : null}
                      </Space>
                      <div className={styles.aiText}>{item.reason}</div>
                      <pre>{item.summary}</pre>
                    </div>
                  ))}
                </div>
              ) : null}
              {list("log.ai.suggestions", result.suggestions)}
              {list("log.ai.unknowns", result.unknowns)}
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {i18n.formatMessage(
                  { id: "log.ai.footer" },
                  {
                    model: result.model,
                    logs: result.logCount,
                    spans: result.spanCount,
                  }
                )}
                {result.cached
                  ? ` ${i18n.formatMessage({ id: "log.ai.cached" })}`
                  : ""}
              </Typography.Text>
            </>
          ) : null}
        </div>
      </Spin>
    </div>
  );
};

export default AIAnalysis;
