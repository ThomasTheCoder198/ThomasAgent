import assert from "node:assert/strict";
import { execSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const contracts = fileURLToPath(new URL("..", import.meta.url));
const RAW = "postman/.raw.json";
const COLLECTION = "postman/thomasagent.postman_collection.json";

const readText = (file) => fs.readFileSync(file, "utf8").replaceAll("\r\n", "\n");

// CI runs `task gen` and rejects any difference, so generation must be repeatable and the file current.
test("the committed collection is what gen:postman produces", (t) => {
  const out = fs.mkdtempSync(path.join(os.tmpdir(), "postman-gen-"));
  t.after(() => fs.rmSync(out, { recursive: true, force: true }));
  const { scripts } = JSON.parse(readText(path.join(contracts, "package.json")));
  const generated = path.join(out, "collection.json");
  const command = scripts["gen:postman"]
    .replaceAll(RAW, `"${path.join(out, "raw.json")}"`)
    .replace(COLLECTION, `"${generated}"`);
  const PATH = [path.join(contracts, "node_modules", ".bin"), process.env.PATH].join(path.delimiter);

  execSync(command, { cwd: contracts, env: { ...process.env, PATH }, stdio: "pipe" });

  assert.ok(readText(generated) === readText(path.join(contracts, COLLECTION)), "run `task gen` and commit");
});
