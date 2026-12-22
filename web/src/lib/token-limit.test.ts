// @ts-expect-error Node's built-in test runner loads the TypeScript source directly.
import { tokensFromMillions } from "./token-limit.ts";
import assert from "node:assert/strict";
import test from "node:test";

test("zero million tokens stays unlimited", () => {
  assert.equal(tokensFromMillions(0), 0);
  assert.equal(tokensFromMillions("   "), 0);
  assert.equal(tokensFromMillions("0.000000"), 0);
});

test("positive fractional token budgets round up and never become unlimited", () => {
  assert.equal(tokensFromMillions(0.0000001), 1);
  assert.equal(tokensFromMillions(0.000001), 1);
  assert.equal(tokensFromMillions(1.25), 1_250_000);
  assert.equal(tokensFromMillions(".5"), 500_000);
  assert.equal(tokensFromMillions("1e-999"), 1);
  assert.equal(tokensFromMillions("1e-9007199254740991"), 1);
  assert.equal(tokensFromMillions("1e-9007199254740992"), null);
  assert.equal(tokensFromMillions("1.00000000000000001"), 1_000_001);
});

test("exact token quantities are not rounded up by floating point noise", () => {
  assert.equal(tokensFromMillions(0.000123), 123);
  assert.equal(tokensFromMillions("0.000123"), 123);
  assert.equal(tokensFromMillions("1.23e-4"), 123);
  assert.equal(tokensFromMillions("9007199254.740991"), Number.MAX_SAFE_INTEGER);
  assert.equal(tokensFromMillions("9007199254.7409911"), null);
});

test("invalid and unsafe token budgets are rejected", () => {
  assert.equal(tokensFromMillions(-1), null);
  assert.equal(tokensFromMillions(Number.NaN), null);
  assert.equal(tokensFromMillions(Number.POSITIVE_INFINITY), null);
  assert.equal(tokensFromMillions((Number.MAX_SAFE_INTEGER + 1) / 1_000_000), null);
  for (const raw of ["-", ".", "1e", "0x10", "NaN", "1 2", "1.2.3", "1e99", "-0.1", "2M"]) {
    assert.equal(tokensFromMillions(raw), null, raw);
  }
});
