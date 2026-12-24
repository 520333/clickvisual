const ctxAssert = require("node:assert/strict");
const ctxTest = require("node:test");
const {
  getContextAnchor,
  getContextScopeFields,
  getDefaultScopeField,
  getContextMessage,
  getContextLevel,
  getContextStack,
  getLevelColor,
  isAnchorLog,
  isErrorLog,
} = require("./utils.ts");

const appLog = {
  _collect_time_: "2026-12-16T15:20:30.123+08:00",
  _time_: "2026-12-16T15:20:30.120+08:00",
  _time_nanosecond_: "2026-12-16T15:20:30.123+08:00",
  container_name: "ttcloud-issuing",
  hostname: "ttcloud-issuing-ff55d7f8f-pkts8",
  host_ip: "10.0.0.1",
  level: "ERROR",
  logger_name: "com.alibaba.druid.pool.DruidDataSource",
  message: "create connection RuntimeException",
  stack_trace: "java.lang.NullPointerException\n",
  trace_id: "",
};

ctxTest("anchor prefers the nanosecond time and falls back to seconds", () => {
  ctxAssert.equal(getContextAnchor(appLog), "2026-12-16T15:20:30.123+08:00");
  ctxAssert.equal(
    getContextAnchor({ _time_second_: 1797405630 }),
    "1797405630"
  );
  ctxAssert.equal(
    getContextAnchor({ _time_nanosecond_: "", _time_second_: 1797405630 }),
    "1797405630"
  );
  ctxAssert.equal(getContextAnchor({ message: "no time" }), undefined);
  ctxAssert.equal(getContextAnchor(undefined), undefined);
});

ctxTest(
  "scope fields put source fields first and skip time/message/empty fields",
  () => {
    const fields = getContextScopeFields(appLog);
    ctxAssert.deepEqual(fields.slice(0, 2), ["hostname", "container_name"]);
    for (const excluded of [
      "_time_nanosecond_",
      "message",
      "stack_trace",
      "trace_id",
    ]) {
      ctxAssert.equal(fields.includes(excluded), false, excluded);
    }
    ctxAssert.ok(fields.includes("host_ip"));
    ctxAssert.ok(fields.includes("logger_name"));
  }
);

ctxTest(
  "scope fields skip keys the backend would reject and long values",
  () => {
    const fields = getContextScopeFields({
      "rawLog.field": "x",
      "bad key": "x",
      long: "x".repeat(300),
      nested: { a: 1 },
      ok_field: 7,
    });
    ctxAssert.deepEqual(fields, ["ok_field"]);
  }
);

ctxTest("default scope is the first source field present", () => {
  ctxAssert.equal(getDefaultScopeField(appLog), "hostname");
  ctxAssert.equal(
    getDefaultScopeField({ _pod_name_: "p", container_name: "c" }),
    "_pod_name_"
  );
  ctxAssert.equal(getDefaultScopeField({ message: "m" }), "");
});

ctxTest("message, level and stack extraction", () => {
  ctxAssert.equal(
    getContextMessage(appLog),
    "create connection RuntimeException"
  );
  ctxAssert.equal(getContextMessage({ _raw_log_: "raw line" }), "raw line");
  ctxAssert.equal(
    getContextMessage({ _time_second_: 1, a: 1 }),
    JSON.stringify({ a: 1 })
  );
  ctxAssert.equal(getContextLevel(appLog), "ERROR");
  ctxAssert.equal(getContextStack(appLog), "java.lang.NullPointerException\n");
  ctxAssert.equal(getContextStack({ message: "m" }), "");
});

ctxTest("level colors", () => {
  ctxAssert.equal(getLevelColor("ERROR"), "red");
  ctxAssert.equal(getLevelColor("warn"), "orange");
  ctxAssert.equal(getLevelColor("INFO"), "blue");
  ctxAssert.equal(getLevelColor("debug"), "default");
});

ctxTest("anchor matching needs the same time and message", () => {
  ctxAssert.equal(isAnchorLog({ ...appLog }, appLog), true);
  ctxAssert.equal(isAnchorLog({ ...appLog, message: "other" }, appLog), false);
  ctxAssert.equal(
    isAnchorLog(
      { ...appLog, _time_nanosecond_: "2026-12-16T15:20:30.124+08:00" },
      appLog
    ),
    false
  );
});

ctxTest("isErrorLog trusts the level and falls back to the content", () => {
  ctxAssert.equal(isErrorLog(appLog), true);
  ctxAssert.equal(
    isErrorLog({ level: "INFO", message: "error count 0" }),
    false
  );
  ctxAssert.equal(isErrorLog({ message: "java.lang.RuntimeException" }), true);
  ctxAssert.equal(isErrorLog({ message: "order terror" }), false);
  ctxAssert.equal(isErrorLog(undefined), false);
});
