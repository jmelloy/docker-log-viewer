<template>
  <div class="log-line" @click="$emit('select', log)">
    <span class="log-container" :title="log.timestamp">{{ containerName }}</span>
    <span v-if="log.entry?.timestamp" class="log-timestamp">{{ timestamp }}</span>
    <span v-if="log.entry?.level" class="log-level" :class="log.entry.level">{{ log.entry.level }}</span>
    <span v-if="log.entry?.file" class="log-file">{{ log.entry.file }}</span>
    <span v-if="log.entry?.message" class="log-message">{{ log.entry.message }}</span>
    <span v-for="field in fields" :key="field.key" class="log-field">
      <span class="log-field-key">{{ field.key }}</span
      >=<span
        :class="{ 'log-field-value': !field.isJson }"
        @click.stop="!field.isJson && $emit('trace-filter', field.key, field.value, $event)"
        >{{ field.display }}</span
      >
    </span>
  </div>
</template>

<script setup lang="ts">
import { computed } from "vue";
import type { LogMessage } from "@/types";

const props = defineProps<{ log: LogMessage; containerName?: string }>();
defineEmits<{
  select: [log: LogMessage];
  "trace-filter": [key: string, value: unknown, event: MouseEvent];
}>();

const timestamp = computed(() => {
  const value = props.log.entry?.timestamp || "";
  if (/^\d{2}:\d{2}:\d{2}/.test(value)) return value.substring(0, 8);
  return value.match(/\d{2}:\d{2}:\d{2}(\.\d+)?/)?.[0] || value;
});

const fields = computed(() =>
  Object.entries(props.log.entry?.fields || {}).map(([key, value]) => {
    const text = String(value);
    let display = text;
    if (key === "stack_trace") {
      display = text.split("\\n").slice(0, 5).join(" ").replaceAll("\\t", "    ");
    } else if (key !== "error" && key !== "db.error" && text.length > 50) {
      display = text.substring(0, 20) + "...";
    }
    return { key, value, display, isJson: text.trim().startsWith("{") || text.trim().startsWith("[") };
  })
);
</script>
