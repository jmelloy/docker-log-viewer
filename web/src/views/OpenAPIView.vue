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
          <label>
            <input v-model="useRequestManager" type="checkbox" data-testid="use-request-manager" />
            Use request manager
          </label>
          <label>
            Server
            <select v-model="serverId" data-testid="openapi-server">
              <option :value="null">Select a server</option>
              <option v-for="server in servers" :key="server.id" :value="server.id">
                {{ server.name }} ({{ server.url }})
              </option>
            </select>
          </label>
          <p v-if="useRequestManager">
            Requests are saved and use the selected server’s headers and credentials. Check the target URL before
            sending.
          </p>
          <p v-if="serverError" role="alert">{{ serverError }}</p>
          <OpenAPISpecInput
            v-show="showInput || !spec"
            v-model="specText"
            :error="parseError"
            :use-request-manager="useRequestManager"
            :server-id="serverId"
            @parse="parse"
          />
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
            Load a URL, upload or paste an OpenAPI 3.x / Swagger 2.0 JSON document to browse its endpoints and copy
            ready-made prompts.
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
              <span data-testid="base-url">Base URL: {{ effectiveBaseUrl }}</span>
              <button type="button" class="btn-secondary" data-testid="copy-all" @click="copyAll">
                {{ copiedAll ? "✓ Copied" : "Copy all prompts" }}
              </button>
            </div>
          </div>

          <section v-if="selectedPrompt" class="openapi-panel">
            <ApiTester
              :prompt="selectedPrompt"
              :base-url="effectiveBaseUrl"
              :use-request-manager="useRequestManager"
              :server-id="serverId"
            />
            <PromptViewer :prompt="selectedPrompt" :show-header="false" />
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
import { API, Storage } from "@/utils/api";
import type { Server } from "@/types";

const SPEC_STORAGE_KEY = "openapi.specText";

export default defineComponent({
  name: "OpenAPIView",
  components: { OpenAPISpecInput, EndpointNavigator, PromptViewer, ApiTester },
  data() {
    return {
      useRequestManager: true,
      serverId: null as number | null,
      servers: [] as Server[],
      serverError: "",
      specText: "",
      spec: null as ParsedOpenAPISpec | null,
      parseError: "",
      selectedKey: "",
      showInput: true,
      copiedAll: false,
    };
  },
  computed: {
    isSwagger(): boolean {
      return /^2\./.test(this.spec?.specVersion || "");
    },
    effectiveBaseUrl(): string {
      return (this.servers.find((server) => server.id === this.serverId)?.url || this.spec?.baseUrl || "").replace(
        /\/$/,
        ""
      );
    },
    prompts(): SamplePrompt[] {
      return this.spec ? generateSamplePrompts(this.spec, this.effectiveBaseUrl) : [];
    },
    selectedPrompt(): SamplePrompt | null {
      return this.prompts.find((p) => endpointKey(p.endpoint) === this.selectedKey) || null;
    },
  },
  mounted() {
    this.loadServers();
    const saved = Storage.get<string>(SPEC_STORAGE_KEY, "");
    if (saved) {
      this.specText = saved;
      this.parse(saved);
    }
  },
  methods: {
    async loadServers() {
      try {
        this.servers = await API.get<Server[]>("/api/servers");
        this.serverId = this.servers[0]?.id ?? null;
      } catch (err) {
        this.serverError = `Could not load servers: ${(err as Error).message}`;
      }
    },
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
</style>
