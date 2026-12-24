import logItemStyles from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/index.less";
import {
  getContextAnchor,
  getDefaultScopeField,
  getLogText,
  isErrorLog,
} from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/ContextLog/utils";
import AIAnalysis from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/TraceLog/AIAnalysis";
import useTraceConfig from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/TraceLog/useTraceConfig";
import { getTraceField } from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/TraceLog/utils";
import { ExperimentOutlined } from "@ant-design/icons";
import { useModel } from "@umijs/max";
import { Drawer, Tooltip } from "antd";
import { useState } from "react";
import { useIntl } from "umi";

/** AI analysis of an error log without a trace. Logs with one are handled by the trace drawer. */
const AILog = ({ log }: { log: any }) => {
  const i18n = useIntl();
  const config = useTraceConfig();
  const { currentLogLibrary } = useModel("dataLogs");
  const [open, setOpen] = useState<boolean>(false);
  if (!config.aiEnabled) {
    return null;
  }
  const tableId = currentLogLibrary?.id;
  const anchor = getContextAnchor(log);
  if (!tableId || !anchor || !isErrorLog(log) || getTraceField(log, config)) {
    return null;
  }
  const field = getDefaultScopeField(log);
  return (
    <>
      <div className={logItemStyles.icon} onClick={() => setOpen(true)}>
        <Tooltip
          title={i18n.formatMessage({ id: "log.ai.title" })}
          overlayInnerStyle={{ fontSize: 12 }}
        >
          <a>
            <ExperimentOutlined />
          </a>
        </Tooltip>
      </div>
      {open ? (
        <Drawer
          title={i18n.formatMessage({ id: "log.ai.title" })}
          placement="right"
          width="60%"
          open={open}
          onClose={() => setOpen(false)}
          destroyOnClose
          bodyStyle={{ padding: 0, display: "flex", flexDirection: "column" }}
        >
          <AIAnalysis
            tableId={tableId}
            anchor={anchor}
            message={getLogText(log)}
            field={field}
            value={field ? String(log[field]) : ""}
            isTrace={false}
          />
        </Drawer>
      ) : null}
    </>
  );
};

export default AILog;
