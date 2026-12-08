/**
 * OpenAPI (Swagger) spec parsing and sample prompt generation.
 *
 * Supports OpenAPI 3.x and Swagger 2.0 JSON documents. Local `$ref`s
 * (e.g. `#/components/schemas/User`, `#/definitions/User`) are resolved,
 * and recursive schemas are cut off rather than expanded forever.
 */

export type HttpMethod = "get" | "put" | "post" | "delete" | "options" | "head" | "patch" | "trace";

export const HTTP_METHODS: HttpMethod[] = ["get", "put", "post", "delete", "options", "head", "patch", "trace"];

export interface OpenAPISchema {
  $ref?: string;
  type?: string | string[];
  format?: string;
  description?: string;
  example?: unknown;
  examples?: unknown[];
  default?: unknown;
  enum?: unknown[];
  const?: unknown;
  nullable?: boolean;
  properties?: Record<string, OpenAPISchema>;
  required?: string[];
  additionalProperties?: boolean | OpenAPISchema;
  items?: OpenAPISchema;
  allOf?: OpenAPISchema[];
  oneOf?: OpenAPISchema[];
  anyOf?: OpenAPISchema[];
  minimum?: number;
  maximum?: number;
  [key: string]: unknown;
}

export interface OpenAPIParameter {
  name: string;
  in: "path" | "query" | "header" | "cookie" | "body" | "formData";
  description?: string;
  required?: boolean;
  schema?: OpenAPISchema;
  example?: unknown;
  // Swagger 2.0 non-body parameters put schema fields on the parameter itself.
  type?: string;
  format?: string;
  items?: OpenAPISchema;
  enum?: unknown[];
  default?: unknown;
  $ref?: string;
}

export interface ParsedParameter {
  name: string;
  in: OpenAPIParameter["in"];
  required: boolean;
  description?: string;
  schema: OpenAPISchema;
  example: unknown;
}

export interface ParsedRequestBody {
  contentType: string;
  required: boolean;
  description?: string;
  schema: OpenAPISchema;
  example: unknown;
}

export interface ParsedResponse {
  status: string;
  description?: string;
  contentType?: string;
  schema?: OpenAPISchema;
  example?: unknown;
}

export interface OpenAPIEndpoint {
  path: string;
  method: HttpMethod;
  operationId?: string;
  summary?: string;
  description?: string;
  tags: string[];
  deprecated: boolean;
  pathParameters: ParsedParameter[];
  queryParameters: ParsedParameter[];
  headerParameters: ParsedParameter[];
  requestBody: ParsedRequestBody | null;
  responses: ParsedResponse[];
}

export interface ParsedOpenAPISpec {
  title: string;
  version: string;
  specVersion: string;
  baseUrl: string;
  endpoints: OpenAPIEndpoint[];
}

export interface SamplePrompt {
  endpoint: OpenAPIEndpoint;
  title: string;
  prompt: string;
  url: string;
  body?: unknown;
  curl: string;
}

type AnyObject = Record<string, any>;

const MAX_DEPTH = 8;

function isObject(value: unknown): value is AnyObject {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

/** Parse a JSON string (or already-parsed object) into a normalized endpoint list. */
export function parseOpenAPISpec(input: string | object): ParsedOpenAPISpec {
  let doc: unknown = input;
  if (typeof input === "string") {
    try {
      doc = JSON.parse(input);
    } catch (err) {
      throw new Error(`Invalid OpenAPI JSON: ${(err as Error).message}`);
    }
  }
  if (!isObject(doc)) throw new Error("OpenAPI spec must be a JSON object.");
  const specVersion = String(doc.openapi ?? doc.swagger ?? "");
  if (!specVersion) throw new Error('OpenAPI spec must include an "openapi" or "swagger" version field.');
  if (doc.paths !== undefined && !isObject(doc.paths)) throw new Error('OpenAPI "paths" must be an object.');

  const isSwagger2 = !!doc.swagger && !doc.openapi;
  const resolver = new RefResolver(doc);
  const endpoints: OpenAPIEndpoint[] = [];

  for (const [path, rawPathItem] of Object.entries(doc.paths || {})) {
    const pathItem = resolver.deref(rawPathItem);
    if (!isObject(pathItem)) continue;
    const sharedParams: unknown[] = Array.isArray(pathItem.parameters) ? pathItem.parameters : [];

    for (const method of HTTP_METHODS) {
      const operation = pathItem[method];
      if (!isObject(operation)) continue;
      endpoints.push(parseOperation(path, method, operation, sharedParams, doc, resolver, isSwagger2));
    }
  }

  return {
    title: String(doc.info?.title ?? ""),
    version: String(doc.info?.version ?? ""),
    specVersion,
    baseUrl: getBaseUrl(doc, isSwagger2),
    endpoints,
  };
}

function getBaseUrl(doc: AnyObject, isSwagger2: boolean): string {
  if (isSwagger2) {
    if (!doc.host) return (doc.basePath || "").replace(/\/$/, "");
    const scheme = Array.isArray(doc.schemes) && doc.schemes.length ? doc.schemes[0] : "https";
    return `${scheme}://${doc.host}${doc.basePath || ""}`.replace(/\/$/, "");
  }
  const server = Array.isArray(doc.servers) ? doc.servers[0] : undefined;
  if (!isObject(server) || typeof server.url !== "string") return "";
  // Substitute server variables with their defaults.
  const url = server.url.replace(/\{([^}]+)\}/g, (match: string, name: string) => {
    const value = server.variables?.[name]?.default;
    return value !== undefined ? String(value) : match;
  });
  return url.replace(/\/$/, "");
}

