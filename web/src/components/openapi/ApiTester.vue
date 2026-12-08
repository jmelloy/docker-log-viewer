<template>
  <div class="api-tester">
    <div v-if="!prompt" class="tester-empty">Select an endpoint to test it.</div>
    <form v-else class="tester-form" @submit.prevent="send">
      <div class="tester-request-line">
        <span class="tester-method" data-testid="tester-method">{{ method }}</span>
        <input v-model="url" type="text" class="tester-url" data-testid="tester-url" spellcheck="false" />
        <button type="submit" class="btn-primary" data-testid="tester-send" :disabled="loading || !url">
          {{ loading ? "Sending…" : "Send" }}
        </button>
        <button v-if="loading" type="button" class="btn-secondary" data-testid="tester-cancel" @click="cancel">
          Cancel
        </button>
      </div>

      <div class="tester-fields">
        <label class="tester-field">
          <span>Headers <small>(one "Name: value" per line)</small></span>
          <textarea v-model="headersText" rows="3" data-testid="tester-headers" spellcheck="false"></textarea>
        </label>
        <label v-if="hasBody" class="tester-field">
          <span>Body</span>
          <textarea v-model="bodyText" rows="6" data-testid="tester-body" spellcheck="false"></textarea>
        </label>
      </div>

      <p class="tester-hint">
        Requests are sent directly from your browser, so the target API must allow CORS from this origin.
      </p>
    </form>

    <div v-if="error" class="tester-error" data-testid="tester-error">{{ error }}</div>

    <div v-if="response" class="tester-response" data-testid="tester-response">
      <div class="tester-response-meta">
        <span class="tester-status" :class="statusClass" data-testid="tester-status">
          {{ response.status }} {{ response.statusText }}
        </span>
        <span class="tester-duration">{{ response.durationMs }} ms</span>
        <span v-if="response.contentType" class="tester-content-type">{{ response.contentType }}</span>
      </div>
      <pre
        class="tester-response-body"
        data-testid="tester-response-body"
      ><code class="hljs" v-html="highlightedBody"></code></pre>
    </div>
  </div>
</template>

<script lang="ts">
import { defineComponent, type PropType } from "vue";
import hljs from "highlight.js/lib/core";
import json from "highlight.js/lib/languages/json";
import type { SamplePrompt } from "@/utils/openapi";
import { parseHeaderLines } from "@/utils/openapi-ui";

if (!hljs.getLanguage("json")) hljs.registerLanguage("json", json);

interface TesterResponse {
  status: number;
  statusText: string;
  contentType: string;
  durationMs: number;
  body: string;
  isJson: boolean;
}

