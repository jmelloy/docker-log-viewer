<template>
  <div class="prompt-viewer">
    <div v-if="!prompt" class="prompt-empty" data-testid="prompt-empty">
      Select an endpoint to see its sample prompt.
    </div>

    <template v-else>
      <div class="prompt-header">
        <div class="prompt-title">
          <span class="prompt-method" :class="`method-${prompt.endpoint.method}`">{{
            prompt.endpoint.method.toUpperCase()
          }}</span>
          <h3 data-testid="prompt-title">{{ prompt.title }}</h3>
          <span v-if="prompt.endpoint.deprecated" class="prompt-deprecated">deprecated</span>
        </div>
        <code class="prompt-url" data-testid="prompt-url">{{ prompt.url }}</code>
      </div>

      <div class="prompt-tabs" role="tablist">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          role="tab"
          class="prompt-tab"
          :data-testid="`prompt-tab-${tab.id}`"
          :class="{ active: activeTab === tab.id }"
          :aria-selected="activeTab === tab.id"
          @click="activeTab = tab.id"
        >
          {{ tab.label }}
        </button>
        <button type="button" class="btn-copy prompt-copy" data-testid="copy-button" @click="copy">
          {{ copyLabel }}
        </button>
      </div>

      <div class="prompt-body" data-testid="prompt-body">
        <template v-if="activeTab === 'prompt'">
          <template v-for="(segment, idx) in segments" :key="idx">
            <pre
              v-if="segment.kind === 'json' || segment.kind === 'bash'"
              class="prompt-code"
              :class="`prompt-code-${segment.kind}`"
              :data-testid="`segment-${segment.kind}`"
            ><code class="hljs" v-html="highlight(segment.content, segment.kind)"></code></pre>
            <div v-else-if="segment.kind === 'heading'" class="prompt-heading" data-testid="segment-heading">
              {{ segment.content }}
            </div>
            <pre v-else-if="segment.content.trim()" class="prompt-text" data-testid="segment-text">{{
              segment.content.trim()
            }}</pre>
          </template>
        </template>
        <pre v-else class="prompt-code" :data-testid="`code-${activeTab}`"><code
          class="hljs"
          v-html="highlight(activeContent, activeTab === 'curl' ? 'bash' : 'json')"
        ></code></pre>
      </div>
    </template>
  </div>
</template>

<script lang="ts">
import { defineComponent, type PropType } from "vue";
import hljs from "highlight.js/lib/core";
import json from "highlight.js/lib/languages/json";
import bash from "highlight.js/lib/languages/bash";
import type { SamplePrompt } from "@/utils/openapi";
import { segmentPrompt, type PromptSegment } from "@/utils/openapi-ui";

if (!hljs.getLanguage("json")) hljs.registerLanguage("json", json);
if (!hljs.getLanguage("bash")) hljs.registerLanguage("bash", bash);

type TabId = "prompt" | "curl" | "body" | "response";

