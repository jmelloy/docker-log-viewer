import { mount } from "@vue/test-utils";
import { nextTick, reactive } from "vue";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import VirtualLogList from "../VirtualLogList.vue";
import type { LogMessage } from "@/types";

let observers: MockResizeObserver[];
class MockResizeObserver {
  targets = new Set<Element>();
  constructor(public callback: ResizeObserverCallback) {
    observers.push(this);
  }
  observe(target: Element) {
    this.targets.add(target);
  }
  disconnect() {
    this.targets.clear();
  }
  resize(target: Element, height: number) {
    vi.spyOn(target, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 800, height));
    this.callback([{ target } as ResizeObserverEntry], this as unknown as ResizeObserver);
  }
}

function logs(count: number): LogMessage[] {
  return Array.from({ length: count }, (_, index) => ({
    containerId: "worker",
    timestamp: String(index),
    entry: { message: `Log ${index}`, fields: { request_id: `request-${index}` } },
  }));
}

async function settle() {
  await nextTick();
  await nextTick();
  await nextTick();
}

function layout(element: HTMLElement, height = 320000) {
  Object.defineProperty(element, "clientHeight", { configurable: true, value: 600 });
  Object.defineProperty(element, "scrollHeight", { configurable: true, value: height });
}

beforeEach(() => {
  observers = [];
  vi.stubGlobal("ResizeObserver", MockResizeObserver);
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("VirtualLogList", () => {
  it("renders a bounded window and makes earlier and later history reachable", async () => {
    const wrapper = mount(VirtualLogList, { props: { logs: logs(10000), containerNames: { worker: "worker-1" } } });
    const viewport = wrapper.element as HTMLElement;
    layout(viewport);
    expect(wrapper.findAll(".log-line").length).toBeLessThan(60);
    viewport.scrollTop = 160000;
    await wrapper.trigger("scroll");
    expect(wrapper.text()).toContain("Log 5000");
    expect(wrapper.text()).not.toContain("Log 0request");
    viewport.scrollTop = 319400;
    await wrapper.trigger("scroll");
    expect(wrapper.text()).toContain("Log 9999");
    viewport.scrollTop = 0;
    await wrapper.trigger("scroll");
    expect(wrapper.text()).toContain("Log 0");
    expect(wrapper.findAll(".log-line").length).toBeLessThan(60);
    wrapper.unmount();
    expect(observers[0].targets.size).toBe(0);
  });

  it("does not reformat unchanged rows when logs are appended", async () => {
    const toString = vi.fn(() => "unchanged");
    const initial = logs(3);
    initial[0].entry!.fields = { value: { toString } };
    const wrapper = mount(VirtualLogList, { props: { logs: initial, containerNames: {} } });
    const calls = toString.mock.calls.length;
    const firstRow = wrapper.find(".log-line").element;
    await wrapper.setProps({ logs: [...initial, ...logs(1)] });
    await settle();
    expect(wrapper.findAll(".log-line")).toHaveLength(4);
    expect(wrapper.find(".log-line").element).toBe(firstRow);
    expect(toString).toHaveBeenCalledTimes(calls);
    wrapper.unmount();
  });

  it("measures wrapped rows and keeps the scroll anchor when overscan heights change", async () => {
    const wrapper = mount(VirtualLogList, { props: { logs: logs(10000), containerNames: {} } });
    const viewport = wrapper.element as HTMLElement;
    layout(viewport);
    viewport.scrollTop = 160000;
    await wrapper.trigger("scroll");
    const row = wrapper.find("[data-index='4990']").element;
    observers[0].resize(row, 96);
    await settle();
    expect(viewport.scrollTop).toBe(160064);
    expect(wrapper.text()).toContain("Log 5000");
    wrapper.unmount();
  });

  it("follows new logs only at the tail and resets after replacing or clearing history", async () => {
    const initial = reactive(logs(10000));
    const wrapper = mount(VirtualLogList, { props: { logs: initial, containerNames: {} } });
    const viewport = wrapper.element as HTMLElement;
    layout(viewport);
    viewport.scrollTop = 10000;
    await wrapper.trigger("scroll");
    initial.push(...logs(1));
    await wrapper.setProps({ logs: initial });
    await settle();
    expect(viewport.scrollTop).toBe(10000);
    viewport.scrollTop = 319400;
    await wrapper.trigger("scroll");
    initial.push(...logs(1));
    await wrapper.setProps({ logs: initial });
    await settle();
    expect(viewport.scrollTop).toBe(320000);
    layout(viewport, 321000);
    await wrapper.trigger("scroll");
    initial.push(...logs(1));
    await wrapper.setProps({ logs: initial });
    await settle();
    expect(viewport.scrollTop).toBe(321000);
    await wrapper.setProps({ logs: logs(2) });
    await settle();
    expect(wrapper.text()).toContain("Log 1");
    await wrapper.setProps({ logs: [] });
    await settle();
    expect(wrapper.findAll(".log-line")).toHaveLength(0);
    wrapper.unmount();
  });

  it("remeasures rows on resize and keeps following the tail when the viewport shrinks", async () => {
    const wrapper = mount(VirtualLogList, { props: { logs: logs(30), containerNames: {} } });
    const viewport = wrapper.element as HTMLElement;
    layout(viewport, 960);
    observers[0].resize(viewport, 600);
    await settle();
    expect(viewport.scrollTop).toBe(960);
    layout(viewport, 992);
    const row = wrapper.find("[data-index='29']").element;
    observers[0].resize(row, 64);
    await settle();
    expect(viewport.scrollTop).toBe(992);
    Object.defineProperty(viewport, "clientHeight", { configurable: true, value: 300 });
    viewport.scrollTop = 500;
    observers[0].resize(viewport, 300);
    await settle();
    expect(viewport.scrollTop).toBe(992);
    wrapper.unmount();
  });

  it("forwards row and trace selections", async () => {
    const wrapper = mount(VirtualLogList, { props: { logs: logs(1), containerNames: {} } });
    await wrapper.find(".log-field-value").trigger("click");
    expect(wrapper.emitted("trace-filter")?.[0].slice(0, 2)).toEqual(["request_id", "request-0"]);
    expect(wrapper.emitted("select")).toBeUndefined();
    await wrapper.find(".log-line").trigger("click");
    expect(wrapper.emitted("select")?.[0][0]).toEqual(wrapper.props("logs")[0]);
    wrapper.unmount();
  });
});