function parseOperation(
  path: string,
  method: HttpMethod,
  operation: AnyObject,
  sharedParams: unknown[],
  doc: AnyObject,
  resolver: RefResolver,
  isSwagger2: boolean
): OpenAPIEndpoint {
  // Operation-level parameters override path-level ones with the same name + location.
  const merged = new Map<string, OpenAPIParameter>();
  for (const raw of [...sharedParams, ...(Array.isArray(operation.parameters) ? operation.parameters : [])]) {
    const param = resolver.deref(raw) as OpenAPIParameter;
    if (!isObject(param) || !param.name || !param.in) continue;
    merged.set(`${param.in}:${param.name}`, param);
  }
  const params = [...merged.values()];

  const endpoint: OpenAPIEndpoint = {
    path,
    method,
    operationId: operation.operationId,
    summary: operation.summary,
    description: operation.description,
    tags: Array.isArray(operation.tags) ? operation.tags : [],
    deprecated: !!operation.deprecated,
    pathParameters: [],
    queryParameters: [],
    headerParameters: [],
    requestBody: null,
    responses: [],
  };

  const formParams: OpenAPIParameter[] = [];
  for (const param of params) {
    if (param.in === "body") {
      const schema = resolver.resolveSchema(param.schema || {});
      const contentType = firstOf(operation.consumes) || firstOf(doc.consumes) || "application/json";
      endpoint.requestBody = {
        contentType,
        required: !!param.required,
        description: param.description,
        schema,
        example: generateExample(schema),
      };
      continue;
    }
    if (param.in === "formData") {
      formParams.push(param);
      continue;
    }
    const parsed = parseParameter(param, resolver);
    if (param.in === "path") endpoint.pathParameters.push({ ...parsed, required: true });
    else if (param.in === "query") endpoint.queryParameters.push(parsed);
    else if (param.in === "header") endpoint.headerParameters.push(parsed);
  }

  if (formParams.length && !endpoint.requestBody) {
    const schema: OpenAPISchema = { type: "object", properties: {}, required: [] };
    for (const param of formParams) {
      schema.properties[param.name] = parameterSchema(param, resolver);
      if (param.required) schema.required.push(param.name);
    }
    const contentType =
      firstOf(operation.consumes) ||
      (formParams.some((p) => p.type === "file") ? "multipart/form-data" : "application/x-www-form-urlencoded");
    endpoint.requestBody = {
      contentType,
      required: formParams.some((p) => p.required),
      schema,
      example: generateExample(schema),
    };
  }

  if (!isSwagger2 && operation.requestBody) {
    const body = resolver.deref(operation.requestBody);
    if (isObject(body)) {
      const [contentType, media] = pickMediaType(body.content);
      if (contentType) {
        const schema = resolver.resolveSchema(media.schema || {});
        endpoint.requestBody = {
          contentType,
          required: !!body.required,
          description: body.description,
          schema,
          example: mediaExample(media, resolver) ?? generateExample(schema),
        };
      }
    }
  }

  for (const [status, rawResponse] of Object.entries(isObject(operation.responses) ? operation.responses : {})) {
    const response = resolver.deref(rawResponse);
    if (!isObject(response)) continue;
    const parsed: ParsedResponse = { status, description: response.description };
    if (isSwagger2) {
      if (response.schema) {
        parsed.contentType = firstOf(operation.produces) || firstOf(doc.produces) || "application/json";
        parsed.schema = resolver.resolveSchema(response.schema);
        parsed.example = response.examples?.[parsed.contentType] ?? generateExample(parsed.schema);
      }
    } else {
      const [contentType, media] = pickMediaType(response.content);
      if (contentType) {
        parsed.contentType = contentType;
        parsed.schema = resolver.resolveSchema(media.schema || {});
        parsed.example = mediaExample(media, resolver) ?? generateExample(parsed.schema);
      }
    }
    endpoint.responses.push(parsed);
  }

  return endpoint;
}

