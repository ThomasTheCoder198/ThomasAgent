import assert from "node:assert/strict";
import { test } from "node:test";

import { postprocess } from "./postprocess.mjs";

const raw = {
  info: { name: "ThomasAgent Core API" },
  item: [
    {
      name: "LLM providers",
      item: [
        {
          name: "create Provider",
          request: {
            method: "POST",
            url: { host: ["{{baseUrl}}"], path: ["api", "v1", "providers"] },
          },
        },
      ],
    },
    {
      name: "Auth",
      item: [
        {
          name: "login",
          request: {
            method: "POST",
            url: {
              host: ["{{baseUrl}}"],
              path: ["api", "v1", "auth", "login"],
            },
          },
        },
      ],
    },
    {
      name: "Health",
      item: [
        {
          name: "healthz",
          request: {
            method: "GET",
            url: { host: ["{{baseUrl}}"], path: ["healthz"] },
          },
        },
      ],
    },
  ],
  variable: [],
};

test("orders folders Health, Auth first", () => {
  const out = postprocess(structuredClone(raw));
  assert.deepEqual(out.item.map((f) => f.name).slice(0, 2), ["Health", "Auth"]);
});

test("adds CSRF pre-request and response-format tests at collection level", () => {
  const out = postprocess(structuredClone(raw));
  const pre = out.event
    .find((e) => e.listen === "prerequest")
    .script.exec.join("\n");
  const tests = out.event
    .find((e) => e.listen === "test")
    .script.exec.join("\n");
  assert.match(pre, /X-CSRF-Token/);
  assert.match(tests, /response format/);
});

test("login stores csrfToken and create requests store ids", () => {
  const out = postprocess(structuredClone(raw));
  const login = out.item.find((f) => f.name === "Auth").item[0];
  assert.match(login.event[0].script.exec.join("\n"), /csrfToken/);
  const create = out.item.find((f) => f.name === "LLM providers").item[0];
  assert.match(create.event[0].script.exec.join("\n"), /providerId/);
});

test("is deterministic: random generator ids are removed", () => {
  const withIds = structuredClone(raw);
  withIds.info._postman_id = "random-1";
  withIds.item[0].id = "random-2";
  const a = JSON.stringify(postprocess(structuredClone(withIds)));
  withIds.info._postman_id = "random-3";
  withIds.item[0].id = "random-4";
  const b = JSON.stringify(postprocess(structuredClone(withIds)));
  assert.equal(a, b);
  assert.doesNotMatch(a, /random-/);
});

test("declares collection variables", () => {
  const out = postprocess(structuredClone(raw));
  const names = out.variable.map((v) => v.key);
  for (const key of ["baseUrl", "csrfToken", "providerId", "modelId", "orgId"])
    assert.ok(names.includes(key), key);
});

test("keeps required query examples while disabling optional generated filters", () => {
  const input = structuredClone(raw);
  input.item.push({
    name: "LLM models",
    item: [
      {
        name: "list models",
        request: {
          method: "GET",
          url: {
            path: ["api", "v1", "models"],
            query: [
              {
                key: "role",
                value: "chat.fast",
                description: { content: "(Required)" },
              },
              {
                key: "capability",
                value: "random-choice",
                description: { content: "" },
              },
            ],
          },
        },
      },
    ],
  });
  const output = postprocess(input);
  const query = output.item.find((folder) => folder.name === "LLM models")
    .item[0].request.url.query;
  assert.equal(query[0].value, "chat.fast");
  assert.equal(query[0].disabled, false);
  assert.equal(query[1].value, "");
  assert.equal(query[1].disabled, true);
});

