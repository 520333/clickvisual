import { TimeBaseType } from "@/services/systemSetting";
import { readJSONLines } from "@/utils/jsonLines";
import { request } from "@umijs/max";
export interface QueryLogsProps {
  st: number;
  et: number;
  query?: string | undefined;
  pageSize?: number;
  page?: number;
  alarmMode?: number;
  filters?: string[];
}

export interface LogsContextParams {
  // the _time_nanosecond_ (preferred) or _time_second_ value of the anchor log
  anchor: string;
  // optional scope, e.g. hostname = 'pod-xxx'
  field?: string;
  value?: string;
  before?: number;
  after?: number;
  // one-side time window in seconds
  window?: number;
}

export interface LogsContextResponse {
  // logs at or before the anchor time (the anchor itself included), ascending
  before: any[];
  // logs after the anchor time, ascending
  after: any[];
  field: string;
  value: string;
  window: number;
  beforeSql: string;
  afterSql: string;
  cost: number;
}

export interface AIAnalyzeEvidence {
  id: string;
  type: "log" | "span" | "metric" | "compare" | "query";
  reason: string;
  time: string;
  service: string;
  level: string;
  summary: string;
  // segmentId:spanId, spans only
  spanKey: string;
}

// counts of logs reporting the same problem, times are unix seconds
export interface AILogHistory {
  contains: string[];
  start: number;
  end: number;
  at: number;
  total: number;
  first: number;
  last: number;
  lastHour: number;
  lastDay: number;
  yesterday: number;
  hasYesterday: boolean;
  after: number;
  groups: { field: string; items: { value: string; count: number }[] }[];
}

// a query the AI made on its own
export interface AIStep {
  id: string;
  tool: string;
  arguments: string;
  status: "running" | "done" | "failed";
  costMs: number;
}

// averages, null without data
export interface AIServiceMetrics {
  service: string;
  instance: string;
  endpoint: string;
  items: {
    name: string;
    unit: string;
    recent: number | null;
    before: number | null;
    min: number;
    max: number;
  }[];
}

// times are milliseconds, self leaves out the steps below
export interface AITraceCompare {
  service: string;
  endpoint: string;
  samples: number;
  current: number;
  normal: number;
  steps: {
    status: "slower" | "new" | "missing";
    service: string;
    type: string;
    name: string;
    peer: string;
    current: number;
    normal: number;
    currentSelf: number;
    normalSelf: number;
    count: number;
    normalCount: number;
  }[];
}

export interface AIAnswer {
  text: string;
  steps: AIStep[];
  model: string;
}

export interface AIAnalyzeRequest {
  anchor: string;
  message: string;
  field: string;
  value: string;
  isTrace: boolean;
  refresh?: boolean;
  question?: string;
  turns?: { question: string; answer: string }[];
  queryOffset?: number;
}

export interface AIEvent {
  type: "stage" | "step" | "ping" | "result" | "answer" | "error";
  stage?: "collect" | "think";
  step?: AIStep;
  result?: AIAnalyzeResult;
  answer?: AIAnswer;
  message?: string;
}

export interface AIAnalyzeResult {
  conclusion: string;
  confidence: "high" | "medium" | "low";
  evidence: AIAnalyzeEvidence[];
  suggestions: string[];
  unknowns: string[];
  model: string;
  logCount: number;
  spanCount: number;
  cached: boolean;
  history: AILogHistory | null;
  metrics: AIServiceMetrics[] | null;
  compare: AITraceCompare | null;
  steps: AIStep[] | null;
  toolsUnsupported: boolean;
}

export interface TraceKeyValue {
  key: string;
  value: string;
}

