<template>
  <div ref="viewport" class="logs virtual-log-list" tabindex="0" aria-label="Logs" @scroll="onScroll">
    <div :style="{ height: `${offsets[start]}px` }" aria-hidden="true"></div>
    <div v-for="row in visibleRows" :key="row.id" ref="rowElements" :data-index="row.index">
      <LogLine
        :log="row.log"
        :container-name="containerNames[row.log.containerId]"
        @select="$emit('select', $event)"
        @trace-filter="(key, value, event) => $emit('trace-filter', key, value, event)"
      />
    </div>
    <div :style="{ height: `${totalHeight - offsets[end]}px` }" aria-hidden="true"></div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, onUpdated, ref, watch } from "vue";
import type { LogMessage } from "@/types";
import LogLine from "./LogLine.vue";

const props = defineProps<{ logs: LogMessage[]; containerNames: Record<string, string> }>();
defineEmits<{
  select: [log: LogMessage];
  "trace-filter": [key: string, value: unknown, event: MouseEvent];
}>();

const viewport = ref<HTMLElement>();
const rowElements = ref<HTMLElement[]>([]);
const scrollTop = ref(0);
const viewportHeight = ref(600);
const following = ref(true);
const measurements = new WeakMap<LogMessage, { id: number; height: number }>();
const measurementVersion = ref(0);
let nextId = 0;

function measurement(log: LogMessage) {
  let value = measurements.get(log);
  if (!value) {
    value = { id: nextId++, height: 32 };
    measurements.set(log, value);
  }
  return value;
}

const offsets = computed(() => {
  void measurementVersion.value;
  const result = [0];
  for (const log of props.logs) result.push(result[result.length - 1] + measurement(log).height);
  return result;
});
const totalHeight = computed(() => offsets.value[offsets.value.length - 1]);

function indexAt(position: number) {
  let low = 0;
  let high = props.logs.length;
  while (low < high) {
    const middle = (low + high) >>> 1;
    if (offsets.value[middle + 1] <= position) low = middle + 1;
    else high = middle;
  }
  return low;
}

const start = computed(() => Math.max(0, indexAt(scrollTop.value) - 10));
const end = computed(() => Math.min(props.logs.length, indexAt(scrollTop.value + viewportHeight.value) + 11));
const visibleRows = computed(() =>
  props.logs
    .slice(start.value, end.value)
    .map((log, index) => ({ log, index: start.value + index, id: measurement(log).id }))
);

function scrollToBottom() {
  const element = viewport.value;
  if (!element) return;
  element.scrollTop = element.scrollHeight;
  scrollTop.value = element.scrollTop;
}

function onScroll() {
  const element = viewport.value!;
  // Layout and programmatic scrolling also emit scroll events; only user movement changes tail-following.
  if (element.scrollTop !== scrollTop.value) {
    following.value = element.scrollHeight - element.scrollTop - element.clientHeight < 2;
  }
  scrollTop.value = element.scrollTop;
  viewportHeight.value = element.clientHeight;
}

const observer = new ResizeObserver((entries) => {
  let changed = false;
  let viewportChanged = false;
  let correction = 0;
  const anchor = indexAt(scrollTop.value);
  for (const entry of entries) {
    if (entry.target === viewport.value) {
      viewportChanged = viewportHeight.value !== viewport.value.clientHeight;
      viewportHeight.value = viewport.value.clientHeight;
      continue;
    }
    const element = entry.target as HTMLElement;
    const index = Number(element.dataset.index);
    const log = props.logs[index];
    if (!log) continue;
    const height = element.getBoundingClientRect().height;
    if (height <= 0) continue;
    const value = measurement(log);
    if (Math.abs(value.height - height) < 0.5) continue;
    if (index < anchor) correction += height - value.height;
    value.height = height;
    changed = true;
  }
  if (changed) measurementVersion.value++;
  if (changed || viewportChanged) {
    nextTick(() => {
      if (following.value) scrollToBottom();
      else if (viewport.value && correction) {
        viewport.value.scrollTop += correction;
        scrollTop.value = viewport.value.scrollTop;
      }
    });
  }
});

function observeRows() {
  observer.disconnect();
  if (viewport.value) observer.observe(viewport.value);
  for (const row of rowElements.value) observer.observe(row);
}

watch(
  () => [props.logs, props.logs.length],
  ([logs], [previous]) => {
    if (logs !== previous) following.value = true;
    if (following.value) nextTick(scrollToBottom);
  },
  { flush: "post" }
);
onMounted(() => {
  viewportHeight.value = viewport.value!.clientHeight;
  observeRows();
  scrollToBottom();
});
onUpdated(observeRows);
onBeforeUnmount(() => observer.disconnect());
</script>

<style scoped>
.virtual-log-list {
  overflow-anchor: none;
}
</style>
