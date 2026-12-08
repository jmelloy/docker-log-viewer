import { beforeEach, describe, expect, it } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import OpenAPIView from "../OpenAPIView.vue";
import { SAMPLE_OPENAPI_SPEC } from "@/utils/openapi-sample";

const stubs = { "app-header": true };

function mountView() {
  return mount(OpenAPIView, { global: { stubs } });
}

describe("OpenAPIView", () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it("starts with an empty state", () => {
    const wrapper = mountView();
    expect(wrapper.find('[data-testid="openapi-empty"]').exists()).toBe(true);
  });

  it("parses a pasted spec, lists endpoints and shows the first prompt", async () => {
    const wrapper = mountView();
    await wrapper.get('[data-testid="spec-textarea"]').setValue(JSON.stringify(SAMPLE_OPENAPI_SPEC));
    await wrapper.get('[data-testid="parse-spec"]').trigger("click");

    expect(wrapper.get('[data-testid="spec-summary"]').text()).toContain("Petstore");
    expect(wrapper.findAll('[data-testid="endpoint-item"]')).toHaveLength(6);
    expect(wrapper.get('[data-testid="prompt-title"]').text()).toBe("List pets");

    await wrapper.findAll('[data-testid="endpoint-item"]')[2].trigger("click");
    expect(wrapper.get('[data-testid="prompt-title"]').text()).toBe("Get a pet by ID");
    expect(localStorage.getItem("openapi.specText")).toContain("Petstore");
  });

  it("shows parser errors", async () => {
    const wrapper = mountView();
    await wrapper.get('[data-testid="spec-textarea"]').setValue("{not json");
    await wrapper.get('[data-testid="parse-spec"]').trigger("click");
    expect(wrapper.get('[data-testid="spec-error"]').text()).toContain("Invalid OpenAPI JSON");
    expect(wrapper.find('[data-testid="spec-summary"]').exists()).toBe(false);
  });

  it("regenerates prompt URLs when the base URL is overridden", async () => {
    const wrapper = mountView();
    await wrapper.get('[data-testid="load-example"]').trigger("click");
    expect(wrapper.get('[data-testid="prompt-url"]').text()).toMatch(/^https:\/\/petstore\.example\.com\/v1\/pets/);

    await wrapper.get('[data-testid="base-url"]').setValue("http://localhost:3000/");
    expect(wrapper.get('[data-testid="prompt-url"]').text()).toMatch(/^http:\/\/localhost:3000\/pets/);
  });

  it("restores the last spec from localStorage", async () => {
    localStorage.setItem("openapi.specText", JSON.stringify(JSON.stringify(SAMPLE_OPENAPI_SPEC)));
    const wrapper = mountView();
    await flushPromises();
    expect(wrapper.findAll('[data-testid="endpoint-item"]')).toHaveLength(6);
  });

  it("toggles the API tester", async () => {
    const wrapper = mountView();
    await wrapper.get('[data-testid="load-example"]').trigger("click");
    expect(wrapper.find('[data-testid="tester-url"]').exists()).toBe(false);
    await wrapper.get('[data-testid="toggle-tester"]').trigger("click");
    expect(wrapper.find('[data-testid="tester-url"]').exists()).toBe(true);
  });
});