function firstOf(value: unknown): string | undefined {
  return Array.isArray(value) && typeof value[0] === "string" ? value[0] : undefined;
}

/** Prefer JSON media types, falling back to the first declared one. */
function pickMediaType(content: unknown): [string, AnyObject] | [undefined, undefined] {
  if (!isObject(content)) return [undefined, undefined];
  const types = Object.keys(content);
  const chosen = types.find((t) => t === "application/json") || types.find((t) => /[/+]json\b/.test(t)) || types[0];
  return chosen ? [chosen, isObject(content[chosen]) ? content[chosen] : {}] : [undefined, undefined];
}

function mediaExample(media: AnyObject, resolver: RefResolver): unknown {
  if (media.example !== undefined) return media.example;
  if (isObject(media.examples)) {
    const first = resolver.deref(Object.values(media.examples)[0]);
    if (isObject(first) && first.value !== undefined) return first.value;
  }
  return undefined;
}

function parameterSchema(param: OpenAPIParameter, resolver: RefResolver): OpenAPISchema {
  if (param.schema) return resolver.resolveSchema(param.schema);
  const schema: OpenAPISchema = {};
  for (const key of ["type", "format", "items", "enum", "default"] as const) {
    if (param[key] !== undefined) (schema as AnyObject)[key] = param[key];
  }
  return resolver.resolveSchema(schema);
}

function parseParameter(param: OpenAPIParameter, resolver: RefResolver): ParsedParameter {
  const schema = parameterSchema(param, resolver);
  return {
    name: param.name,
    in: param.in,
    required: !!param.required,
    description: param.description,
    schema,
    example: param.example ?? exampleForName(param.name, schema) ?? generateExample(schema),
  };
}

/** Friendlier examples for common parameter names when the schema has no explicit example. */
function exampleForName(name: string, schema: OpenAPISchema): unknown {
  if (schema.example !== undefined || schema.default !== undefined || schema.enum?.length) return undefined;
  const type = schemaType(schema);
  if (type === "integer" || type === "number") {
    if (/^(page)$/i.test(name)) return 1;
    if (/^(limit|per_?page|page_?size|size|count)$/i.test(name)) return 10;
    if (/^(offset|skip)$/i.test(name)) return 0;
  }
  return undefined;
}

class RefResolver {
  private doc: AnyObject;

  constructor(doc: AnyObject) {
    this.doc = doc;
  }

  /** Look up a local JSON pointer like `#/components/schemas/User`. */
  lookup(ref: string): unknown {
    if (!ref.startsWith("#/")) return undefined;
    let node: unknown = this.doc;
    for (const rawPart of ref.slice(2).split("/")) {
      const part = decodeURIComponent(rawPart).replace(/~1/g, "/").replace(/~0/g, "~");
      if (!isObject(node) && !Array.isArray(node)) return undefined;
      node = (node as AnyObject)[part];
    }
    return node;
  }

  /** Follow `$ref` chains on non-schema objects (parameters, responses, path items). */
  deref(value: unknown): unknown {
    const seen = new Set<string>();
    while (isObject(value) && typeof value.$ref === "string" && !seen.has(value.$ref)) {
      seen.add(value.$ref);
      value = this.lookup(value.$ref);
    }
    return value;
  }