function escapeHtml(text: string): string {
  return text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

export default defineComponent({
  name: "PromptViewer",
  props: {
    prompt: { type: Object as PropType<SamplePrompt | null>, default: null },
  },
  emits: ["copied"],
  data() {
    return {
      activeTab: "prompt" as TabId,
      copyState: "idle" as "idle" | "copied" | "failed",
      copyTimer: null as ReturnType<typeof setTimeout> | null,
    };
  },
  computed: {
    segments(): PromptSegment[] {
      return this.prompt ? segmentPrompt(this.prompt.prompt) : [];
    },
    responseExample(): unknown {
      const responses = this.prompt?.endpoint.responses || [];
      const success = responses.find((r) => /^2/.test(r.status) && r.example !== undefined);
      return success?.example ?? responses.find((r) => r.example !== undefined)?.example;
    },
    tabs(): { id: TabId; label: string }[] {
      const tabs: { id: TabId; label: string }[] = [
        { id: "prompt", label: "Prompt" },
        { id: "curl", label: "cURL" },
      ];
      if (this.prompt?.endpoint.requestBody) tabs.push({ id: "body", label: "Request body" });
      if (this.responseExample !== undefined) tabs.push({ id: "response", label: "Response" });
      return tabs;
    },
    activeContent(): string {
      if (!this.prompt) return "";
      switch (this.activeTab) {
        case "curl":
          return this.prompt.curl;
        case "body":
          return JSON.stringify(this.prompt.body, null, 2) ?? "";
        case "response":
          return JSON.stringify(this.responseExample, null, 2) ?? "";
        default:
          return this.prompt.prompt;
      }
    },
    copyLabel(): string {
      if (this.copyState === "copied") return "✓ Copied";
      if (this.copyState === "failed") return "Copy failed";
      return "📋 Copy";
    },
  },
  watch: {
    prompt() {
      // Keep the current tab if the new endpoint still has it.
      if (!this.tabs.some((t) => t.id === this.activeTab)) this.activeTab = "prompt";
      this.setCopyState("idle");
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
        return escapeHtml(code);
      }
    },
    setCopyState(state: "idle" | "copied" | "failed") {
      this.copyState = state;
      if (this.copyTimer) clearTimeout(this.copyTimer);
      this.copyTimer = state === "idle" ? null : setTimeout(() => (this.copyState = "idle"), 2000);
    },
    async copy() {
      const text = this.activeContent;
      try {
        await navigator.clipboard.writeText(text);
        this.setCopyState("copied");
        this.$emit("copied", { tab: this.activeTab, text });
      } catch (err) {
        console.error("Failed to copy:", err);
        this.setCopyState("failed");
      }
    },
  },
});
</script>

<style scoped>
.prompt-viewer {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
  min-height: 0;
}

.prompt-empty {
  color: var(--text-secondary);
  padding: var(--spacing-xl);
  text-align: center;
  border: 1px dashed var(--border-primary);
  border-radius: var(--radius-md);
}

.prompt-title {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
}

.prompt-title h3 {
  margin: 0;
  font-size: 1.05rem;
  color: var(--text-primary);
}

.prompt-method {
  font-size: 0.7rem;
  font-weight: 700;
  padding: 0.15rem 0.4rem;
  border-radius: var(--radius-sm);
  background: var(--bg-tertiary);
}

.method-get {
  color: var(--color-blue);
}
.method-post {
  color: var(--color-green-light);
}
.method-put,
.method-patch {
  color: var(--color-orange-light);
}
.method-delete {
  color: var(--color-red-light);
}

.prompt-deprecated {
  font-size: 0.7rem;
  color: var(--color-yellow);
  border: 1px solid var(--color-yellow-dark);
  border-radius: var(--radius-sm);
  padding: 0 0.3rem;
}

.prompt-url {
  display: block;
  margin-top: 0.25rem;
  color: var(--text-secondary);
  font-size: 0.8rem;
  word-break: break-all;
}

.prompt-tabs {
  display: flex;
  align-items: center;
  gap: 0.25rem;
  border-bottom: 1px solid var(--border-primary);
}

.prompt-tab {
  background: none;
  border: none;
  border-bottom: 2px solid transparent;
  color: var(--text-secondary);
  font-family: inherit;
  font-size: 0.8rem;
  padding: 0.4rem 0.75rem;
  cursor: pointer;
}

.prompt-tab:hover {
  color: var(--text-primary);
}

.prompt-tab.active {
  color: var(--text-primary);
  border-bottom-color: var(--color-orange);
}

.prompt-copy {
  margin-left: auto;
  margin-bottom: 0.25rem;
}

.prompt-body {
  background: var(--bg-primary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-md);
  padding: var(--spacing-md);
  overflow: auto;
  font-family: var(--font-mono-alt);
  font-size: 0.8rem;
  line-height: 1.5;
}

.prompt-text,
.prompt-code {
  margin: 0;
  flex-shrink: 0;
  white-space: pre-wrap;
  word-break: break-word;
  font-family: inherit;
}

.prompt-code {
  background: var(--bg-secondary);
  border-radius: var(--radius-md);
  padding: var(--spacing-sm);
  margin: 0.25rem 0;
}

.prompt-heading {
  color: var(--color-purple);
  font-weight: 600;
  margin-top: 0.75rem;
}

.prompt-heading:first-child {
  margin-top: 0;
}

.prompt-text + .prompt-text {
  margin-top: 0.5rem;
}
</style>