export interface TraceSpan {
  traceId: string;
  segmentId: string;
  spanId: number;
  parentSpanId: number;
  refs: { parentSegmentId: string; parentSpanId: number }[] | null;
  serviceCode: string;
  serviceInstanceName: string;
  startTime: number;
  endTime: number;
  endpointName: string;
  type: string;
  peer: string;
  component: string;
  isError: boolean;
  layer: string;
  tags: TraceKeyValue[] | null;
  logs: { time: number; data: TraceKeyValue[] | null }[] | null;
}

export interface TraceConfigResponse {
  // trace detail url template with a {traceId} placeholder; empty when not configured
  skywalkingUrl: string;
  // whether the trace itself can be shown here (an OAP address is configured)
  detailEnabled: boolean;
  // whether an AI model is configured
  aiEnabled: boolean;
  // log fields that carry the trace id, in priority order
  fields: string[];
  // placeholder values that are not real traces
  ignoreValues: string[];
}

export interface GetTableIdRequest {
  instance: string;
  database: string;
  datasource: string;
  table: string;
}

export interface StatisticalTableResponse {
  isNeedSort: boolean;
  logs: any[];
  sortRule: string[];
}

export interface LogsResponse extends StatisticalTableResponse {
  count: number;
  cost: number;
  hiddenFields: string[];
  defaultFields: string[];
  keys: IndexInfoType[];
  limited: number;
  terms: string[][];
  query: string;
  where: string;
  isTrace: number; // 0 非链路模式 1 jaeger_json格式
}

export interface ViewResponse {
  id: number;
  viewName: string;
}

export interface CreatedLogLibraryRequestEachRow {
  databaseId: number;
  tableName: string;
  typ: number;
  days: number;
  brokers: string;
  topics: string;
  consumers: number;
  kafkaSkipBrokenMessages?: number;
  desc?: string;
  timeField: string;
  rawLogField: string;
  source: string;
}

export interface CreatedLogLibraryRequestAsString {
  databaseId: number;
  tableName: string;
  timeFieldType?: number;
  days: number;
  brokers: string;
  topics: string;
  consumers: number;
  kafkaSkipBrokenMessages?: number;
  desc?: string;
  timeField?: string;
  isKafkaTimestamp: number; // 1 yes 0 no
  v3TableType: number; // 0 default 1 jaegerJson
}

export interface CreatedTableTemplateType {
  brokers: string;
  databaseId: number;
  topicsApp: string;
  topicsEgo: string;
  topicsIngressStderr: string;
  topicsIngressStdout: string;
}

export interface CreatedViewRequest {
  id?: number;
  viewName: string;
  isUseDefaultTime: number;
  key?: string;
  format?: string;
}

export interface ViewInfoResponse extends TimeBaseType {
  id: number;
  uid: number;
  tid: number;
  name: string;
  isUseDefaultTime: number;
  key: string;
  format: string;
  sql_view: string;
}

export interface HighChartsResponse {
  count: number;
  progress: string;
  histograms: HighCharts[];
}

export interface HighCharts {
  count: number;
  from: number;
  to: number;
  progress: string;
}

export interface DatabaseResponse {
  datasourceType: string;
  id: number;
  iid: number;
  instanceName: string;
  name: string;
  uid?: number;
  mode: number;
  cluster?: string[];
  desc: string;
  instanceDesc: string;
}

export interface TablesResponse {
  id: number;
  tableName: string;
  createType: number;
  desc: string;
  relTraceTableId: number;
}

export interface TableInfoResponse {
  brokers: string;
  createType: number;
  timeField: string;
  days: number;
  did: number;
  name: string;
  sqlContent: TableSqlContent;
  topic: string;
  typ: number;
  uid: number;
  desc: string;
  database: DatabaseResponse;
  traceTableId: number;
}

export interface TableSqlContent {
  keys: string[];
  data: any;
}

export interface LocalTables {
  name: string;
  tables: { name: string }[];
}

export interface TableColumnsRequest {
  databaseName: string;
  tableName: string;
}

export interface TableColumn {
  name: string;
  type: number;
  typeDesc: string;
}

