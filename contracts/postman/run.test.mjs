import assert from "node:assert/strict";
import { test } from "node:test";

import { buildRunOptions, runCollection } from "./run.mjs";

const fixtureEnvironment = {
  CORE_API_TEST_BASE_URL: "http://127.0.0.1:19080",
  CORE_AUTH_OWNER_EMAIL: "owner@example.com",
  CORE_AUTH_OWNER_PASSWORD: "fixture password for API tests",
};

test("runner passes environment credentials to Newman without command-line arguments", () => {
  const options = buildRunOptions(fixtureEnvironment);
  assert.equal(
    options.envVar.find((variable) => variable.key === "baseUrl").value,
    fixtureEnvironment.CORE_API_TEST_BASE_URL,
  );
  assert.equal(
    options.envVar.find((variable) => variable.key === "ownerPassword").value,
    fixtureEnvironment.CORE_AUTH_OWNER_PASSWORD,
  );
  assert.deepEqual(options.reporters, []);
  assert.ok(!options.folder.includes("Internal"));
  assert.deepEqual(options.folder.slice(-2), ["Lifecycle", "Logout"]);
});

test("runner includes the Organizations folder before the final folders", () => {
  const { folder } = buildRunOptions(fixtureEnvironment);
  assert.ok(folder.includes("Organizations"));
  assert.ok(folder.indexOf("Organizations") < folder.indexOf("Lifecycle"));
});

// Agents read {{kbId}}, which the Organizations folder captures from provisioning.
test("runner includes the Agents folder after Organizations", () => {
  const { folder } = buildRunOptions(fixtureEnvironment);
  assert.ok(folder.indexOf("Organizations") < folder.indexOf("Agents"));
  assert.ok(folder.indexOf("Agents") < folder.indexOf("Lifecycle"));
});

// The Chat requests read {{orgId}} and run after the shared organization exists; they never start a run.
test("runner includes the Chat folder after Organizations", () => {
  const { folder } = buildRunOptions(fixtureEnvironment);
  assert.ok(folder.indexOf("Organizations") < folder.indexOf("Chat"));
  assert.ok(folder.indexOf("Chat") < folder.indexOf("Lifecycle"));
});

// The Jobs requests read {{orgId}} too; each answers a status that does not depend on ragx (see postprocess.mjs).
test("runner includes the Jobs folder after Chat", () => {
  const { folder } = buildRunOptions(fixtureEnvironment);
  assert.ok(folder.indexOf("Chat") < folder.indexOf("Jobs"));
  assert.ok(folder.indexOf("Jobs") < folder.indexOf("Lifecycle"));
});

test("runner has no Internal folder and no service token variable even when one is set", () => {
  const options = buildRunOptions({
    ...fixtureEnvironment,
    CORE_SERVICE_TOKEN: "fixture service token",
  });
  assert.ok(!options.folder.includes("Internal"));
  assert.equal(
    options.envVar.find((variable) => variable.key === "serviceToken"),
    undefined,
  );
});

test("runner rejects missing owner credentials before executing requests", () => {
  assert.throws(() => buildRunOptions({}), /CORE_AUTH_OWNER_EMAIL/);
  assert.throws(
    () => buildRunOptions({ CORE_AUTH_OWNER_EMAIL: "owner@example.com" }),
    /CORE_AUTH_OWNER_PASSWORD/,
  );
});

test("runner propagates failures and returns success only when all Newman checks pass", async () => {
  const summary = { run: { failures: [], stats: {} } };
  assert.equal(
    await runCollection(fixtureEnvironment, (_options, callback) =>
      callback(null, summary),
    ),
    summary,
  );
  await assert.rejects(
    runCollection(fixtureEnvironment, (_options, callback) =>
      callback(new Error("transport failed")),
    ),
    /transport failed/,
  );
  const failing = {
    run: { failures: [{ error: { test: "expected status" } }], stats: {} },
  };
  assert.equal(
    await runCollection(fixtureEnvironment, (_options, callback) =>
      callback(null, failing),
    ),
    failing,
  );
});
