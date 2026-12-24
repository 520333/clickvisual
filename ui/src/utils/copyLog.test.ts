// Block scope: test files are scripts, so top-level names would clash between them
{
  const assert = require("node:assert/strict");
  const test = require("node:test");
  const {
    logToCopyText,
    rawLogToCopyText,
    toCopyText,
  } = require("./copyLog.ts");

  test("toCopyText indents JSON and keeps plain text", () => {
    assert.equal(toCopyText('{"a":1}'), '{\n  "a": 1\n}');
    assert.equal(toCopyText("2026-12-24 ERROR timeout"), "2026-12-24 ERROR timeout");
    assert.equal(toCopyText("9007199254740993"), "9007199254740993");
    assert.equal(toCopyText({ a: 1 }), '{\n  "a": 1\n}');
    assert.equal(toCopyText(0), "0");
    for (const empty of [undefined, null, ""]) assert.equal(toCopyText(empty), "");
  });

  test("rawLogToCopyText falls back to the whole log", () => {
    assert.equal(rawLogToCopyText({ _raw_log_: "plain", level: "x" }), "plain");
    assert.equal(rawLogToCopyText({ level: "x" }), '{\n  "level": "x"\n}');
    assert.equal(rawLogToCopyText({ _raw_log_: "", body: "b" }).includes('"body": "b"'), true);
    assert.equal(rawLogToCopyText(undefined), "");
  });

  test("logToCopyText expands the raw log without changing the log", () => {
    const log = { _raw_log_: '{"a":1}' };
    assert.deepEqual(JSON.parse(logToCopyText(log)), { _raw_log_: { a: 1 } });
    assert.equal(log._raw_log_, '{"a":1}');
    assert.deepEqual(JSON.parse(logToCopyText({ _raw_log_: "plain" })), { _raw_log_: "plain" });
  });
}
