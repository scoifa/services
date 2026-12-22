const demoTime = Date.parse("2026-01-15T10:00:00Z");
const lifetime = 30 * 60 * 1000;

function statusFor({ checkedAt, state }) {
  const age = demoTime - Date.parse(checkedAt);
  if (!Number.isFinite(age) || age < 0 || !["available", "unavailable"].includes(state)) {
    return "unknown";
  }
  return age >= lifetime ? "stale" : state;
}

// Keep the static demo usable from a file as well as in the Node test runner.
if (typeof module !== "undefined") module.exports = { demoTime, statusFor };
