import { mount } from "@vue/test-utils";
import { describe, expect, it, vi } from "vitest";
import LogLine from "../LogLine.vue";
import type { LogMessage } from "@/types";

function log(fields: Record<string, unknown> = {}): LogMessage {
  return {
    containerId: "worker",
    timestamp: "2026-12-08T22:00:00Z",
    entry: { timestamp: "Dec 8 22:00:00.123", level: "DBG", file: "worker.go:12", message: "Working", fields },
  };
}

describe("LogLine", () => {
  it("preserves row formatting and emits row and trace selections separately", async () => {
    const wrapper = mount(LogLine, {
      props: { log: log({ request_id: "request-1", body: '{"ok":true}' }), containerName: "worker-1" },
    });
    expect(wrapper.find(".log-container").text()).toBe("worker-1");
    expect(wrapper.find(".log-timestamp").text()).toBe("22:00:00.123");
    expect(wrapper.find(".log-file").text()).toBe("worker.go:12");
    await wrapper.find(".log-field-value").trigger("click");
    expect(wrapper.emitted("trace-filter")?.[0].slice(0, 2)).toEqual(["request_id", "request-1"]);
    expect(wrapper.emitted("select")).toBeUndefined();
    await wrapper.findAll(".log-field")[1].findAll("span")[1].trigger("click");
    expect(wrapper.emitted("trace-filter")).toHaveLength(1);
    await wrapper.trigger("click");
    expect(wrapper.emitted("select")?.[0]).toEqual([wrapper.props("log")]);
  });

  it("keeps long errors, truncates normal fields, and limits stack traces", () => {
    const long = "x".repeat(80);
    const wrapper = mount(LogLine, {
      props: { log: log({ error: long, "db.error": long, value: long, stack_trace: "a\\nb\\nc\\nd\\ne\\nf" }) },
    });
    expect(wrapper.findAll(".log-field-value").map((field) => field.text())).toEqual([
      long,
      long,
      "x".repeat(20) + "...",
      "a b c d e",
    ]);
  });

  it("does not reformat fields when an unrelated prop changes", async () => {
    const toString = vi.fn(() => "request-1");
    const wrapper = mount(LogLine, { props: { log: log({ request_id: { toString } }), containerName: "worker" } });
    const calls = toString.mock.calls.length;
    await wrapper.setProps({ containerName: "renamed-worker" });
    expect(wrapper.find(".log-container").text()).toBe("renamed-worker");
    expect(toString).toHaveBeenCalledTimes(calls);
  });
});
