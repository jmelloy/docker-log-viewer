<template>
  <div class="app-container openapi-page">
    <app-header activePage="openapi"></app-header>

    <div class="openapi-layout">
      <aside class="openapi-sidebar">
        <section class="openapi-panel">
          <div class="openapi-panel-header">
            <h2>OpenAPI spec</h2>
            <button
              v-if="spec"
              type="button"
              class="btn-link"
              data-testid="toggle-spec-input"
              @click="showInput = !showInput"
            >
              {{ showInput ? "Hide" : "Edit" }}
            </button>
          </div>
          <OpenAPISpecInput v-show="showInput || !spec" v-model="specText" :error="parseError" @parse="parse" />
        </section>

        <section v-if="spec" class="openapi-panel openapi-endpoints">
          <div class="openapi-panel-header">
            <h2>Endpoints</h2>
          </div>
          <EndpointNavigator :endpoints="spec.endpoints" :selectedKey="selectedKey" @select="selectEndpoint" />
        </section>
      </aside>

      <main class="openapi-main">
        <div v-if="!spec" class="empty-state" data-testid="openapi-empty">
          <h2>Generate sample prompts from an OpenAPI spec</h2>
          <p>
            Upload or paste an OpenAPI 3.x / Swagger 2.0 JSON document to browse its endpoints and copy ready-made
            prompts.
          </p>
        </div>

        <template v-else>
          <div class="spec-summary" data-testid="spec-summary">
            <div>
              <h2>{{ spec.title || "Untitled API" }}</h2>
              <span class="spec-meta">
                <span v-if="spec.version">v{{ spec.version }}</span>
                <span>{{ isSwagger ? "Swagger" : "OpenAPI" }} {{ spec.specVersion }}</span>
                <span>{{ spec.endpoints.length }} endpoints</span>
              </span>
            </div>
            <div class="spec-actions">
              <label class="base-url-field">
                <span>Base URL</span>
                <input
                  v-model="baseUrlOverride"
                  type="text"
                  data-testid="base-url"
                  :placeholder="spec.baseUrl || 'https://api.example.com'"
                  spellcheck="false"
                />
              </label>
              <button type="button" class="btn-secondary" data-testid="copy-all" @click="copyAll">
                {{ copiedAll ? "✓ Copied" : "Copy all prompts" }}
              </button>
            </div>
          </div>

          <PromptViewer :prompt="selectedPrompt" />

          <section v-if="selectedPrompt" class="openapi-panel tester-panel">
            <button
              type="button"
              class="openapi-panel-header tester-toggle"
              data-testid="toggle-tester"
              :aria-expanded="showTester"
              @click="showTester = !showTester"
            >
              <h2>{{ showTester ? "▾" : "▸" }} Try it</h2>
            </button>
            <ApiTester v-if="showTester" :prompt="selectedPrompt" />
          </section>
        </template>
      </main>
    </div>
  </div>
</template>

<script lang="ts">
import { defineComponent } from "vue";
import OpenAPISpecInput from "@/components/openapi/OpenAPISpecInput.vue";
import EndpointNavigator from "@/components/openapi/EndpointNavigator.vue";
import PromptViewer from "@/components/openapi/PromptViewer.vue";
import ApiTester from "@/components/openapi/ApiTester.vue";
import {
  generateSamplePrompts,
  parseOpenAPISpec,
  type OpenAPIEndpoint,
  type ParsedOpenAPISpec,
  type SamplePrompt,
} from "@/utils/openapi";
import { endpointKey } from "@/utils/openapi-ui";
import { Storage } from "@/utils/api";

const SPEC_STORAGE_KEY = "openapi.specText";
const BASE_URL_STORAGE_KEY = "openapi.baseUrl";

