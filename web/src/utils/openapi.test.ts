import assert from "node:assert/strict";
import { test } from "node:test";
import { buildExampleUrl, generateExample, generateSamplePrompts, parseOpenAPISpec } from "./openapi.ts";

const petstore = {
  openapi: "3.0.3",
  info: { title: "Petstore", version: "1.2.0" },
  servers: [{ url: "https://{env}.example.com/v1/", variables: { env: { default: "api" } } }],
  paths: {
    "/pets": {
      get: {
        operationId: "listPets",
        summary: "List pets",
        tags: ["pets"],
        parameters: [
          { name: "limit", in: "query", schema: { type: "integer" } },
          { name: "status", in: "query", required: true, schema: { type: "string", enum: ["available", "sold"] } },
        ],
        responses: {
          "200": {
            description: "A list of pets",
            content: { "application/json": { schema: { type: "array", items: { $ref: "#/components/schemas/Pet" } } } },
          },
        },
      },
      post: {
        summary: "Create a pet",
        requestBody: { $ref: "#/components/requestBodies/NewPet" },
        responses: { "201": { $ref: "#/components/responses/PetResponse" } },
      },
    },
    "/pets/{petId}": {
      parameters: [
        { $ref: "#/components/parameters/PetId" },
        { name: "X-Request-ID", in: "header", schema: { type: "string", format: "uuid" } },
      ],
      get: {
        summary: "Get a pet",
        parameters: [{ name: "petId", in: "path", required: true, schema: { type: "integer", example: 42 } }],
        responses: { "404": { description: "Not found" }, "200": { $ref: "#/components/responses/PetResponse" } },
      },
      delete: { deprecated: true, responses: { "204": { description: "Deleted" } } },
    },
  },
  components: {
    parameters: { PetId: { name: "petId", in: "path", required: true, schema: { type: "string" } } },
    requestBodies: {
      NewPet: {
        required: true,
        content: {
          "application/xml": { schema: { type: "string" } },
          "application/json": { schema: { $ref: "#/components/schemas/NewPet" } },
        },
      },
    },
    responses: {
      PetResponse: {
        description: "A pet",
        content: { "application/json": { schema: { $ref: "#/components/schemas/Pet" } } },
      },
    },
    schemas: {
      NewPet: {
        type: "object",
        required: ["name"],
        properties: {
          name: { type: "string", example: "Rex" },
          birthday: { type: "string", format: "date" },
          tags: { type: "array", items: { type: "string" } },
        },
      },
      Pet: {
        allOf: [
          { $ref: "#/components/schemas/NewPet" },
          {
            type: "object",
            properties: { id: { type: "integer", format: "int64" }, parent: { $ref: "#/components/schemas/Pet" } },
          },
        ],
      },
    },
  },
};

test("parses OpenAPI 3 metadata, endpoints, methods and parameters", () => {
  const spec = parseOpenAPISpec(JSON.stringify(petstore));
  assert.equal(spec.title, "Petstore");
  assert.equal(spec.version, "1.2.0");
  assert.equal(spec.specVersion, "3.0.3");
  assert.equal(spec.baseUrl, "https://api.example.com/v1");
  assert.deepEqual(
    spec.endpoints.map((e) => `${e.method} ${e.path}`),
    ["get /pets", "post /pets", "get /pets/{petId}", "delete /pets/{petId}"]
  );

  const list = spec.endpoints[0];
  assert.equal(list.operationId, "listPets");
  assert.deepEqual(list.tags, ["pets"]);
  assert.deepEqual(
    list.queryParameters.map((p) => [p.name, p.required, p.example]),
    [
      ["limit", false, 10],
      ["status", true, "available"],
    ]
  );

  // Operation-level path param overrides the shared $ref'd one; header params are inherited.
  const get = spec.endpoints[2];
  assert.deepEqual(
    get.pathParameters.map((p) => [p.name, p.schema.type, p.example, p.required]),
    [["petId", "integer", 42, true]]
  );
  assert.deepEqual(
    get.headerParameters.map((p) => [p.name, p.example]),
    [["X-Request-ID", "123e4567-e89b-12d3-a456-426614174000"]]
  );
  assert.equal(spec.endpoints[3].deprecated, true);
  assert.equal(spec.endpoints[3].pathParameters[0].schema.type, "string");
});

test("extracts request bodies and responses with resolved refs", () => {
  const [list, create, get] = parseOpenAPISpec(petstore).endpoints;
  assert.equal(list.requestBody, null);

  assert.equal(create.requestBody.contentType, "application/json");
  assert.equal(create.requestBody.required, true);
  assert.deepEqual(create.requestBody.schema.required, ["name"]);
  assert.deepEqual(create.requestBody.example, { name: "Rex", birthday: "2024-01-01", tags: ["string"] });

  assert.deepEqual(
    create.responses.map((r) => [r.status, r.description, r.contentType]),
    [["201", "A pet", "application/json"]]
  );
  // Recursive Pet.parent reference is cut off instead of looping forever.
  assert.deepEqual(create.responses[0].example, {
    name: "Rex",
    birthday: "2024-01-01",
    tags: ["string"],
    id: 1,
    parent: null,
  });
  assert.deepEqual(list.responses[0].example, [create.responses[0].example]);
  assert.deepEqual(
    get.responses.map((r) => r.status),
    ["200", "404"]
  );
  assert.equal(get.responses[1].schema, undefined);
});

