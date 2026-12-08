import { describe, expect, it } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import OpenAPISpecInput from "../OpenAPISpecInput.vue";

describe("OpenAPISpecInput", () => {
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