export default defineComponent({
  name: "OpenAPIView",
  components: { OpenAPISpecInput, EndpointNavigator, PromptViewer, ApiTester },
  data() {
    return {
      specText: "",
      spec: null as ParsedOpenAPISpec | null,
      parseError: "",
      selectedKey: "",
      baseUrlOverride: "",
      showInput: true,
      showTester: false,
      copiedAll: false,
    };
  },
  computed: {
    isSwagger(): boolean {
      return /^2\./.test(this.spec?.specVersion || "");
    },
    effectiveBaseUrl(): string {
      return this.baseUrlOverride.trim().replace(/\/$/, "") || this.spec?.baseUrl || "";
    },
    prompts(): SamplePrompt[] {
      return this.spec ? generateSamplePrompts(this.spec, this.effectiveBaseUrl) : [];
    },
    selectedPrompt(): SamplePrompt | null {
      return this.prompts.find((p) => endpointKey(p.endpoint) === this.selectedKey) || null;
    },
  },
  watch: {
    baseUrlOverride(value: string) {
      Storage.set(BASE_URL_STORAGE_KEY, value);
    },
  },
  mounted() {
    this.baseUrlOverride = Storage.get<string>(BASE_URL_STORAGE_KEY, "") || "";
    const saved = Storage.get<string>(SPEC_STORAGE_KEY, "");
    if (saved) {
      this.specText = saved;
      this.parse(saved);
    }
  },
  methods: {
    parse(text: string) {
      try {
        const spec = parseOpenAPISpec(text);
        this.spec = spec;
        this.parseError = "";
        this.showInput = false;
        Storage.set(SPEC_STORAGE_KEY, text);
        // Keep the selection if the endpoint still exists, otherwise select the first one.
        if (!spec.endpoints.some((e) => endpointKey(e) === this.selectedKey)) {
          this.selectedKey = spec.endpoints[0] ? endpointKey(spec.endpoints[0]) : "";
        }
      } catch (err) {
        this.parseError = (err as Error).message;
        this.showInput = true;
      }
    },
    selectEndpoint(endpoint: OpenAPIEndpoint) {
      this.selectedKey = endpointKey(endpoint);
    },
    async copyAll() {
      const text = this.prompts.map((p) => `## ${p.title}\n\n${p.prompt}`).join("\n\n---\n\n");
      try {
        await navigator.clipboard.writeText(text);
        this.copiedAll = true;
        setTimeout(() => (this.copiedAll = false), 2000);
      } catch (err) {
        console.error("Failed to copy:", err);
      }
    },
  },
});
</script>

<style scoped>
.openapi-layout {
  display: flex;
  flex: 1;
  min-height: 0;
}

.openapi-sidebar {
  width: 380px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  gap: var(--spacing-md);
  padding: var(--spacing-md);
  background: var(--bg-secondary);
  border-right: 1px solid var(--border-primary);
  overflow-y: auto;
}

.openapi-main {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--spacing-md);
  padding: var(--spacing-lg);
  overflow-y: auto;
}

.openapi-main > * {
  flex-shrink: 0;
}

.openapi-panel {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
}

.openapi-panel-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.openapi-panel-header h2 {
  margin: 0;
  font-size: 0.85rem;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  color: var(--text-secondary);
}

.btn-link {
  background: none;
  border: none;
  color: var(--color-blue);
  cursor: pointer;
  font-family: inherit;
  font-size: 0.8rem;
}

.spec-summary {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: flex-end;
  gap: var(--spacing-md);
  padding-bottom: var(--spacing-md);
  border-bottom: 1px solid var(--border-primary);
}

.spec-summary h2 {
  margin: 0 0 0.25rem;
  color: var(--text-primary);
}

.spec-meta {
  display: flex;
  gap: var(--spacing-md);
  color: var(--text-secondary);
  font-size: 0.8rem;
}

.spec-actions {
  display: flex;
  align-items: flex-end;
  gap: var(--spacing-sm);
}

.base-url-field {
  display: flex;
  flex-direction: column;
  gap: 0.25rem;
  font-size: 0.75rem;
  color: var(--text-secondary);
}

.base-url-field input {
  width: 320px;
  max-width: 100%;
  padding: 0.45rem 0.5rem;
  background: var(--bg-primary);
  color: var(--text-primary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-md);
  font-family: var(--font-mono-alt);
  font-size: 0.8rem;
}

.tester-panel {
  border-top: 1px solid var(--border-primary);
  padding-top: var(--spacing-md);
}

.tester-toggle {
  background: none;
  border: none;
  padding: 0;
  cursor: pointer;
  font-family: inherit;
}
</style>
