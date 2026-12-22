const assert = require("node:assert/strict");
const test = require("node:test");
const { demoTime, statusFor } = require("./status.js");

function observed(ageMs) {
  return new Date(demoTime - ageMs).toISOString();
}

for (const state of ["available", "unavailable"]) {
  test(`${state} expires at exactly 30 minutes`, () => {
    const cutoff = 30 * 60 * 1000;
    assert.equal(statusFor({ state, checkedAt: observed(cutoff - 1) }), state);
    assert.equal(statusFor({ state, checkedAt: observed(cutoff) }), "stale");
    assert.equal(statusFor({ state, checkedAt: observed(cutoff + 1) }), "stale");
  });
}

test("unusable observations stay unknown", () => {
  for (const checkedAt of [observed(-1), undefined, "invalid"]) {
    assert.equal(statusFor({ state: "available", checkedAt }), "unknown");
  }
  assert.equal(statusFor({ checkedAt: observed(0) }), "unknown");
});