test("runs deletion checks and logout after model role assignment", () => {
  const input = structuredClone(raw);
  input.item
    .find((folder) => folder.name === "Auth")
    .item.push({
      name: "logout",
      request: {
        method: "POST",
        url: { path: ["api", "v1", "auth", "logout"] },
      },
    });
  input.item
    .find((folder) => folder.name === "LLM providers")
    .item.push({
      name: "delete provider",
      request: {
        method: "DELETE",
        url: { path: ["api", "v1", "providers", ":providerId"] },
      },
    });
  input.item.push({
    name: "LLM models",
    item: [
      {
        name: "delete model",
        request: {
          method: "DELETE",
          url: { path: ["api", "v1", "models", ":modelId"] },
        },
      },
    ],
  });
  input.item.push({ name: "LLM model roles", item: [] });
  const output = postprocess(input);
  assert.deepEqual(
    output.item.slice(-2).map((folder) => folder.name),
    ["Lifecycle", "Logout"],
  );
  assert.deepEqual(
    output.item.at(-2).item.map((request) => request.name),
    ["delete model", "delete provider"],
  );
  assert.equal(
    output.item.find((folder) => folder.name === "Auth").item.length,
    1,
  );
});

test("asserts successful login and create status instead of accepting unauthorized responses", () => {
  const output = postprocess(structuredClone(raw));
  const login = output.item.find((folder) => folder.name === "Auth").item[0];
  const create = output.item.find((folder) => folder.name === "LLM providers")
    .item[0];
  assert.match(login.event[0].script.exec.join("\n"), /expected status.*200/);
  assert.match(create.event[0].script.exec.join("\n"), /expected status.*201/);
});

test("uses the cookie jar for every request: no collection or request auth header", () => {
  const input = structuredClone(raw);
  input.auth = { type: "apikey", apikey: [{ key: "in", value: "header" }] };
  const output = postprocess(input);
  assert.deepEqual(output.auth, { type: "noauth" });
  assert.deepEqual(
    output.item.find((folder) => folder.name === "LLM providers").item[0].request
      .auth,
    { type: "noauth" },
  );
  assert.ok(!output.item.some((folder) => folder.name === "Internal"));
  assert.ok(!JSON.stringify(output).includes("serviceToken"));
});

test("looks the shared organization up first and creates it only when it is missing, so a run leaks no organization", () => {
  const request = (name, method, path) => ({
    name,
    request: { method, url: { host: ["{{baseUrl}}"], path } },
  });
  const input = structuredClone(raw);
  input.item.push({
    name: "Organizations",
    item: [
      request("list", "GET", ["api", "v1", "orgs"]),
      request("provision", "POST", ["api", "v1", "orgs", ":orgId", "provision"]),
      request("create", "POST", ["api", "v1", "orgs"]),
    ],
  });
  const output = postprocess(input);
  const folder = output.item.find((item) => item.name === "Organizations");
  assert.deepEqual(
    folder.item.map((item) => item.name),
    ["list", "create", "provision"],
  );
  const script = (item, listen = "test") => item.event.find((e) => e.listen === listen).script.exec.join("\n");
  assert.match(script(folder.item[0]), /API test \(shared\)/);
  assert.match(script(folder.item[0]), /orgId/);
  assert.match(script(folder.item[1], "prerequest"), /skipRequest/);
  assert.match(script(folder.item[1]), /expected status.*201/);
  assert.match(script(folder.item[1]), /orgId/);
  assert.match(script(folder.item[2]), /expected status.*200/);
});

test("orders the Apps folder right after Organizations, with no expected statuses", () => {
  const request = (name, method, path) => ({
    name,
    request: { method, url: { host: ["{{baseUrl}}"], path } },
  });
  const input = structuredClone(raw);
  input.item.push(
    {
      name: "Apps",
      item: [
        request("proxy get", "GET", ["api", "v1", "orgs", ":orgId", "apps", "ragx", ":path"]),
      ],
    },
    { name: "Organizations", item: [request("create", "POST", ["api", "v1", "orgs"])] },
  );
  const output = postprocess(input);
  const names = output.item.map((folder) => folder.name);
  assert.equal(names.indexOf("Apps"), names.indexOf("Organizations") + 1);
  const apps = output.item.find((folder) => folder.name === "Apps");
  assert.ok(!JSON.stringify(apps).includes("expected status"));
});

