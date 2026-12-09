<template>
  <div class="prompt-viewer">
    <div v-if="!prompt" class="prompt-empty" data-testid="prompt-empty">Select an endpoint to see its examples.</div>
    <template v-else>
      <div v-if="showHeader" class="prompt-header">
        <h3 data-testid="prompt-title">{{ prompt.endpoint.method.toUpperCase() }} {{ prompt.title }}</h3>
        <code data-testid="prompt-url">{{ prompt.url }}</code>
        <span v-if="prompt.endpoint.deprecated">Deprecated</span>
      </div>

      <section v-if="responseExample !== undefined">
        <div class="example-header">
          <h3>Response example</h3>
          <button type="button" class="btn-copy" data-testid="copy-response" @click="copy('response')">
            {{ copyLabel("response") }}
          </button>
        </div>
        <pre
          class="prompt-code"
          data-testid="code-response"
        ><code class="hljs" v-html="highlight(responseContent, 'json')"></code></pre>
      </section>

      <section>
        <div class="example-header">
          <h3>cURL</h3>
          <button type="button" class="btn-copy" data-testid="copy-curl" @click="copy('curl')">
            {{ copyLabel("curl") }}
          </button>
        </div>
        <pre
          class="prompt-code"
          data-testid="code-curl"
        ><code class="hljs" v-html="highlight(prompt.curl, 'bash')"></code></pre>
      </section>
    </template>
  </div>
</template>

<script lang="ts">
import { defineComponent, type PropType } from "vue";
import hljs from "highlight.js/lib/core";
import json from "highlight.js/lib/languages/json";
import bash from "highlight.js/lib/languages/bash";
import type { SamplePrompt } from "@/utils/openapi";

if (!hljs.getLanguage("json")) hljs.registerLanguage("json", json);
if (!hljs.getLanguage("bash")) hljs.registerLanguage("bash", bash);

type ExampleKind = "response" | "curl";

export default defineComponent({
  name: "PromptViewer",
  props: {
    prompt: { type: Object as PropType<SamplePrompt | null>, default: null },
    showHeader: { type: Boolean, default: true },
  },
  emits: ["copied"],
  data() {
    return {
      copyTarget: null as ExampleKind | null,
      copyState: "idle" as "idle" | "copied" | "failed",
      copyTimer: null as ReturnType<typeof setTimeout> | null,
    };
  },
  computed: {
    responseExample(): unknown {
      const responses = this.prompt?.endpoint.responses || [];
      const success = responses.find((r) => /^2/.test(r.status) && r.example !== undefined);
      return success?.example ?? responses.find((r) => r.example !== undefined)?.example;
    },
    responseContent(): string {
      return JSON.stringify(this.responseExample, null, 2) ?? "";
    },
  },
  watch: {
    prompt() {
      this.resetCopyState();
    },
  },
  beforeUnmount() {
    if (this.copyTimer) clearTimeout(this.copyTimer);
  },
  methods: {
    highlight(code: string, language: "json" | "bash"): string {
      try {
        return hljs.highlight(code, { language, ignoreIllegals: true }).value;
      } catch {
        return code.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
      }
    },
    resetCopyState() {
      if (this.copyTimer) clearTimeout(this.copyTimer);
      this.copyTimer = null;
      this.copyTarget = null;
      this.copyState = "idle";
    },
    copyLabel(target: ExampleKind): string {
      if (this.copyTarget === target) {
        if (this.copyState === "copied") return "✓ Copied";
        if (this.copyState === "failed") return "Copy failed";
      }
      return target === "curl" ? "Copy cURL" : "Copy response";
    },
    async copy(target: ExampleKind) {
      const text = target === "curl" ? this.prompt?.curl || "" : this.responseContent;
      this.resetCopyState();
      this.copyTarget = target;
      try {
        await navigator.clipboard.writeText(text);
        this.copyState = "copied";
        this.$emit("copied", { tab: target, text });
      } catch (err) {
        console.error("Failed to copy:", err);
        this.copyState = "failed";
      }
      this.copyTimer = setTimeout(() => this.resetCopyState(), 2000);
    },
  },
});
</script>

<style scoped>
.prompt-viewer {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-md);
  min-height: 0;
}

.prompt-empty {
  color: var(--text-secondary);
  padding: var(--spacing-xl);
  text-align: center;
}

.prompt-header h3 {
  margin: 0 0 var(--spacing-sm);
  color: var(--text-primary);
  font-size: 1rem;
}

.prompt-header code {
  color: var(--text-secondary);
  word-break: break-all;
}

.example-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.example-header h3 {
  margin: 0;
  font-size: 0.85rem;
  color: var(--text-secondary);
}

.prompt-code {
  background: var(--bg-secondary);
  border-radius: var(--radius-md);
  padding: var(--spacing-sm);
  margin: var(--spacing-sm) 0 0;
  white-space: pre-wrap;
  word-break: break-word;
  font-family: var(--font-mono-alt);
  font-size: 0.8rem;
  line-height: 1.5;
}
</style>
