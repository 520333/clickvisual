import api, {
  AIAnalyzeEvidence,
  AIAnalyzeResult,
  AIAnswer,
  AIEvent,
  AILogHistory,
  AIStep,
} from "@/services/dataLogs";
import {
  CheckCircleOutlined,
  CloseCircleOutlined,
  ExperimentOutlined,
  LoadingOutlined,
} from "@ant-design/icons";
import { Alert, Button, Input, Space, Tag, Typography } from "antd";
import moment from "moment";
import { useEffect, useRef, useState } from "react";
import { useIntl } from "umi";
import { MetricsTables, TraceCompareTable } from "./AIInsights";
import styles from "./index.less";

const CONFIDENCE_COLORS: Record<string, string> = {
  high: "green",
  medium: "orange",
  low: "default",
};

const MAX_QUESTION = 500;
// the server keeps the last five: the conclusion and four questions
const SENT_QUESTIONS = 4;

const TOOLS = [
  "list_log_libraries",
  "search_logs",
  "count_logs",
  "get_log_context",
  "get_trace",
  "get_service_metrics",
];

const STEP_ICONS = {
  running: <LoadingOutlined />,
  done: <CheckCircleOutlined style={{ color: "#52c41a" }} />,
  failed: <CloseCircleOutlined style={{ color: "#faad14" }} />,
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
  // what is being worked on: the analysis or a question about it
  const [running, setRunning] = useState<"analyze" | "ask">();
  const [stage, setStage] = useState<string>("");
  const [steps, setSteps] = useState<AIStep[]>([]);
  const [question, setQuestion] = useState<string>("");
  const [talk, setTalk] = useState<{ question: string; answer: AIAnswer }[]>(
    []
  );
  const [error, setError] = useState<string>("");
  const [result, setResult] = useState<AIAnalyzeResult>();
  // closing the page also stops the work on the server
  const abortRef = useRef<AbortController>();
  useEffect(() => () => abortRef.current?.abort(), []);

  const run = async (
    kind: "analyze" | "ask",
    extra: { refresh?: boolean; question?: string }
  ) => {
    const abort = new AbortController();
    abortRef.current = abort;
    setRunning(kind);
    setStage("");
    setSteps([]);
    setError("");
    let failure = "";
    let finished = false;
    const usedQueries =
      (result?.steps?.length ?? 0) +
      talk.reduce((sum, item) => sum + item.answer.steps.length, 0);
    const onEvent = (event: AIEvent) => {
      if (abort.signal.aborted) {
        return;
      }
      if (event.type === "stage") {
        setStage(event.stage ?? "");
      } else if (event.type === "step" && event.step) {
        const step = event.step;
        setSteps((list) => [
          ...list.filter((item) => item.id !== step.id),
          step,
        ]);
      } else if (event.type === "result" && event.result) {
        finished = true;
        setResult(event.result);
        setTalk([]);
      } else if (event.type === "answer" && event.answer) {
        finished = true;
        const answer = event.answer;
        setTalk((list) => [
          ...list,
          { question: extra.question ?? "", answer },
        ]);
        setQuestion("");
      } else if (event.type === "error") {
        finished = true;
        failure = event.message || "request failed";
      }
    };
    try {
      await api.analyzeLog(
        tableId,
        {
          anchor,
          message,
          field: field ?? "",
          value: value ?? "",
          isTrace,
          ...extra,
          ...(kind === "ask" && result
            ? {
                queryOffset: usedQueries,
                turns: [
                  {
                    question: "",
                    answer: [result.conclusion, ...result.suggestions].join(
                      "\n"
                    ),
                  },
                  ...talk.slice(-SENT_QUESTIONS).map((item) => ({
                    question: item.question,
                    answer: item.answer.text,
                  })),
                ],
              }
            : {}),
        },
        onEvent,
        abort.signal
      );
      if (!finished) {
        failure = i18n.formatMessage({ id: "log.ai.interrupted" });
      }
    } catch (e: any) {
      failure = e?.message || "request failed";
    }
    if (abort.signal.aborted) {
      return;
    }
    setError(failure);
    setRunning(undefined);
  };

  const ask = () => {
    const text = question.trim();
    if (text && !running) {
      void run("ask", { question: text });
    }
  };

  const stepList = (items: AIStep[]) =>
    items.map((step) => (
      <div key={step.id} className={styles.aiStep}>
        {STEP_ICONS[step.status]}
        <span>{step.id}</span>
        <span>
          {TOOLS.includes(step.tool)
            ? i18n.formatMessage({ id: `log.ai.tool.${step.tool}` })
            : step.tool}
        </span>
        <Typography.Text
          type="secondary"
          ellipsis={{ tooltip: step.arguments }}
          style={{ flex: 1, fontSize: 12 }}
        >
          {step.arguments}
        </Typography.Text>
        {step.status === "running" ? null : (
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {(step.costMs / 1000).toFixed(1)}s
          </Typography.Text>
        )}
      </div>
    ));

  const progress = (
    <div className={styles.aiSection}>
      {stepList(steps)}
      {steps.some((step) => step.status === "running") ? null : (
        <div className={styles.aiStep}>
          <LoadingOutlined />
          {i18n.formatMessage({
            id: stage === "collect" ? "log.ai.collecting" : "log.ai.running",
          })}
        </div>
      )}
    </div>
  );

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

  const history = (data: AILogHistory) => {
    const time = (sec: number) => moment.unix(sec).format("MM-DD HH:mm:ss");
    const text = (id: string, values: Record<string, string | number>) =>
      i18n.formatMessage({ id: `log.ai.history.${id}` }, values);
    const lines = [
      text("total", {
        start: time(data.start),
        end: time(data.end),
        total: data.total,
        first: time(data.first),
      }),
      text("recent", { hour: data.lastHour, day: data.lastDay }) +
        (data.hasYesterday ? text("yesterday", { count: data.yesterday }) : ""),
      text("after", { end: time(data.end), count: data.after }),
      ...data.groups.map(
        (group) =>
          `${group.field}: ` +
          group.items.map((item) => `${item.value} (${item.count})`).join(", ")
      ),
    ];
    return (
      <div className={styles.aiSection}>
        <b>{i18n.formatMessage({ id: "log.ai.history" })}</b>
        <ul>
          {lines.map((item, index) => (
            <li key={index}>{item}</li>
          ))}
        </ul>
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          {text("match", { text: data.contains.join(" | ") })}
        </Typography.Text>
      </div>
    );
  };

  return (
    <div className={styles.ai}>
      <Space wrap size={12}>
        <Button
          type="primary"
          icon={<ExperimentOutlined />}
          loading={running === "analyze"}
          disabled={running === "ask"}
          onClick={() => void run("analyze", { refresh: !!result })}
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
      {running === "analyze" ? progress : null}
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
                    {onOpenEvidence &&
                    (item.type === "log" || item.type === "span") ? (
                      <a onClick={() => onOpenEvidence(item)}>{item.id}</a>
                    ) : (
                      <span>{item.id}</span>
                    )}
                    {item.time ? (
                      <Typography.Text type="secondary">
                        {formatTime(item.time)}
                      </Typography.Text>
                    ) : null}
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
          {result.compare ? <TraceCompareTable data={result.compare} /> : null}
          {result.history ? history(result.history) : null}
          {result.metrics?.length ? (
            <MetricsTables data={result.metrics} />
          ) : null}
          {result.steps?.length ? (
            <div className={styles.aiSection}>
              <b>{i18n.formatMessage({ id: "log.ai.queries" })}</b>
              {stepList(result.steps)}
            </div>
          ) : null}
          {result.toolsUnsupported ? (
            <Alert
              type="info"
              showIcon
              message={i18n.formatMessage({ id: "log.ai.toolsUnsupported" })}
              style={{ marginBottom: 12 }}
            />
          ) : null}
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
          <div className={styles.aiSection}>
            {talk.map((item, index) => (
              <div key={index} className={styles.aiTurn}>
                <div className={styles.aiQuestion}>{item.question}</div>
                {stepList(item.answer.steps)}
                <div className={styles.aiText}>{item.answer.text}</div>
              </div>
            ))}
            {running === "ask" ? (
              <div className={styles.aiTurn}>
                <div className={styles.aiQuestion}>{question.trim()}</div>
                {progress}
              </div>
            ) : null}
            <Input.TextArea
              value={question}
              maxLength={MAX_QUESTION}
              autoSize={{ minRows: 2, maxRows: 6 }}
              disabled={!!running}
              placeholder={i18n.formatMessage({ id: "log.ai.askPlaceholder" })}
              onChange={(e) => setQuestion(e.target.value)}
              onPressEnter={(e) => {
                // Enter also confirms the text of a Chinese input method
                if (!e.shiftKey && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  ask();
                }
              }}
            />
            <Button
              style={{ marginTop: 8 }}
              loading={running === "ask"}
              disabled={!question.trim() || running === "analyze"}
              onClick={ask}
            >
              {i18n.formatMessage({ id: "log.ai.ask" })}
            </Button>
          </div>
        </>
      ) : null}
    </div>
  );
};

export default AIAnalysis;
