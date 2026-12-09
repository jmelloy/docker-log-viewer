import type { ExecutedRequest } from "@/types";

export async function sendOpenAPIRequest(
  url: string,
  init: RequestInit,
  useRequestManager: boolean,
  serverId: number | null
): Promise<Pick<Response, "status" | "statusText" | "headers" | "text">> {
  const target = new URL(url);
  if (!["http:", "https:"].includes(target.protocol)) throw new Error("Use an HTTP or HTTPS URL.");
  if (!useRequestManager) return fetch(url, init);
  if (!serverId) throw new Error("Select a server for the request manager.");

  const headers: Record<string, string> = {};
  new Headers(init.headers).forEach((value, name) => (headers[name] = value));
  const res = await fetch("/api/requests", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    signal: init.signal,
    body: JSON.stringify({
      serverId,
      urlOverride: url,
      method: init.method || "GET",
      headers,
      requestData: init.body || "",
      sync: true,
    }),
  });
  if (!res.ok) throw new Error((await res.text()) || `Request manager returned HTTP ${res.status}`);
  const { execution } = (await res.json()) as { execution: ExecutedRequest };
  if (execution.error) throw new Error(execution.error);
  const responseHeaders = new Headers();
  const storedHeaders: Record<string, string | string[]> = JSON.parse(execution.responseHeaders || "{}");
  for (const [name, values] of Object.entries(storedHeaders)) {
    for (const value of Array.isArray(values) ? values : [values]) responseHeaders.append(name, value);
  }
  return {
    status: execution.statusCode,
    statusText: "",
    headers: responseHeaders,
    text: async () => execution.responseBody || "",
  };
}
