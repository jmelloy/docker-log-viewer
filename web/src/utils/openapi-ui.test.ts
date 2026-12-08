import assert from "node:assert/strict";
import { test } from "node:test";
import { generateSamplePrompt, parseOpenAPISpec } from "./openapi.ts";
import {
  UNTAGGED,
  endpointKey,
  filterEndpoints,
  groupEndpointsByTag,
  parseHeaderLines,
  segmentPrompt,
} from "./openapi-ui.ts";
import { SAMPLE_OPENAPI_SPEC } from "./openapi-sample.ts";

const spec = parseOpenAPISpec(SAMPLE_OPENAPI_SPEC);

test("endpointKey combines method and path", () => {
  assert.equal(endpointKey({ method: "get", path: "/pets/{petId}" }), "GET /pets/{petId}");
});

test("groupEndpointsByTag keeps tag order and puts untagged last", () => {
  const groups = groupEndpointsByTag(spec.endpoints);
  assert.deepEqual(
    groups.map((g) => g.tag),
    ["pets", "store", UNTAGGED]
  );
  assert.equal(groups[0].endpoints.length, 4);
  assert.equal(groups[2].endpoints[0].path, "/health");
});

test("filterEndpoints matches text across fields and filters by method", () => {
  assert.deepEqual(filterEndpoints(spec.endpoints, "order").map(endpointKey), ["POST /store/orders"]);
  assert.deepEqual(filterEndpoints(spec.endpoints, "GETPET").map(endpointKey), ["GET /pets/{petId}"]);
  assert.deepEqual(filterEndpoints(spec.endpoints, "pets", "delete").map(endpointKey), ["DELETE /pets/{petId}"]);
  assert.equal(filterEndpoints(spec.endpoints, "  ").length, spec.endpoints.length);
});

test("segmentPrompt separates headings, JSON blocks and the curl command", () => {
  const createPet = spec.endpoints.find((e) => e.operationId === "createPet");
  const prompt = generateSamplePrompt(createPet, spec.baseUrl);
  const segments = segmentPrompt(prompt.prompt);
  const kinds = segments.map((s) => s.kind);

  assert.equal(segments[0].kind, "text");
  assert.match(segments[0].content, /^Call POST \/pets/);
  assert.ok(kinds.includes("heading"));

  const json = segments.filter((s) => s.kind === "json");
  assert.equal(json.length, 2, "request body and response example");
  assert.deepEqual(JSON.parse(json[0].content), { name: "Rex", tag: "dog" });

  const bash = segments.filter((s) => s.kind === "bash");
  assert.equal(bash.length, 1);
  assert.equal(bash[0].content, prompt.curl);

  // Re-joining every segment yields the original prompt.
  assert.equal(segments.map((s) => s.content).join("\n"), prompt.prompt);
});

test("segmentPrompt leaves unparseable bracketed text as prose", () => {
  const segments = segmentPrompt("Intro\n{not json\nmore");
  assert.deepEqual(segments, [{ kind: "text", content: "Intro\n{not json\nmore" }]);
});

test("parseHeaderLines parses Name: value lines", () => {
  assert.deepEqual(parseHeaderLines("Content-Type: application/json\n\nbad line\nX-Url: http://a:1\n"), {
    "Content-Type": "application/json",
    "X-Url": "http://a:1",
  });
});