export interface TableColumnsResponse {
  index: number;
  all: TableColumn[];
  conformToStandard: TableColumn[];
}

export interface LogLibraryManagementColumn {
  name: string;
  type: number;
  typeDesc: string;
}

export interface LogLibraryManagementDDLResponse {
  ddl: string;
}

export interface CreateLocalTableRequest {
  databaseName: string;
  tableName: string;
  timeField: string;
  timeFieldType: number;
}

export interface CreateLocalTableRequestBatch {
  timeField: string;
  mode: number;
  instance: number;
  tableList: TableListType;
  cluster: string;
}

export interface TableListType {
  timeField: number;
  desc: string;
  timeFieldType?: number;
  databaseName: string;
  tableName: string;
}

export interface IndexInfoType {
  id?: number;
  tid?: number;
  field: string;
  alias: string;
  typ: number;
  rootName: string;
  jsonIndex: IndexInfoType[];
  hashTyp: number;
  ctime: number;
  utime: number;
}

export interface IndexRequest {
  data?: IndexInfoType[];
}

export interface IndexDetailRequest {
  st: number;
  et: number;
  query?: string | undefined;
}

export interface IndexDetail {
  count: number;
  indexName: string;
  percent: number;
}

export interface UpdateTableInfoType {
  desc?: string;
  kafkaBrokers?: string;
  kafkaConsumerNum?: 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8;
  kafkaSkipBrokenMessages?: string;
  kafkaTopic?: string;
  mergeTreeTTL?: number;
}

export interface LogFilterType {
  tableId: any;
  alias: string;
  ctime: number;
  dtime: number;
  id: number;
  statement: string;
  uid: number;
  utime: number;
  collectType: CollectType;
}

export enum CollectType {
  query = 1,
  tableFilter = 2,
  globalFilter = 4,
  allFilter = 6,
}

