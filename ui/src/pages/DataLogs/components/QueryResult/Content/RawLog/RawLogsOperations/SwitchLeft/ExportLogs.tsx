import { downloadFile } from "@/utils/excel";
import { DownloadOutlined } from "@ant-design/icons";
import { useModel } from "@umijs/max";
import { Button, Dropdown, message, Tooltip } from "antd";
import dayjs from "dayjs";
import { useState } from "react";
import { useIntl } from "umi";

const FORMATS = ["log", "xlsx", "jsonl"] as const;

const ExportLogs = () => {
  const i18n = useIntl();
  const { currentLogLibrary, logCount, doExportLogs } = useModel("dataLogs");
  const [loading, setLoading] = useState(false);

  const handleExport = async (key: string) => {
    if (!currentLogLibrary?.id || loading) return;
    const [scope, format] = key.split(":");
    setLoading(true);
    try {
      const { blob, rows, total } = await doExportLogs(
        currentLogLibrary.id,
        format,
        scope === "page"
      );
      const time = dayjs().format("YYYYMMDD-HHmmss");
      downloadFile(blob, `${currentLogLibrary.tableName}_${time}.${format}`);
      if (scope === "all" && total > rows) {
        message.warning(
          i18n.formatMessage({ id: "log.export.truncated" }, { rows, total })
        );
      } else {
        message.success(
          i18n.formatMessage({ id: "log.export.success" }, { rows })
        );
      }
    } catch (e: any) {
      message.error(
        e?.message || i18n.formatMessage({ id: "log.export.failed" })
      );
    } finally {
      setLoading(false);
    }
  };

  const items = ["page", "all"].map((scope) => ({
    key: scope,
    type: "group" as const,
    label: i18n.formatMessage({ id: `log.export.scope.${scope}` }),
    children: FORMATS.map((format) => ({
      key: `${scope}:${format}`,
      label: i18n.formatMessage({ id: `log.export.format.${format}` }),
    })),
  }));

  return (
    <Dropdown
      trigger={["click"]}
      disabled={!logCount || loading}
      menu={{ items, onClick: ({ key }) => handleExport(key) }}
    >
      <Tooltip title={i18n.formatMessage({ id: "log.export" })}>
        <Button type="link" loading={loading} icon={<DownloadOutlined />} />
      </Tooltip>
    </Dropdown>
  );
};

export default ExportLogs;
