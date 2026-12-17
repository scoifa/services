const demoTime = Date.parse("2026-01-15T10:00:00Z");
const lifetime = 30 * 60 * 1000;
const fixtures = {
  mixed: [
    { name: "Sample project guide", state: "available", checkedAt: "2026-01-15T09:56:00Z" },
    { name: "Sample notebook demo", state: "unavailable", checkedAt: "2026-01-15T09:50:00Z" },
    { name: "Sample shell lab", state: "available", checkedAt: "2026-01-15T09:05:00Z" },
    { name: "Sample resources index" },
  ],
  stale: [
    { name: "Sample project guide", state: "available", checkedAt: "2026-01-15T09:10:00Z" },
    { name: "Sample notebook demo", state: "unavailable", checkedAt: "2026-01-15T09:15:00Z" },
  ],
  empty: [],
};

const descriptions = {
  available: ["Available", "The latest check succeeded."],
  unavailable: ["Unavailable", "The latest check failed."],
  stale: ["Stale check", "The last check expired. Current availability is unknown."],
  unknown: ["Unknown", "There is no usable observation for this service."],
};

function statusFor({ checkedAt, state }) {
  const age = demoTime - Date.parse(checkedAt);
  if (!Number.isFinite(age) || age < 0 || !["available", "unavailable"].includes(state)) {
    return "unknown";
  }
  return age >= lifetime ? "stale" : state;
}

const scenario = document.getElementById("scenario");
const checks = document.getElementById("checks");
const summary = document.getElementById("result-summary");
const timestamp = new Intl.DateTimeFormat("en-GB", { timeStyle: "short", timeZone: "UTC" });

function renderChecks() {
  const results = fixtures[scenario.value];
  checks.replaceChildren();
  checks.hidden = results.length === 0;
  let fresh = 0;
  for (const result of results) {
    const status = statusFor(result);
    const [label, explanation] = descriptions[status];
    const row = document.createElement("li");
    const name = document.createElement("h3");
    const detail = document.createElement("p");
    const state = document.createElement("span");
    name.textContent = result.name;
    state.className = "status-label";
    state.textContent = label;
    detail.append(state, ` · ${explanation}`);
    if (status !== "unknown") {
      const time = document.createElement("time");
      time.dateTime = result.checkedAt;
      time.textContent = `${timestamp.format(new Date(result.checkedAt))} UTC`;
      detail.append(" Checked at ", time, ".");
    }
    if (status === "available" || status === "unavailable") fresh += 1;
    row.append(name, detail);
    checks.append(row);
  }
  summary.textContent = fresh
    ? `${fresh} of ${results.length} example services have a current check.`
    : "No current availability data.";
}

scenario.addEventListener("change", renderChecks);
scenario.disabled = false;
renderChecks();
