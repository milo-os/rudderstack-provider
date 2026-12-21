import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { transformEvent } from "./people-only.js";

const person = "357579376847498522";
const machine = "f9f524e1-4315-40e6-980c-9e11255aa0bd";

const kept = {
  "sign-up identify with email": { type: "identify", userId: person, traits: { email: "a@example.com" } },
  "Signed Up, which carries no changeSource": { type: "track", event: "Signed Up", userId: person, properties: {} },
  "Active, which carries no properties": { type: "track", event: "Active", userId: person },
  "datumctl Used": { type: "track", event: "datumctl Used", userId: person, properties: {} },
  "Domain Added by a person": { type: "track", event: "Domain Added", userId: person, properties: { changeSource: "human", project: "p1" } },
  "Workload Removed by a person": { type: "track", event: "Workload Removed", userId: person, properties: { changeSource: "human" } },
};

const dropped = {
  "a machine account's event": { type: "track", event: "DNS Record Set Added", userId: machine, properties: { changeSource: "automation", project: "qa-synthetics" } },
  "automation under a numeric userId": { type: "track", event: "Domain Added", userId: person, properties: { changeSource: "automation" } },
  "a removal by the platform": { type: "track", event: "Domain Removed", userId: person, properties: { changeSource: "system" } },
  "an organization-level event with only an anonymousId": { type: "track", event: "Payment Method Attached", anonymousId: "globex", properties: { name: "pm1" } },
  "a group call": { type: "group", userId: person, groupId: "globex", traits: { name: "globex" } },
  "a machine account's identify": { type: "identify", userId: machine, traits: {} },
  "a page call": { type: "page", userId: person },
  "an event without a userId": { type: "track", event: "Domain Added", properties: { changeSource: "human" } },
  "an event with an empty userId": { type: "track", event: "Domain Added", userId: "", properties: { changeSource: "human" } },
  "a track whose changeSource is null": { type: "track", event: "Domain Added", userId: person, properties: { changeSource: null } },
  "a call without a type": { event: "Domain Added", userId: person, properties: { changeSource: "human" } },
};

for (const [name, event] of Object.entries(kept)) {
  test(`keeps ${name}, unchanged`, () => {
    assert.deepEqual(transformEvent(structuredClone(event)), event);
  });
}

for (const [name, event] of Object.entries(dropped)) {
  test(`drops ${name}`, () => {
    assert.equal(transformEvent(structuredClone(event)), null);
  });
}

// The first line is how someone tells which version the dashboard runs.
test("starts with its name and version", () => {
  const source = readFileSync(new URL("./people-only.js", import.meta.url), "utf8");
  assert.match(source.split("\n")[0], /^\/\/ people-only, version \d+$/);
});

// people-only replaces loops-people-only at the Loops cutover, so the two must
// agree on every sample until then.
test("agrees with loops-people-only on every sample", async () => {
  const loops = await import("./loops-people-only.js");
  for (const event of [...Object.values(kept), ...Object.values(dropped)]) {
    assert.deepEqual(transformEvent(structuredClone(event)), loops.transformEvent(structuredClone(event)));
  }
});