test("supports Swagger 2.0 body, formData and response schemas", () => {
  const spec = parseOpenAPISpec({
    swagger: "2.0",
    info: { title: "Legacy", version: "1" },
    host: "legacy.example.com",
    basePath: "/api",
    schemes: ["http"],
    paths: {
      "/users": {
        post: {
          parameters: [{ name: "user", in: "body", required: true, schema: { $ref: "#/definitions/User" } }],
          responses: { "200": { description: "OK", schema: { $ref: "#/definitions/User" } } },
        },
      },
      "/users/{id}/avatar": {
        put: {
          parameters: [
            { name: "id", in: "path", required: true, type: "integer" },
            { name: "file", in: "formData", required: true, type: "file" },
            { name: "ids", in: "query", type: "array", items: { type: "integer" } },
          ],
          responses: { "204": { description: "Uploaded" } },
        },
      },
    },
    definitions: {
      User: { type: "object", properties: { email: { type: "string", format: "email" }, admin: { type: "boolean" } } },
    },
  });

  assert.equal(spec.baseUrl, "http://legacy.example.com/api");
  const [create, upload] = spec.endpoints;
  assert.equal(create.requestBody.contentType, "application/json");
  assert.deepEqual(create.requestBody.example, { email: "user@example.com", admin: true });
  assert.deepEqual(create.responses[0].example, { email: "user@example.com", admin: true });

  assert.equal(upload.requestBody.contentType, "multipart/form-data");
  assert.deepEqual(upload.requestBody.example, { file: "<file>" });
  assert.deepEqual(upload.pathParameters[0].example, 1);
  assert.deepEqual(upload.queryParameters[0].example, [1]);
  assert.equal(buildExampleUrl(upload, spec.baseUrl), "http://legacy.example.com/api/users/1/avatar?ids=1");
});

test("generates sample prompts with URLs, bodies and curl commands", () => {
  const prompts = generateSamplePrompts(petstore);
  assert.equal(prompts.length, 4);

  const [list, create, get, remove] = prompts;
  assert.equal(list.title, "List pets");
  assert.equal(list.url, "https://api.example.com/v1/pets?limit=10&status=available");
  assert.match(list.prompt, /^Call GET \/pets to list pets\./);
  assert.match(
    list.prompt,
    /Query parameters:\n {2}- limit=10 \(integer, optional\)\n {2}- status=available \(string, required\)/
  );
  assert.match(list.prompt, /Expected response: 200 A list of pets/);

  assert.deepEqual(create.body, { name: "Rex", birthday: "2024-01-01", tags: ["string"] });
  assert.match(create.prompt, /Request body \(application\/json, required\):\n\{\n {2}"name": "Rex"/);
  assert.equal(
    create.curl,
    [
      "curl -X POST 'https://api.example.com/v1/pets'",
      "-H 'Content-Type: application/json'",
      `-d '{"name":"Rex","birthday":"2024-01-01","tags":["string"]}'`,
    ].join(" \\\n  ")
  );

  assert.equal(get.url, "https://api.example.com/v1/pets/42");
  assert.match(get.prompt, /Expected response: 200 A pet/);
  assert.match(get.curl, /-H 'X-Request-ID: 123e4567-e89b-12d3-a456-426614174000'/);

  assert.equal(remove.title, "DELETE /pets/{petId}");
  assert.match(remove.prompt, /deprecated/);
  assert.equal(
    generateSamplePrompts(petstore, "http://localhost:8080")[0].url.startsWith("http://localhost:8080/pets"),
    true
  );

  const [fallback] = generateSamplePrompts({
    openapi: "3.0.0",
    paths: { "/x": { get: { responses: { default: { description: "Error" }, "2XX": { description: "Success" } } } } },
  });
  assert.match(fallback.prompt, /Expected response: 2XX Success/, "prefers 2xx response over first listed");
});

test("generates examples for common schema shapes", () => {
  assert.equal(generateExample({ type: "string", format: "date-time" }), "2024-01-01T00:00:00Z");
  assert.equal(generateExample({ type: "integer", minimum: 5 }), 5);
  assert.equal(generateExample({ type: ["null", "number"] }), 1.5);
  assert.equal(generateExample({ type: "string", default: "x", enum: ["a"] }), "x");
  assert.equal(generateExample({ oneOf: [{ type: "null" }, { type: "boolean" }] }), true);
  assert.deepEqual(generateExample({ type: "object", additionalProperties: { type: "integer" } }), { key: 1 });
  assert.equal(generateExample(undefined), null);
});

test("rejects invalid specs", () => {
  assert.throws(() => parseOpenAPISpec("not json"), /Invalid OpenAPI JSON/);
  assert.throws(() => parseOpenAPISpec("[]"), /must be a JSON object/);
  assert.throws(() => parseOpenAPISpec({ info: {} }), /"openapi" or "swagger"/);
  assert.throws(() => parseOpenAPISpec({ openapi: "3.1.0", paths: [] }), /"paths" must be an object/);
  assert.deepEqual(parseOpenAPISpec({ openapi: "3.1.0" }).endpoints, []);
});
