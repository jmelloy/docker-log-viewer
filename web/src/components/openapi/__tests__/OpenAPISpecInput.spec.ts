import { afterEach, describe, expect, it, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import OpenAPISpecInput from "../OpenAPISpecInput.vue";

describe("OpenAPISpecInput", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("loads a spec URL through the request manager by default", async () => {
    const content = '{"openapi":"3.0.0","paths":{}}';
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          execution: {
            statusCode: 200,
            responseBody: content,
          },
        })
      )
    );
    vi.stubGlobal("fetch", fetchMock);
    const wrapper = mount(OpenAPISpecInput, { props: { serverId: 3 } });
    await wrapper.get('[data-testid="spec-url"]').setValue("https://example.com/spec.json");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(fetchMock.mock.calls[0][0]).toBe("/api/requests");
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toMatchObject({
      method: "GET",
      serverId: 3,
      sync: true,
      urlOverride: "https://example.com/spec.json",
    });
    expect(wrapper.emitted("parse")?.[0]).toEqual([content]);
    expect(wrapper.emitted("update:modelValue")?.[0]).toEqual([content]);
  });

  it("allows browser-direct URL loading", async () => {
    const fetchMock = vi.fn().mockResolvedValue(new Response("spec"));
    vi.stubGlobal("fetch", fetchMock);
    const wrapper = mount(OpenAPISpecInput, { props: { useRequestManager: false } });
    await wrapper.get('[data-testid="spec-url"]').setValue("https://example.com/spec.json");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(fetchMock).toHaveBeenCalledWith("https://example.com/spec.json", { method: "GET" });
    expect(wrapper.emitted("parse")?.[0]).toEqual(["spec"]);
  });

  it.each([404, 500])("keeps existing text when URL loading returns HTTP %s", async (status) => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("failure", { status })));
    const wrapper = mount(OpenAPISpecInput, { props: { modelValue: "existing", useRequestManager: false } });
    await wrapper.get('[data-testid="spec-url"]').setValue("https://example.com/spec.json");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(wrapper.emitted("parse")).toBeUndefined();
    expect(wrapper.emitted("update:modelValue")).toBeUndefined();
    expect(wrapper.get('[data-testid="spec-error"]').text()).toContain(`HTTP ${status}`);
  });

  it("rejects non-HTTP URLs without fetching", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const wrapper = mount(OpenAPISpecInput, { props: { useRequestManager: false } });
    await wrapper.get('[data-testid="spec-url"]').setValue("file:///tmp/spec.json");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(wrapper.get('[data-testid="spec-error"]').text()).toContain("HTTP or HTTPS");
  });
  it("emits v-model updates when text is pasted", async () => {
    const wrapper = mount(OpenAPISpecInput, { props: { modelValue: "" } });
    await wrapper.get('[data-testid="spec-textarea"]').setValue('{"openapi":"3.0.0"}');
    expect(wrapper.emitted("update:modelValue")?.[0]).toEqual(['{"openapi":"3.0.0"}']);
  });

  it("disables Generate until there is text and emits parse with the current value", async () => {
    const wrapper = mount(OpenAPISpecInput, { props: { modelValue: "" } });
    const button = wrapper.get('[data-testid="parse-spec"]');
    expect(button.attributes("disabled")).toBeDefined();

    await wrapper.setProps({ modelValue: '{"openapi":"3.0.0"}' });
    expect(button.attributes("disabled")).toBeUndefined();
    await button.trigger("click");
    expect(wrapper.emitted("parse")?.[0]).toEqual(['{"openapi":"3.0.0"}']);
  });

  it("reads an uploaded file, updates the model and parses it", async () => {
    const wrapper = mount(OpenAPISpecInput, { props: { modelValue: "" } });
    const content = '{"swagger":"2.0","paths":{}}';
    const file = new File([content], "api.json", { type: "application/json" });
    const input = wrapper.get('[data-testid="spec-file-input"]');
    Object.defineProperty(input.element, "files", { value: [file], configurable: true });

    await input.trigger("change");
    await flushPromises();

    expect(wrapper.emitted("update:modelValue")?.[0]).toEqual([content]);
    expect(wrapper.emitted("parse")?.[0]).toEqual([content]);
    expect(wrapper.get('[data-testid="spec-file-name"]').text()).toBe("api.json");
  });

  it("loads the bundled example spec", async () => {
    const wrapper = mount(OpenAPISpecInput, { props: { modelValue: "" } });
    await wrapper.get('[data-testid="load-example"]').trigger("click");
    const [text] = wrapper.emitted("parse")?.[0] as [string];
    expect(JSON.parse(text).info.title).toBe("Petstore");
  });

  it("shows the parse error passed by the parent", () => {
    const wrapper = mount(OpenAPISpecInput, { props: { modelValue: "x", error: "Invalid OpenAPI JSON" } });
    expect(wrapper.get('[data-testid="spec-error"]').text()).toBe("Invalid OpenAPI JSON");
  });

  it("clears the textarea", async () => {
    const wrapper = mount(OpenAPISpecInput, { props: { modelValue: "abc" } });
    await wrapper.get('[data-testid="clear-spec"]').trigger("click");
    expect(wrapper.emitted("update:modelValue")?.[0]).toEqual([""]);
  });
});