export default {
  // Get chart information
  async getHighCharts(
    tableId: number,
    params: QueryLogsProps,
    cancelToken: any
  ) {
    return request<API.Res<HighChartsResponse>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${tableId}/charts`,
      {
        cancelToken,
        method: "GET",
        params,
        skipErrorHandler: true,
      }
    );
  },

  // 日志与链路系统（SkyWalking）联动的配置
  async getTraceConfig() {
    return request<API.Res<TraceConfigResponse>>(
      process.env.PUBLIC_PATH + `api/v1/trace/config`,
      {
        method: "GET",
        skipErrorHandler: true,
      }
    );
  },

  // Likely cause of an error log or a failed trace, worked out by the configured AI model.
  // The server reports its progress line by line, which the normal request can not read.
  async analyzeLog(
    tableId: number,
    data: AIAnalyzeRequest,
    onEvent: (event: AIEvent) => void,
    signal: AbortSignal
  ) {
    const res = await fetch(
      process.env.PUBLIC_PATH + `api/v1/tables/${tableId}/ai-analyze`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(data),
        signal,
      }
    );
    if (!res.body || !res.headers.get("Content-Type")?.includes("ndjson")) {
      const body = await res.json().catch(() => undefined);
      throw new Error(body?.msg || `request failed (${res.status})`);
    }
    await readJSONLines<AIEvent>(res.body, onEvent);
  },

  // The spans of one trace, read from SkyWalking by the backend
  async getTraceDetail(
    tableId: number,
    params: { traceId: string; anchor?: string }
  ) {
    return request<API.Res<{ spans: TraceSpan[] }>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${tableId}/trace`,
      {
        method: "GET",
        params,
        skipErrorHandler: true,
      }
    );
  },

  // Get the logs before / after a specific log (log context)
  async getLogsContext(tableId: number, params: LogsContextParams) {
    return request<API.Res<LogsContextResponse>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${tableId}/logs/context`,
      {
        method: "GET",
        params,
        skipErrorHandler: true,
      }
    );
  },

  // Get log information
  async getLogs(tableId: number, params: QueryLogsProps, cancelToken: any) {
    return request<API.Res<LogsResponse>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${tableId}/logs`,
      {
        cancelToken,
        method: "GET",
        params,
        skipErrorHandler: true,
      }
    );
  },

  // Download logs as a file, errors come back as JSON
  async exportLogs(
    tableId: number,
    data: QueryLogsProps & { format: string }
  ): Promise<{ blob: Blob; rows: number; total: number }> {
    const res = await request(
      process.env.PUBLIC_PATH + `api/v1/tables/${tableId}/logs/export`,
      {
        method: "POST",
        data,
        responseType: "blob",
        getResponse: true,
        skipErrorHandler: true,
        timeout: 120000,
      }
    );
    const blob: Blob = res.data;
    if (String(res.headers["content-type"]).includes("application/json")) {
      throw new Error(JSON.parse(await blob.text()).msg);
    }
    return {
      blob,
      rows: Number(res.headers["x-export-rows"]),
      total: Number(res.headers["x-export-total"]),
    };
  },

  // Get a list of log stores
  async getTableList(did: number) {
    return request<API.Res<TablesResponse[]>>(
      process.env.PUBLIC_PATH + `api/v1/databases/${did}/tables`,
      {
        method: "GET",
      }
    );
  },

  // Get local database and table
  async getLocalDatabasesAndTables(iid: number) {
    return request<API.Res<LocalTables[]>>(
      process.env.PUBLIC_PATH + `api/v1/instances/${iid}/databases-exist`,
      {
        method: "GET",
      }
    );
  },

  // Get local table columns
  async getTableColumns(iid: number, params: TableColumnsRequest) {
    return request<API.Res<TableColumnsResponse>>(
      process.env.PUBLIC_PATH + `api/v1/instances/${iid}/columns-self-built`,
      {
        method: "GET",
        params,
      }
    );
  },

  // Create a log library
  // async createdTable(did: number, data: CreatedLogLibraryRequest) {
  //   return request<API.Res<string>>(
  //     process.env.PUBLIC_PATH + `api/v1/databases/${did}/tables`,
  //     {
  //       method: "POST",
  //       data,
  //     }
  //   );
  // },

  // Create a log library V2
  async createdTableEachRow(data: CreatedLogLibraryRequestEachRow) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v2/storage`,
      {
        method: "POST",
        data,
      }
    );
  },

  // Root-only log library management mutations
  async createdManagementTableEachRow(data: CreatedLogLibraryRequestEachRow) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v1/log-library-management/storage`,
      {
        method: "POST",
        data,
      }
    );
  },

  // Create a log library V3
  async createdTableAsString(data: CreatedLogLibraryRequestAsString) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v3/storage`,
      {
        method: "POST",
        data,
      }
    );
  },

  // Create a log library Template
  async createdTableTemplate(template: string, data: any) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v2/storage/${template}`,
      {
        method: "POST",
        data,
      }
    );
  },

  async createdManagementTableTemplate(template: string, data: any) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH +
        `api/v1/log-library-management/storage/${template}`,
      {
        method: "POST",
        data,
      }
    );
  },

  async getMappingJson(data: { data: string }) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v2/storage/mapping-json`,
      {
        method: "POST",
        data,
      }
    );
  },

  async createdLocalTable(iid: number, data: CreateLocalTableRequest) {
    return request(
      process.env.PUBLIC_PATH + `api/v1/instances/${iid}/tables-exist`,
      {
        method: "POST",
        data,
      }
    );
  },

  async createdManagementLocalTable(
    iid: number,
    data: CreateLocalTableRequest
  ) {
    return request(
      process.env.PUBLIC_PATH +
        `api/v1/log-library-management/instances/${iid}/tables-exist`,
      {
        method: "POST",
        data,
      }
    );
  },

  async createdLocalTableBatch(
    iid: number,
    data: CreateLocalTableRequestBatch
  ) {
    return request(
      process.env.PUBLIC_PATH + `api/v1/instances/${iid}/tables-exist-batch`,
      {
        method: "POST",
        data,
      }
    );
  },

  async createdManagementLocalTableBatch(
    iid: number,
    data: CreateLocalTableRequestBatch
  ) {
    return request(
      process.env.PUBLIC_PATH +
        `api/v1/log-library-management/instances/${iid}/tables-exist-batch`,
      {
        method: "POST",
        data,
      }
    );
  },

  // Deleting a Log Library
  async deletedTable(id: number) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${id}`,
      {
        method: "DELETE",
      }
    );
  },

  async deletedManagementTable(id: number) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v1/log-library-management/tables/${id}`,
      {
        method: "DELETE",
      }
    );
  },

  // Get log library details
  async getTableInfo(id: number) {
    return request<API.Res<TableInfoResponse>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${id}`,
      {
        method: "GET",
      }
    );
  },

  // Get log library details
  async updateTableInfo(id: number, data: UpdateTableInfoType) {
    return request<any>(process.env.PUBLIC_PATH + `api/v2/storage/${id}`, {
      method: "PATCH",
      data,
    });
  },

  // Obtain the table id from the third-party channel
  async getTableId(params: GetTableIdRequest) {
    return request<API.Res<number>>(
      process.env.PUBLIC_PATH + `api/v1/table/id`,
      {
        method: "GET",
        params,
      }
    );
  },

  // Get a list of databases
  async getDatabaseList(iid?: number) {
    return request<API.Res<DatabaseResponse[]>>(
      process.env.PUBLIC_PATH + `api/v1/instances/${iid || 0}/databases`,
      {
        method: "GET",
      }
    );
  },

  // Get index details
  async getIndexDetail(tid: number, id: number, params: IndexDetailRequest) {
    return request<API.Res<IndexDetail[]>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${tid}/indexes/${id}`,
      {
        method: "GET",
        params,
      }
    );
  },

  // Add or modify index
  async setIndexes(tid: number, data: IndexRequest) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${tid}/indexes`,
      {
        method: "PATCH",
        data,
      }
    );
  },

  // Get Index Edit List
  async getIndexes(tid: number) {
    return request<API.Res<IndexInfoType[]>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${tid}/indexes`,
      {
        method: "GET",
      }
    );
  },

  // Obtain log configuration rules
  async getViews(tid: number) {
    return request<API.Res<ViewResponse[]>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${tid}/views`,
      {
        method: "GET",
      }
    );
  },
  // Create a log configuration rule
  async createdView(tid: number, data: CreatedViewRequest) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v1/tables/${tid}/views`,
      {
        method: "POST",
        data,
      }
    );
  },

  // Update log configuration rules
  async updatedView(id: number, data: CreatedViewRequest) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v1/views/${id}`,
      {
        method: "PATCH",
        data,
      }
    );
  },

  async deletedView(id: number) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v1/views/${id}`,
      {
        method: "DELETE",
      }
    );
  },

  // Obtain rule details
  async getViewInfo(id: number) {
    return request<API.Res<ViewInfoResponse>>(
      process.env.PUBLIC_PATH + `api/v1/views/${id}`,
      {
        method: "GET",
      }
    );
  },

  // Obtain statistical tables
  async getStatisticalTable(iid: number, params: { query: string }) {
    return request<API.Res<StatisticalTableResponse>>(
      process.env.PUBLIC_PATH + `api/v1/instances/${iid}/complete`,
      {
        method: "POST",
        params,
      }
    );
  },

  // Hide Fields
  async getHideFields(tid: number) {
    return request<API.Res<any[]>>(
      process.env.PUBLIC_PATH + `api/v1/hidden/${tid}`,
      {
        method: "GET",
      }
    );
  },
  async updateHideFields(tid: number, data: { fields: string[] }) {
    return request<API.Res<string>>(
      process.env.PUBLIC_PATH + `api/v1/hidden/${tid}`,
      {
        method: "POST",
        data,
      }
    );
  },

  // Storage analysis field list
  async getAnalysisField(tid: number) {
    return request<API.Res<{ baseFields: any[]; logFields: any[] }>>(
      process.env.PUBLIC_PATH + `api/v2/storage/${tid}/analysis-fields`
    );
  },

  // 创建短链接
  async getShorturls(data: { originUrl: string }) {
    return request(process.env.PUBLIC_PATH + `api/v2/base/shorturls`, {
      method: "POST",
      data,
    });
  },

  // 链接链路日志库
  async updateLinkLinkLogLibrary(data: {
    storageId: number;
    traceTableId: number;
  }) {
    return request(
      process.env.PUBLIC_PATH + `api/v2/storage/${data.storageId}/trace`,
      {
        method: "PATCH",
        data: {
          traceTableId: data.traceTableId,
        },
      }
    );
  },

  // 链路日志库列表
  async getLinkLogLibraryList() {
    return request(process.env.PUBLIC_PATH + `api/v2/storage/traces`, {
      method: "GET",
    });
  },

  // 链路日志库依赖图
  async getLinkLogLibraryDependency(
    storageId: number,
    params?: { endTime?: number; startTime?: number }
  ) {
    return request(
      process.env.PUBLIC_PATH + `api/v2/storage/${storageId}/trace-graph`,
      {
        method: "GET",
        params,
      }
    );
  },

  // 获取日志filter列表
  async getLogFilterList(params: {
    collectType: CollectType;
    tableId?: number;
  }) {
    return request<API.Res<LogFilterType[]>>(
      process.env.PUBLIC_PATH + `api/v2/storage/collects`,
      {
        method: "GET",
        params,
      }
    );
  },

  // 创建日志filter
  async createLogFilter(data: {
    alias?: string;
    collectType: CollectType;
    statement: string;
    tableId?: number;
    column?: string; // 分析字段名称
  }) {
    return request(process.env.PUBLIC_PATH + `api/v2/storage/collects`, {
      method: "POST",
      data,
    });
  },

  // 删除日志filter
  async deleteLogFilter(collectId: number) {
    return request(
      process.env.PUBLIC_PATH + `api/v2/storage/collects/${collectId}`,
      {
        method: "DELETE",
      }
    );
  },

  // 编辑日志filter
  async editLogFilter(
    collectId: number,
    data: {
      alias?: string;
      collectType: CollectType;
      statement: string;
      tableId?: number;
      column?: string; // 分析字段名称
    }
  ) {
    return request(
      process.env.PUBLIC_PATH + `api/v2/storage/collects/${collectId}`,
      {
        method: "PATCH",
        data,
      }
    );
  },

  // 获取当前表的字段
  async getColumns(storageId: number) {
    return request(
      process.env.PUBLIC_PATH + `api/v2/storage/${storageId}/columns`,
      {
        method: "GET",
      }
    );
  },

  // Root-only log library administration metadata
  async getLogLibraryManagementTableColumns(
    iid: number,
    database: string,
    table: string
  ) {
    return request<API.Res<LogLibraryManagementColumn[]>>(
      process.env.PUBLIC_PATH +
        `api/v1/log-library-management/instances/${iid}/databases/${encodeURIComponent(
          database
        )}/tables/${encodeURIComponent(table)}/columns`,
      { method: "GET" }
    );
  },

  async getLogLibraryManagementTableDDL(
    iid: number,
    database: string,
    table: string
  ) {
    return request<API.Res<LogLibraryManagementDDLResponse>>(
      process.env.PUBLIC_PATH +
        `api/v1/log-library-management/instances/${iid}/databases/${encodeURIComponent(
          database
        )}/tables/${encodeURIComponent(table)}/ddl`,
      { method: "GET" }
    );
  },
};
