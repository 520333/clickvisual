const traceAssert = require("node:assert/strict");
const traceTest = require("node:test");
const {
  DEFAULT_TRACE_CONFIG,
  normalizeTraceConfig,
  isValidTraceId,
  getTraceField,
  isTraceField,
  buildTraceUrl,
  getTraceService,
  getTraceServices,
} = require("./utils.ts");

const SW = "http://skywalking.example.com:8081/layer/general/trace?traceId={traceId}";
const ID = "c535c208432a41ff9b5d1c1e95045bf0.209.17974127672110005";

traceTest("normalizeTraceConfig falls back to defaults", () => {
  traceAssert.deepEqual(normalizeTraceConfig(undefined), DEFAULT_TRACE_CONFIG);
  traceAssert.deepEqual(
    normalizeTraceConfig({
      skywalkingUrl: ` ${SW} `,
      fields: [],
      ignoreValues: [""],
    }),
    { ...DEFAULT_TRACE_CONFIG, skywalkingUrl: SW }
  );
  traceAssert.deepEqual(
    normalizeTraceConfig({ fields: ["trace_id", 1, " "], ignoreValues: ["-"] })
      .fields,
    ["trace_id"]
  );
});

traceTest("isValidTraceId rejects empty and placeholder values", () => {
  const c = DEFAULT_TRACE_CONFIG;
  traceAssert.equal(isValidTraceId(ID, c), true);
  traceAssert.equal(isValidTraceId("", c), false);
  traceAssert.equal(isValidTraceId("  ", c), false);
  traceAssert.equal(isValidTraceId("N/A", c), false);
  traceAssert.equal(isValidTraceId("Ignored_Trace", c), false);
  traceAssert.equal(isValidTraceId(12345, c), false);
  traceAssert.equal(isValidTraceId("x".repeat(300), c), false);
});

traceTest(
  "getTraceField picks the first configured field with a real id",
  () => {
    const c = DEFAULT_TRACE_CONFIG;
    traceAssert.deepEqual(getTraceField({ trace_id: ID }, c), {
      field: "trace_id",
      traceId: ID,
    });
    traceAssert.deepEqual(
      getTraceField({ trace_id: "N/A", tid: ` ${ID} ` }, c),
      {
        field: "tid",
        traceId: ID,
      }
    );
    traceAssert.equal(getTraceField({ trace_id: "" }, c), undefined);
    traceAssert.equal(getTraceField(undefined, c), undefined);
  }
);

traceTest("isTraceField", () => {
  traceAssert.equal(isTraceField("trace_id", DEFAULT_TRACE_CONFIG), true);
  traceAssert.equal(isTraceField("message", DEFAULT_TRACE_CONFIG), false);
  traceAssert.equal(isTraceField(undefined, DEFAULT_TRACE_CONFIG), false);
});

traceTest(
  "buildTraceUrl fills the placeholder and refuses unsafe templates",
  () => {
    traceAssert.equal(
      buildTraceUrl(SW, ID),
      `http://skywalking.example.com:8081/layer/general/trace?traceId=${ID}`
    );
    traceAssert.equal(
      buildTraceUrl("https://sw/t/{traceId}?again={traceId}", "a b&c"),
      "https://sw/t/a%20b%26c?again=a%20b%26c"
    );
    traceAssert.equal(buildTraceUrl("", ID), "");
    traceAssert.equal(buildTraceUrl("http://sw/trace", ID), "");
    traceAssert.equal(buildTraceUrl("javascript:alert(1)//{traceId}", ID), "");
    traceAssert.equal(buildTraceUrl("//sw/{traceId}", ID), "");
    traceAssert.equal(buildTraceUrl(SW, ""), "");
  }
);

traceTest(
  "services are taken from the source fields in first-seen order",
  () => {
    traceAssert.equal(
      getTraceService({ container_name: "ttcloud-admin" }),
      "ttcloud-admin"
    );
    traceAssert.equal(getTraceService({ hostname: "pod-1" }), "pod-1");
    traceAssert.equal(getTraceService({ message: "x" }), "");
    traceAssert.deepEqual(
      getTraceServices([
        { container_name: "ttcloud-gateway" },
        { container_name: "ttcloud-admin" },
        { container_name: "ttcloud-gateway" },
        { message: "no source" },
      ]),
      ["ttcloud-gateway", "ttcloud-admin"]
    );
  }
);
