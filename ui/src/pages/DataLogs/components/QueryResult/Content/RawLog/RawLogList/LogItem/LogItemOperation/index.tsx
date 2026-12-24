import logItemStyles from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/index.less";
import AILog from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/AILog";
import ContextLog from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/ContextLog";
import CopyLog from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/CopyLog";
import CopyRawLog from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/CopyRawLog";
import MoreLog from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/MoreLog";
import TraceLog from "@/pages/DataLogs/components/QueryResult/Content/RawLog/RawLogList/LogItem/LogItemOperation/TraceLog";
import { Space } from "antd";

interface LogItemOperationProps {
  log: any;
}
const LogItemOperation = ({ log }: LogItemOperationProps) => {
  return (
    <div className={logItemStyles.operationLine}>
      <Space>
        <CopyLog log={log} />
        <MoreLog log={log} />
        <CopyRawLog log={log} />
        <ContextLog log={log} />
        <TraceLog log={log} />
        <AILog log={log} />
      </Space>
    </div>
  );
};

export default LogItemOperation;
