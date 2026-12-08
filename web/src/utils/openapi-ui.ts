/**
 * UI helpers for the OpenAPI sample prompt page: endpoint grouping/filtering
 * and splitting a generated prompt into highlightable segments.
 */
import type { HttpMethod, OpenAPIEndpoint } from "./openapi.ts";

export const UNTAGGED = "Untagged";

/** Stable identifier for an endpoint (method + path is unique within a spec). */
export function endpointKey(endpoint: Pick<OpenAPIEndpoint, "method" | "path">): string {
  return `${endpoint.method.toUpperCase()} ${endpoint.path}`;
}

export interface EndpointGroup {
  tag: string;
  endpoints: OpenAPIEndpoint[];
}

/**
 * Group endpoints by their first tag, preserving the order in which tags first
 * appear in the spec. Endpoints without tags go into a trailing "Untagged" group.
 */
export function groupEndpointsByTag(endpoints: OpenAPIEndpoint[]): EndpointGroup[] {
  const groups = new Map<string, OpenAPIEndpoint[]>();
  const untagged: OpenAPIEndpoint[] = [];
  for (const endpoint of endpoints) {
    const tag = endpoint.tags[0];
    if (!tag) {
      untagged.push(endpoint);
      continue;
    }
    if (!groups.has(tag)) groups.set(tag, []);
    groups.get(tag).push(endpoint);
  }
  const result = [...groups.entries()].map(([tag, list]) => ({ tag, endpoints: list }));
  if (untagged.length) result.push({ tag: UNTAGGED, endpoints: untagged });
  return result;
}

/** Case-insensitive match against method, path, summary, operationId and tags. */
export function filterEndpoints(
  endpoints: OpenAPIEndpoint[],
  query: string,
  method: HttpMethod | "" = ""
): OpenAPIEndpoint[] {
  const needle = query.trim().toLowerCase();
  return endpoints.filter((endpoint) => {
    if (method && endpoint.method !== method) return false;
    if (!needle) return true;
    const haystack = [endpoint.method, endpoint.path, endpoint.summary, endpoint.operationId, ...endpoint.tags]
      .filter(Boolean)
      .join(" ")
      .toLowerCase();
    return haystack.includes(needle);
  });
}

export type PromptSegmentKind = "text" | "heading" | "json" | "bash";

export interface PromptSegment {
  kind: PromptSegmentKind;
  content: string;
}

function isJson(text: string): boolean {
  try {
    JSON.parse(text);
    return true;
  } catch {
    return false;
  }
}

/**
 * Split a prompt produced by `generateSamplePrompt` into segments so the
 * viewer can highlight JSON blocks and the curl command separately from prose.
 */
export function segmentPrompt(prompt: string): PromptSegment[] {
  const lines = prompt.split("\n");
  const segments: PromptSegment[] = [];
  const push = (kind: PromptSegmentKind, content: string) => {
    const last = segments[segments.length - 1];
    if (kind === "text" && last?.kind === "text") last.content += `\n${content}`;
    else segments.push({ kind, content });
  };

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];

    if (/^curl\s/.test(line)) {
      const block = [line];
      while (/\\\s*$/.test(block[block.length - 1]) && i + 1 < lines.length) block.push(lines[++i]);
      push("bash", block.join("\n"));
      continue;
    }

    if (/^[[{"]|^-?\d|^(true|false|null)$/.test(line.trim()) && !/^\s/.test(line)) {
      // Grow the block until it parses as JSON (pretty-printed examples span many lines).
      let end = -1;
      for (let j = i; j < lines.length; j++) {
        if (isJson(lines.slice(i, j + 1).join("\n"))) {
          end = j;
          break;
        }
      }
      if (end >= 0) {
        push("json", lines.slice(i, end + 1).join("\n"));
        i = end;
        continue;
      }
    }

    if (/^[A-Z][^:]*(\([^)]*\))?:\s*$/.test(line) || /^(Expected response|Request body)\b/.test(line)) {
      push("heading", line);
      continue;
    }

    push("text", line);
  }
  return segments;
}

/** Parse "Name: value" lines into a header map, ignoring blanks and malformed lines. */
export function parseHeaderLines(text: string): Record<string, string> {
  const headers: Record<string, string> = {};
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    const idx = line.indexOf(":");
    if (!line || idx <= 0) continue;
    headers[line.slice(0, idx).trim()] = line.slice(idx + 1).trim();
  }
  return headers;
}