test("orders the Conversations folder after Agents and declares conversationId", () => {
  const request = (name, method, path) => ({
    name,
    request: { method, url: { host: ["{{baseUrl}}"], path } },
  });
  const input = structuredClone(raw);
  input.item.push(
    { name: "Conversations", item: [request("list", "GET", ["api", "v1", "orgs", ":orgId", "conversations"])] },
    { name: "Agents", item: [request("list agents", "GET", ["api", "v1", "orgs", ":orgId", "agents"])] },
    { name: "Apps", item: [] },
  );
  const output = postprocess(input);
  const names = output.item.map((folder) => folder.name);
  assert.equal(names.indexOf("Conversations"), names.indexOf("Agents") + 1);
  assert.ok(names.indexOf("Conversations") < names.indexOf("Apps"));
  assert.ok(output.variable.some((v) => v.key === "conversationId" && v.value === ""));
});

test("puts the Chat folder after Conversations and checks its three requests without starting a run", () => {
  const request = (name, method, path, body) => ({
    name,
    request: { method, url: { host: ["{{baseUrl}}"], path }, body: body && { mode: "raw", raw: JSON.stringify(body) } },
  });
  const script = (item) => item.event.find((e) => e.listen === "test").script.exec.join("\n");
  const input = structuredClone(raw);
  input.item.push(
    { name: "Apps", item: [] },
    { name: "Conversations", item: [request("list", "GET", ["api", "v1", "orgs", ":orgId", "conversations"])] },
    {
      name: "Chat",
      item: [
        request("chat", "POST", ["api", "v1", "orgs", ":orgId", "chat"], { id: "c", trigger: "submit-message" }),
        request("stop", "POST", ["api", "v1", "orgs", ":orgId", "runs", ":runId", "stop"]),
        request("steer", "POST", ["api", "v1", "orgs", ":orgId", "runs", ":runId", "steer"], { text: "x" }),
        request("inspector", "GET", ["api", "v1", "orgs", ":orgId", "runs", ":runId", "inspector"]),
      ],
    },
  );
  const output = postprocess(input);
  const names = output.item.map((folder) => folder.name);
  assert.equal(names.indexOf("Chat"), names.indexOf("Conversations") + 1);
  assert.ok(names.indexOf("Chat") < names.indexOf("Apps"));
  const [chat, stop, steer, inspector] = output.item.find((folder) => folder.name === "Chat").item;
  assert.equal(JSON.parse(chat.request.body.raw).trigger, "unsupported", "an unsupported trigger never starts a run");
  assert.match(script(chat), /expected status.*400/);
  assert.match(script(stop), /expected status.*404/);
  assert.match(script(steer), /expected status.*409/, "no run has the example run id, so a steer never queues");
  assert.match(script(inspector), /expected status.*404/, "no run has the example run id, so there is nothing to inspect");
});

test("puts the Jobs folder after Chat and pins each request to a status that does not depend on ragx", () => {
  const request = (name, method, path, body) => ({
    name,
    request: { method, url: { host: ["{{baseUrl}}"], path }, body: body && { mode: "raw", raw: JSON.stringify(body) } },
  });
  const script = (item) => item.event.find((e) => e.listen === "test").script.exec.join("\n");
  const jobs = ["api", "v1", "orgs", ":orgId", "jobs"];
  const input = structuredClone(raw);
  input.item.push(
    { name: "Apps", item: [] },
    { name: "Chat", item: [request("chat", "POST", ["api", "v1", "orgs", ":orgId", "chat"], { id: "c", trigger: "submit-message" })] },
    {
      name: "Jobs",
      item: [
        request("list", "GET", [...jobs, "dead-letters"]),
        request("replay", "POST", [...jobs, "dead-letters", "replay"], { source: "core:chat.runs", entryIds: null }),
        request("discard", "DELETE", [...jobs, "dead-letters", ":source", ":entryId"]),
        request("summary", "GET", [...jobs, "ingest-summary"]),
      ],
    },
  );
  const output = postprocess(input);
  const names = output.item.map((folder) => folder.name);
  assert.equal(names.indexOf("Jobs"), names.indexOf("Chat") + 1, "after Agents, so {{orgId}} exists");
  assert.ok(names.indexOf("Jobs") < names.indexOf("Apps"));
  const [list, replay, discard, summary] = output.item.find((folder) => folder.name === "Jobs").item;
  assert.match(script(list), /expected status.*200/, "a ragx outage is per source, never a failure");
  assert.match(script(replay), /expected status.*409/, "a core source is never replayable");
  assert.match(script(discard), /expected status.*404/, "no core entry has the example id");
  assert.match(script(summary), /expected status.*200/);
});