  /**
   * Return a copy of the schema with all local `$ref`s inlined. A recursive
   * reference is left as `{ $ref }` so consumers can see where the cycle is.
   */
  resolveSchema(schema: unknown, stack: string[] = []): OpenAPISchema {
    if (!isObject(schema)) return {};
    if (typeof schema.$ref === "string") {
      if (stack.includes(schema.$ref) || stack.length > 32) return { $ref: schema.$ref };
      const target = this.lookup(schema.$ref);
      if (!isObject(target)) return { $ref: schema.$ref };
      const { $ref: _ref, ...siblings } = schema;
      return { ...this.resolveSchema(target, [...stack, schema.$ref]), ...siblings };
    }
    const out: OpenAPISchema = {};
    for (const [key, value] of Object.entries(schema)) {
      if (key === "properties" && isObject(value)) {
        out.properties = {};
        for (const [prop, propSchema] of Object.entries(value)) {
          out.properties[prop] = this.resolveSchema(propSchema, stack);
        }
      } else if ((key === "items" || key === "not") && isObject(value)) {
        out[key] = this.resolveSchema(value, stack);
      } else if (key === "additionalProperties" && isObject(value)) {
        out.additionalProperties = this.resolveSchema(value, stack);
      } else if ((key === "allOf" || key === "oneOf" || key === "anyOf") && Array.isArray(value)) {
        out[key] = value.map((item) => this.resolveSchema(item, stack));
      } else {
        out[key] = value;
      }
    }
    return out;
  }
}

function schemaType(schema: OpenAPISchema): string | undefined {
  if (Array.isArray(schema.type)) return schema.type.find((t) => t !== "null");
  if (schema.type) return schema.type;
  if (schema.properties || schema.additionalProperties) return "object";
  if (schema.items) return "array";
  return undefined;
}

/** Build example data for a (resolved) schema. */
export function generateExample(schema: OpenAPISchema | undefined, depth = 0): unknown {
  if (!schema || depth > MAX_DEPTH) return null;
  if (schema.example !== undefined) return schema.example;
  if (Array.isArray(schema.examples) && schema.examples.length) return schema.examples[0];
  if (schema.const !== undefined) return schema.const;
  if (schema.default !== undefined) return schema.default;
  if (Array.isArray(schema.enum) && schema.enum.length) return schema.enum[0];
  if (schema.$ref && Object.keys(schema).length === 1) return null; // unresolved / recursive reference

  if (Array.isArray(schema.allOf) && schema.allOf.length) {
    const parts = schema.allOf.map((part) => generateExample(part, depth + 1));
    if (parts.every(isObject)) {
      const { allOf: _allOf, ...rest } = schema;
      const own = rest.properties ? generateExample(rest, depth + 1) : {};
      return Object.assign({}, ...parts, isObject(own) ? own : {});
    }
    return parts.find((part) => part !== null) ?? null;
  }
  const choices = schema.oneOf || schema.anyOf;
  if (Array.isArray(choices) && choices.length) {
    const choice = choices.find((c) => schemaType(c) !== "null") || choices[0];
    return generateExample(choice, depth + 1);
  }

  switch (schemaType(schema)) {
    case "object": {
      const result: Record<string, unknown> = {};
      for (const [name, prop] of Object.entries(schema.properties || {})) {
        result[name] = generateExample(prop, depth + 1);
      }
      if (!schema.properties && isObject(schema.additionalProperties)) {
        result.key = generateExample(schema.additionalProperties, depth + 1);
      }
      return result;
    }
    case "array":
      return schema.items ? [generateExample(schema.items, depth + 1)] : [];
    case "integer":
      return typeof schema.minimum === "number" ? Math.ceil(schema.minimum) : 1;
    case "number":
      return typeof schema.minimum === "number" ? schema.minimum : 1.5;
    case "boolean":
      return true;
    case "string":
      return stringExample(schema.format);
    case "file":
      return "<file>";
    default:
      return null;
  }
}

function stringExample(format?: string): string {
  switch (format) {
    case "date-time":
      return "2024-01-01T00:00:00Z";
    case "date":
      return "2024-01-01";
    case "time":
      return "00:00:00";
    case "email":
      return "user@example.com";
    case "uuid":
      return "123e4567-e89b-12d3-a456-426614174000";
    case "uri":
    case "url":
      return "https://example.com";
    case "hostname":
      return "example.com";
    case "ipv4":
      return "192.168.0.1";
    case "ipv6":
      return "::1";
    case "byte":
      return "ZXhhbXBsZQ==";
    case "binary":
      return "<binary>";
    case "password":
      return "********";
    default:
      return "string";
  }
}

