<template>
  <div class="openapi-spec-input">
    <form class="spec-input-toolbar" @submit.prevent="loadURL">
      <label for="spec-url">Spec URL</label>
      <input
        id="spec-url"
        v-model="specURL"
        type="url"
        required
        placeholder="https://api.example.com/openapi.json"
        data-testid="spec-url"
      />
      <button type="submit" class="btn-secondary" data-testid="load-url" :disabled="loading || !specURL.trim()">
        {{ loading ? "Loading…" : "Load URL" }}
      </button>
    </form>
    <div class="spec-input-toolbar">
      <label class="btn-secondary spec-upload-label">
        📁 Upload spec
        <input
          ref="fileInput"
          type="file"
          accept=".json,application/json"
          class="spec-file-input"
          data-testid="spec-file-input"
          @change="onFileChange"
        />
      </label>
      <button type="button" class="btn-secondary" data-testid="load-example" @click="loadExample">Load example</button>
      <button
        type="button"
        class="btn-secondary"
        data-testid="clear-spec"
        :disabled="!modelValue"
        @click="$emit('update:modelValue', '')"
      >
        Clear
      </button>
      <span v-if="fileName" class="spec-file-name" data-testid="spec-file-name">{{ fileName }}</span>
    </div>

    <textarea
      class="spec-textarea"
      :class="{ 'drag-over': dragOver }"
      data-testid="spec-textarea"
      spellcheck="false"
      placeholder="Paste an OpenAPI 3.x or Swagger 2.0 JSON document, or drop a .json file here…"
      :value="modelValue"
      @input="$emit('update:modelValue', ($event.target as HTMLTextAreaElement).value)"
      @dragover.prevent="dragOver = true"
      @dragleave="dragOver = false"
      @drop.prevent="onDrop"
    ></textarea>

    <div v-if="fileError || error" class="spec-error" role="alert" data-testid="spec-error">
      {{ fileError || error }}
    </div>

    <button
      type="button"
      class="btn-primary spec-parse-btn"
      data-testid="parse-spec"
      :disabled="!modelValue.trim()"
      @click="$emit('parse', modelValue)"
    >
      Generate prompts
    </button>
  </div>
</template>

<script lang="ts">
import { defineComponent, type PropType } from "vue";
import { sendOpenAPIRequest } from "@/utils/openapi-request";
import { SAMPLE_OPENAPI_SPEC } from "@/utils/openapi-sample";

export default defineComponent({
  name: "OpenAPISpecInput",
  props: {
    modelValue: { type: String, default: "" },
    error: { type: String, default: "" },
    useRequestManager: { type: Boolean, default: true },
    serverId: { type: Number as PropType<number | null>, default: null },
  },
  emits: ["update:modelValue", "parse"],
  data() {
    return {
      specURL: "",
      loading: false,
      fileName: "",
      fileError: "",
      dragOver: false,
    };
  },
  methods: {
    async loadURL() {
      this.loading = true;
      this.fileError = "";
      try {
        const response = await sendOpenAPIRequest(
          this.specURL.trim(),
          { method: "GET" },
          this.useRequestManager,
          this.serverId
        );
        if (response.status < 200 || response.status >= 300) throw new Error(`HTTP ${response.status}`);
        const text = await response.text();
        this.fileName = "";
        this.$emit("update:modelValue", text);
        this.$emit("parse", text);
      } catch (err) {
        this.fileError = `Could not load spec: ${(err as Error).message}`;
      } finally {
        this.loading = false;
      }
    },
    async readFile(file: File | undefined | null) {
      if (!file) return;
      this.fileError = "";
      try {
        const text = await file.text();
        this.fileName = file.name;
        this.$emit("update:modelValue", text);
        this.$emit("parse", text);
      } catch (err) {
        this.fileError = `Could not read ${file.name}: ${(err as Error).message}`;
      }
    },
    async onFileChange(event: Event) {
      const input = event.target as HTMLInputElement;
      await this.readFile(input.files?.[0]);
      // Allow re-selecting the same file.
      input.value = "";
    },
    async onDrop(event: DragEvent) {
      this.dragOver = false;
      await this.readFile(event.dataTransfer?.files?.[0]);
    },
    loadExample() {
      const text = JSON.stringify(SAMPLE_OPENAPI_SPEC, null, 2);
      this.fileName = "";
      this.$emit("update:modelValue", text);
      this.$emit("parse", text);
    },
  },
});
</script>

<style scoped>
.openapi-spec-input {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
}

.spec-input-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--spacing-sm);
}

.spec-input-toolbar .btn-secondary {
  padding: 0.35rem 0.75rem;
  font-size: 0.8rem;
}

.spec-upload-label {
  display: inline-block;
}

.spec-file-input {
  display: none;
}

.spec-file-name {
  color: var(--text-secondary);
  font-size: 0.8rem;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.spec-textarea {
  width: 100%;
  min-height: 160px;
  resize: vertical;
  padding: var(--spacing-sm);
  background: var(--bg-primary);
  color: var(--text-primary);
  border: 1px solid var(--border-primary);
  border-radius: var(--radius-md);
  font-family: var(--font-mono-alt);
  font-size: 0.8rem;
}

.spec-textarea:focus,
.spec-textarea.drag-over {
  outline: none;
  border-color: var(--color-blue);
  box-shadow: 0 0 0 3px rgba(88, 166, 255, 0.2);
}

.spec-error {
  color: var(--color-red-light);
  background: var(--color-red-darkest);
  border: 1px solid var(--color-red-darker);
  border-radius: var(--radius-md);
  padding: var(--spacing-sm);
  font-size: 0.8rem;
  white-space: pre-wrap;
}

.spec-parse-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
</style>
