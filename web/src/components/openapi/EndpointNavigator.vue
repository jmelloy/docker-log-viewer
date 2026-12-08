<template>
  <div class="endpoint-navigator">
    <div class="endpoint-filters">
      <input
        v-model="search"
        type="search"
        class="endpoint-search"
        data-testid="endpoint-search"
        placeholder="Filter endpoints…"
      />
      <select v-model="method" class="endpoint-method-filter" data-testid="endpoint-method-filter">
        <option value="">All</option>
        <option v-for="m in availableMethods" :key="m" :value="m">{{ m.toUpperCase() }}</option>
      </select>
    </div>

    <div class="endpoint-count" data-testid="endpoint-count">
      {{ filtered.length }} of {{ endpoints.length }} endpoint{{ endpoints.length === 1 ? "" : "s" }}
    </div>

    <div v-if="endpoints.length === 0" class="endpoint-empty" data-testid="endpoint-empty">
      No endpoints found in this spec.
    </div>
    <div v-else-if="filtered.length === 0" class="endpoint-empty" data-testid="endpoint-empty">
      No endpoints match your filter.
    </div>

    <ul v-else class="endpoint-groups">
      <li v-for="group in groups" :key="group.tag" class="endpoint-group" data-testid="endpoint-group">
        <button
          type="button"
          class="endpoint-group-header"
          :aria-expanded="!collapsed[group.tag]"
          @click="toggleGroup(group.tag)"
        >
          <span class="chevron">{{ collapsed[group.tag] ? "▸" : "▾" }}</span>
          <span class="endpoint-group-name">{{ group.tag }}</span>
          <span class="endpoint-group-count">{{ group.endpoints.length }}</span>
        </button>
        <ul v-show="!collapsed[group.tag]" class="endpoint-list">
          <li v-for="endpoint in group.endpoints" :key="keyFor(endpoint)">
            <button
              type="button"
              class="endpoint-item"
              data-testid="endpoint-item"
              :class="{ selected: keyFor(endpoint) === selectedKey, deprecated: endpoint.deprecated }"
              :title="endpoint.description || endpoint.summary || ''"
              @click="$emit('select', endpoint)"
            >
              <span class="method-badge" :class="`method-${endpoint.method}`">{{ endpoint.method.toUpperCase() }}</span>
              <span class="endpoint-text">
                <span class="endpoint-path">{{ endpoint.path }}</span>
                <span v-if="endpoint.summary" class="endpoint-summary">{{ endpoint.summary }}</span>
              </span>
            </button>
          </li>
        </ul>
      </li>
    </ul>
  </div>
</template>

<script lang="ts">
import { defineComponent, type PropType } from "vue";
import { HTTP_METHODS, type HttpMethod, type OpenAPIEndpoint } from "@/utils/openapi";
import { endpointKey, filterEndpoints, groupEndpointsByTag, type EndpointGroup } from "@/utils/openapi-ui";

export default defineComponent({
  name: "EndpointNavigator",
  props: {
    endpoints: { type: Array as PropType<OpenAPIEndpoint[]>, default: () => [] },
    selectedKey: { type: String, default: "" },
  },
  emits: ["select"],
  data() {
    return {
      search: "",
      method: "" as HttpMethod | "",
      collapsed: {} as Record<string, boolean>,
    };
  },
  computed: {
    availableMethods(): HttpMethod[] {
      const used = new Set(this.endpoints.map((e) => e.method));
      return HTTP_METHODS.filter((m) => used.has(m));
    },
    filtered(): OpenAPIEndpoint[] {
      return filterEndpoints(this.endpoints, this.search, this.method);
    },
    groups(): EndpointGroup[] {
      return groupEndpointsByTag(this.filtered);
    },
  },
  methods: {
    keyFor(endpoint: OpenAPIEndpoint): string {
      return endpointKey(endpoint);
    },
    toggleGroup(tag: string) {
      this.collapsed = { ...this.collapsed, [tag]: !this.collapsed[tag] };
    },
  },
});
</script>

<style scoped>
.endpoint-navigator {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
  min-height: 0;
}

.endpoint-filters {
  display: flex;
  gap: var(--spacing-sm);
}

.endpoint-search,
.endpoint-method-filter {
  padding: 0.35rem 0.5rem;
  background: var(--bg-primary);
  color: var(--text-primary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-md);
  font-family: inherit;
  font-size: 0.8rem;
}

.endpoint-search {
  flex: 1;
  min-width: 0;
}

.endpoint-count {
  color: var(--text-muted);
  font-size: 0.75rem;
}

.endpoint-empty {
  color: var(--text-secondary);
  font-size: 0.85rem;
  padding: var(--spacing-md) 0;
}

.endpoint-groups,
.endpoint-list {
  list-style: none;
  margin: 0;
  padding: 0;
}

.endpoint-group + .endpoint-group {
  margin-top: var(--spacing-sm);
}

.endpoint-group-header {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  width: 100%;
  background: none;
  border: none;
  color: var(--text-secondary);
  font-family: inherit;
  font-size: 0.75rem;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  padding: 0.25rem 0;
  cursor: pointer;
}

.endpoint-group-name {
  flex: 1;
  text-align: left;
}

.endpoint-group-count {
  color: var(--text-muted);
}

.endpoint-item {
  display: flex;
  align-items: flex-start;
  gap: var(--spacing-sm);
  width: 100%;
  text-align: left;
  background: none;
  border: 1px solid transparent;
  border-radius: var(--radius-md);
  color: var(--text-primary);
  font-family: inherit;
  padding: 0.35rem 0.5rem;
  cursor: pointer;
}

.endpoint-item:hover {
  background: var(--bg-hover);
}

.endpoint-item.selected {
  background: var(--bg-tertiary);
  border-color: var(--color-blue-dark);
}

.endpoint-item.deprecated .endpoint-path {
  text-decoration: line-through;
  color: var(--text-muted);
}

.endpoint-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.endpoint-path {
  font-size: 0.8rem;
  word-break: break-all;
}

.endpoint-summary {
  color: var(--text-secondary);
  font-size: 0.75rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.method-badge {
  flex-shrink: 0;
  min-width: 3.6rem;
  text-align: center;
  font-size: 0.65rem;
  font-weight: 700;
  padding: 0.15rem 0.3rem;
  border-radius: var(--radius-sm);
  background: var(--bg-tertiary);
  color: var(--text-primary);
}

.method-get {
  background: rgba(88, 166, 255, 0.15);
  color: var(--color-blue);
}
.method-post {
  background: rgba(46, 160, 67, 0.15);
  color: var(--color-green-light);
}
.method-put,
.method-patch {
  background: rgba(240, 136, 62, 0.15);
  color: var(--color-orange-light);
}
.method-delete {
  background: rgba(248, 81, 73, 0.15);
  color: var(--color-red-light);
}
</style>
