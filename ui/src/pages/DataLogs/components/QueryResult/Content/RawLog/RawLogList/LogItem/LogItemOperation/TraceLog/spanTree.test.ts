const spanAssert = require("node:assert/strict");
const spanTest = require("node:test");
const {
  buildSpanRows,
  visibleSpanRows,
  summarizeSpans,
  spanBar,
  findLogService,
} = require("./spanTree.ts");

const span = (
  segmentId: string,
  spanId: number,
  parentSpanId: number,
  startTime: number,
  endTime: number,
  extra = {}
) => ({
  segmentId,
  spanId,
  parentSpanId,
  startTime,
  endTime,
  refs: [],
  serviceCode: segmentId,
  isError: false,
  ...extra,
});
const ref = (parentSegmentId: string, parentSpanId: number) => ({
  refs: [{ parentSegmentId, parentSpanId }],
});
const shape = (rows: any[]) => rows.map((r) => [r.key, r.depth, r.descendants]);

const TRACE = [
  span("b", 0, -1, 20, 80, ref("a", 1)),
  span("a", 2, 0, 85, 95),
  span("a", 1, 0, 10, 90),
  span("a", 0, -1, 0, 100),
  span("b", 1, 0, 30, 70, { isError: true }),
];

spanTest("children follow their parent across segments, by start time", () => {
  spanAssert.deepEqual(shape(buildSpanRows(TRACE)), [
    ["a:0", 0, 4],
    ["a:1", 1, 2],
    ["b:0", 2, 1],
    ["b:1", 3, 0],
    ["a:2", 1, 0],
  ]);
});

spanTest("a missing parent makes a root, a cycle is still shown once", () => {
  spanAssert.deepEqual(
    shape(
      buildSpanRows([
        span("x", 0, -1, 5, 6, ref("gone", 3)),
        span("y", 0, -1, 1, 2),
      ])
    ),
    [
      ["y:0", 0, 0],
      ["x:0", 0, 0],
    ]
  );
  const cycle = [
    span("p", 0, -1, 1, 2, ref("q", 0)),
    span("q", 0, -1, 2, 3, ref("p", 0)),
  ];
  spanAssert.deepEqual(shape(buildSpanRows(cycle)), [
    ["p:0", 0, 1],
    ["q:0", 1, 0],
  ]);
  spanAssert.deepEqual(buildSpanRows([]), []);
});

spanTest("a very deep trace does not overflow", () => {
  const deep = Array.from({ length: 20000 }, (_, i) =>
    span("d", i, i - 1, i, 20000)
  );
  const rows = buildSpanRows(deep);
  spanAssert.equal(rows.length, 20000);
  spanAssert.equal(rows[0].descendants, 19999);
});

spanTest("collapsing hides the whole subtree only", () => {
  const rows = visibleSpanRows(buildSpanRows(TRACE), new Set(["a:1"]));
  spanAssert.deepEqual(
    rows.map((r: any) => r.key),
    ["a:0", "a:1", "a:2"]
  );
});

spanTest("summary and bars", () => {
  const summary = summarizeSpans(TRACE);
  spanAssert.deepEqual(summary, {
    start: 0,
    duration: 100,
    services: ["b", "a"],
    errors: 1,
  });
  spanAssert.deepEqual(spanBar(TRACE[0], summary), { left: 20, width: 60 });
  spanAssert.deepEqual(spanBar(TRACE[0], { ...summary, duration: 0 }), {
    left: 0,
    width: 100,
  });
  spanAssert.equal(summarizeSpans([]).duration, 0);
});

spanTest("findLogService", () => {
  spanAssert.equal(findLogService("prod::Order", ["user", "order"]), "order");
  spanAssert.equal(
    findLogService("order", ["order-7d9f-x2k", "user"]),
    "order-7d9f-x2k"
  );
  spanAssert.equal(findLogService("order", ["orders", "user"]), undefined);
  spanAssert.equal(findLogService("", ["-a"]), undefined);
});
