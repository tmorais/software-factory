import { test } from "node:test";
import assert from "node:assert/strict";
import { fmtTime } from "../dist/js/views.js";

// spec: S85-1
test("fmtTime formats timezone offset correctly", () => {
  assert.strictEqual(
    fmtTime("2025-01-02T03:04:05+03:00"),
    "2025-01-02 00:04:05 UTC"
  );
});

// spec: S85-2
test("fmtTime handles empty string", () => {
  assert.strictEqual(fmtTime(""), "unknown");
});

// spec: S85-3
test("fmtTime preserves invalid timestamp", () => {
  assert.strictEqual(fmtTime("not-a-timestamp"), "not-a-timestamp");
});