function escapeHtml(text: string): string {
  return text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

export default defineComponent({
  name: "ApiTester",
  props: {
    prompt: { type: Object as PropType<SamplePrompt | null>, default: null },
  },
  emits: ["response"],
  data() {
    return {
      url: "",
      headersText: "",
      bodyText: "",
      loading: false,
      error: "",
      response: null as TesterResponse | null,
      controller: null as AbortController | null,
    };
  },
  computed: {
    method(): string {
      return this.prompt ? this.prompt.endpoint.method.toUpperCase() : "";
    },
    hasBody(): boolean {
      return !!this.prompt?.endpoint.requestBody;
    },
    statusClass(): string {
      const status = this.response?.status ?? 0;
      if (status >= 200 && status < 300) return "status-ok";
      if (status >= 400) return "status-error";
      return "status-other";
    },
    highlightedBody(): string {
      if (!this.response) return "";
      if (this.response.isJson) {
        return hljs.highlight(this.response.body, { language: "json", ignoreIllegals: true }).value;
      }
      return escapeHtml(this.response.body);
    },
  },
  watch: {
    prompt: {
      immediate: true,
      handler() {
        this.reset();
      },
    },
  },
  beforeUnmount() {
    this.controller?.abort();
  },
  methods: {
    reset() {
      this.controller?.abort();
      this.loading = false;
      this.error = "";
      this.response = null;
      const prompt = this.prompt;
      if (!prompt) return;
      this.url = prompt.url;
      const headers = prompt.endpoint.headerParameters.map((h) => `${h.name}: ${h.example ?? ""}`);
      const body = prompt.endpoint.requestBody;
      if (body) headers.push(`Content-Type: ${body.contentType}`);
      this.headersText = headers.join("\n");
      this.bodyText =
        body === null ? "" : typeof prompt.body === "string" ? prompt.body : JSON.stringify(prompt.body, null, 2);
    },
    cancel() {
      this.controller?.abort();
    },
    async send() {
      if (!this.prompt || !this.url) return;
      this.error = "";
      this.response = null;
      this.loading = true;
      const controller = new AbortController();
      this.controller = controller;
      const started = performance.now();
      try {
        const init: RequestInit = {
          method: this.method,
          headers: parseHeaderLines(this.headersText),
          signal: controller.signal,
        };
        if (this.hasBody && this.method !== "GET" && this.method !== "HEAD") init.body = this.bodyText;
        const res = await fetch(this.url, init);
        const text = await res.text();
        const contentType = res.headers.get("content-type") || "";
        let body = text;
        let isJson = false;
        if (text && (/json/i.test(contentType) || /^\s*[[{]/.test(text))) {
          try {
            body = JSON.stringify(JSON.parse(text), null, 2);
            isJson = true;
          } catch {
            // Not valid JSON; show as plain text.
          }
        }
        this.response = {
          status: res.status,
          statusText: res.statusText,
          contentType,
          durationMs: Math.round(performance.now() - started),
          body: body || "(empty response)",
          isJson,
        };
        this.$emit("response", this.response);
      } catch (err) {
        const e = err as Error;
        this.error =
          e.name === "AbortError"
            ? "Request cancelled."
            : `Request failed: ${e.message}. If the API is on another origin, check that it allows CORS.`;
      } finally {
        if (this.controller === controller) {
          this.loading = false;
          this.controller = null;
        }
      }
    },
  },
});
</script>

<style scoped>
.api-tester {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
}

.tester-empty {
  color: var(--text-secondary);
  font-size: 0.85rem;
}

.tester-form {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
}

.tester-request-line {
  display: flex;
  gap: var(--spacing-sm);
  align-items: center;
}

.tester-method {
  font-weight: 700;
  font-size: 0.8rem;
  color: var(--color-blue);
  min-width: 3.5rem;
}

.tester-url,
.tester-field textarea {
  background: var(--bg-primary);
  color: var(--text-primary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-md);
  font-family: var(--font-mono-alt);
  font-size: 0.8rem;
  padding: 0.4rem 0.5rem;
}

.tester-url {
  flex: 1;
  min-width: 0;
}

.tester-fields {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
}

.tester-field {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  font-size: 0.8rem;
  color: var(--text-secondary);
}

.tester-field small {
  color: var(--text-muted);
}

.tester-field textarea {
  resize: vertical;
}

.tester-hint {
  margin: 0;
  color: var(--text-muted);
  font-size: 0.75rem;
}

.tester-error {
  color: var(--color-red-light);
  background: var(--color-red-darkest);
  border: 1px solid var(--color-red-darker);
  border-radius: var(--radius-md);
  padding: var(--spacing-sm);
  font-size: 0.8rem;
}

.tester-response-meta {
  display: flex;
  gap: var(--spacing-md);
  align-items: center;
  font-size: 0.8rem;
  color: var(--text-secondary);
  margin-bottom: 0.25rem;
}

.tester-status {
  font-weight: 700;
}
.status-ok {
  color: var(--color-green-light);
}
.status-error {
  color: var(--color-red-light);
}
.status-other {
  color: var(--color-yellow);
}

.tester-response-body {
  margin: 0;
  max-height: 400px;
  overflow: auto;
  background: var(--bg-primary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-md);
  padding: var(--spacing-sm);
  font-family: var(--font-mono-alt);
  font-size: 0.8rem;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