function paramValue(value: unknown): string {
  if (value === null || value === undefined) return "";
  if (Array.isArray(value)) return value.map(paramValue).join(",");
  return typeof value === "object" ? JSON.stringify(value) : String(value);
}

/** Build the request URL for an endpoint, filling path params and required/example query params. */
export function buildExampleUrl(endpoint: OpenAPIEndpoint, baseUrl = ""): string {
  let path = endpoint.path;
  for (const param of endpoint.pathParameters) {
    path = path.split(`{${param.name}}`).join(encodeURIComponent(paramValue(param.example)));
  }
  const query = endpoint.queryParameters
    .map((param) => `${encodeURIComponent(param.name)}=${encodeURIComponent(paramValue(param.example))}`)
    .join("&");
  return `${baseUrl}${path}${query ? `?${query}` : ""}`;
}

function shellQuote(value: string): string {
  return `'${value.replace(/'/g, "'\\''")}'`;
}

function describeParam(param: ParsedParameter): string {
  const parts = [`${param.name}=${paramValue(param.example)}`];
  const notes = [schemaType(param.schema), param.required ? "required" : "optional"].filter(Boolean);
  parts.push(`(${notes.join(", ")})`);
  if (param.description) parts.push(`- ${param.description}`);
  return `  - ${parts.join(" ")}`;
}

/** Generate a human-readable prompt plus a ready-to-run curl command for one endpoint. */
export function generateSamplePrompt(endpoint: OpenAPIEndpoint, baseUrl = ""): SamplePrompt {
  const method = endpoint.method.toUpperCase();
  const url = buildExampleUrl(endpoint, baseUrl);
  const title = endpoint.summary || endpoint.operationId || `${method} ${endpoint.path}`;
  const lines = [`Call ${method} ${endpoint.path}${endpoint.summary ? ` to ${lowerFirst(endpoint.summary)}` : ""}.`];
  if (endpoint.description && endpoint.description !== endpoint.summary) lines.push(endpoint.description);
  if (endpoint.deprecated) lines.push("Note: this endpoint is deprecated.");

  const sections: [string, ParsedParameter[]][] = [
    ["Path parameters", endpoint.pathParameters],
    ["Query parameters", endpoint.queryParameters],
    ["Headers", endpoint.headerParameters],
  ];
  for (const [label, params] of sections) {
    if (!params.length) continue;
    lines.push("", `${label}:`, ...params.map(describeParam));
  }

  const body = endpoint.requestBody;
  if (body) {
    lines.push(
      "",
      `Request body (${body.contentType}${body.required ? ", required" : ""}):`,
      JSON.stringify(body.example, null, 2)
    );
  }

  const success = endpoint.responses.find((r) => /^2/.test(r.status)) || endpoint.responses[0];
  if (success) {
    lines.push("", `Expected response: ${success.status}${success.description ? ` ${success.description}` : ""}`);
    if (success.example !== undefined) lines.push(JSON.stringify(success.example, null, 2));
  }

  const curl = [`curl -X ${method} ${shellQuote(url)}`];
  for (const header of endpoint.headerParameters) {
    curl.push(`-H ${shellQuote(`${header.name}: ${paramValue(header.example)}`)}`);
  }
  if (body) {
    curl.push(`-H ${shellQuote(`Content-Type: ${body.contentType}`)}`);
    const data = typeof body.example === "string" ? body.example : JSON.stringify(body.example);
    curl.push(`-d ${shellQuote(data)}`);
  }
  const curlCommand = curl.join(" \\\n  ");
  lines.push("", "Example:", curlCommand);

  return {
    endpoint,
    title,
    prompt: lines.join("\n"),
    url,
    body: body?.example,
    curl: curlCommand,
  };
}

function lowerFirst(text: string): string {
  const trimmed = text.trim().replace(/\.$/, "");
  return /^[A-Z][a-z]/.test(trimmed) ? trimmed[0].toLowerCase() + trimmed.slice(1) : trimmed;
}

/** Parse an OpenAPI document and generate one sample prompt per endpoint. */
export function generateSamplePrompts(input: string | object | ParsedOpenAPISpec, baseUrl?: string): SamplePrompt[] {
  const spec =
    isObject(input) && Array.isArray(input.endpoints) ? (input as ParsedOpenAPISpec) : parseOpenAPISpec(input);
  return spec.endpoints.map((endpoint) => generateSamplePrompt(endpoint, baseUrl ?? spec.baseUrl));
}