test("runs the platform role clear in Lifecycle after the in-use guards and accepts its 204", () => {
  const request = (name, method, path) => ({
    name,
    request: { method, url: { host: ["{{baseUrl}}"], path } },
  });
  const input = structuredClone(raw);
  input.item.push({
    name: "LLM model roles",
    item: [request("clear role", "DELETE", ["api", "v1", "model-roles", ":role"])],
  });
  input.item.push({
    name: "LLM models",
    item: [request("delete model", "DELETE", ["api", "v1", "models", ":modelId"])],
  });
  const output = postprocess(input);
  const lifecycle = output.item.find((folder) => folder.name === "Lifecycle");
  assert.deepEqual(
    lifecycle.item.map((item) => item.name),
    ["delete model", "clear role", "delete model (cleanup)"],
  );
  assert.match(lifecycle.item[1].event[0].script.exec.join("\n"), /expected status.*204/);
  assert.match(lifecycle.item[2].event[0].script.exec.join("\n"), /expected status.*200/);
  assert.match(output.event.find((e) => e.listen === "test").script.exec.join("\n"), /code === 204\) return/);
});

test("runs the org model-role requests after the organization is created", () => {
  const request = (name, method, path) => ({
    name,
    request: { method, url: { host: ["{{baseUrl}}"], path } },
  });
  const input = structuredClone(raw);
  input.item.push(
    {
      name: "LLM model roles",
      item: [request("list org roles", "GET", ["api", "v1", "orgs", ":orgId", "model-roles"])],
    },
    { name: "Organizations", item: [request("create", "POST", ["api", "v1", "orgs"])] },
  );
  const output = postprocess(input);
  const organizations = output.item.find((folder) => folder.name === "Organizations");
  assert.deepEqual(
    organizations.item.map((item) => item.name),
    ["create", "list org roles"],
  );
  assert.equal(output.item.find((folder) => folder.name === "LLM model roles").item.length, 0);
});

test("deletes the model and the provider it created once the role no longer pins them", () => {
  const request = (name, method, path) => ({
    name,
    request: { method, url: { host: ["{{baseUrl}}"], path } },
  });
  const input = structuredClone(raw);
  input.item.push(
    { name: "LLM model roles", item: [request("clear role", "DELETE", ["api", "v1", "model-roles", ":role"])] },
    { name: "LLM models", item: [request("delete model", "DELETE", ["api", "v1", "models", ":modelId"])] },
    { name: "LLM providers", item: [request("delete provider", "DELETE", ["api", "v1", "providers", ":providerId"])] },
  );
  const lifecycle = postprocess(input).item.find((folder) => folder.name === "Lifecycle");
  assert.deepEqual(lifecycle.item.map((item) => item.name), [
    "delete model", "delete provider", "clear role", "delete model (cleanup)", "delete provider (cleanup)",
  ]);
  assert.notEqual(lifecycle.item[0], lifecycle.item[3], "the cleanup requests are copies, not the guard requests");
  assert.match(lifecycle.item[0].event[0].script.exec.join("\n"), /expected status.*409/);
  assert.match(lifecycle.item[3].event[0].script.exec.join("\n"), /expected status.*200/);
  assert.match(lifecycle.item[4].event[0].script.exec.join("\n"), /expected status.*200/);
});

test("skips the browser-only Google sign-in routes", () => {
  const request = (name, segment) => ({
    name,
    request: { method: "GET", url: { path: ["api", "v1", "auth", "google", segment] } },
  });
  const out = postprocess({
    item: [{ name: "Auth", item: [request("start", "start"), request("callback", "callback")] }],
  });
  for (const item of out.item[0].item) {
    assert.deepEqual(item.event[0].script.exec, ["pm.execution.skipRequest();"]);
  }
});
