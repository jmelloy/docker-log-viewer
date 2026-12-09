import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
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
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify([
            { id: 9, name: "Local API", url: "http://localhost:3000/v1" },
            { id: 10, name: "Staging", url: "https://staging.example.com/v2" },
          ])
        )
      )
    );
  });

  afterEach(() => vi.unstubAllGlobals());

  it("defaults to the request manager and passes the selected server to both inputs", async () => {
    const wrapper = mountView();
    await flushPromises();
    expect((wrapper.get('[data-testid="use-request-manager"]').element as HTMLInputElement).checked).toBe(true);
    expect(wrapper.get('[data-testid="openapi-server"]').element).toHaveProperty("value", "9");
    expect(wrapper.findComponent({ name: "OpenAPISpecInput" }).props()).toMatchObject({
      useRequestManager: true,
      serverId: 9,
    });
    await wrapper.get('[data-testid="load-example"]').trigger("click");
    expect(wrapper.findComponent({ name: "ApiTester" }).props()).toMatchObject({
      useRequestManager: true,
      serverId: 9,
    });
    await wrapper.get('[data-testid="use-request-manager"]').setValue(false);
    expect(wrapper.findComponent({ name: "ApiTester" }).props("useRequestManager")).toBe(false);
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
    expect(wrapper.get('[data-testid="endpoint-title"]').text()).toBe("List pets");

    await wrapper.findAll('[data-testid="endpoint-item"]')[2].trigger("click");
    expect(wrapper.get('[data-testid="endpoint-title"]').text()).toBe("Get a pet by ID");
    expect(localStorage.getItem("openapi.specText")).toContain("Petstore");
  });

  it("shows parser errors", async () => {
    const wrapper = mountView();
    await wrapper.get('[data-testid="spec-textarea"]').setValue("{not json");
    await wrapper.get('[data-testid="parse-spec"]').trigger("click");
    expect(wrapper.get('[data-testid="spec-error"]').text()).toContain("Invalid OpenAPI JSON");
    expect(wrapper.find('[data-testid="spec-summary"]').exists()).toBe(false);
  });

  it("uses the selected server as the base URL for prompts and Try it", async () => {
    const wrapper = mountView();
    await flushPromises();
    await wrapper.get('[data-testid="load-example"]').trigger("click");
    expect(wrapper.get('[data-testid="tester-url"]').element).toHaveProperty(
      "value",
      expect.stringContaining("http://localhost:3000/v1/pets")
    );
    await wrapper.get('[data-testid="openapi-server"]').setValue("10");
    expect(wrapper.get('[data-testid="tester-url"]').element).toHaveProperty(
      "value",
      expect.stringContaining("https://staging.example.com/v2/pets")
    );
  });

  it("restores the last spec from localStorage", async () => {
    localStorage.setItem("openapi.specText", JSON.stringify(JSON.stringify(SAMPLE_OPENAPI_SPEC)));
    const wrapper = mountView();
    await flushPromises();
    expect(wrapper.findAll('[data-testid="endpoint-item"]')).toHaveLength(6);
  });

  it("combines the editor and prompt without duplicate headers or disclosure controls", async () => {
    const wrapper = mountView();
    await wrapper.get('[data-testid="load-example"]').trigger("click");
    expect(wrapper.find('[data-testid="tester-url"]').exists()).toBe(true);
    expect(wrapper.findAll("h2").map((heading) => heading.text())).not.toContain("Try it");
    expect(wrapper.findAll("h2").map((heading) => heading.text())).not.toContain("Sample prompt");
    expect(wrapper.find("details").exists()).toBe(false);
    expect(wrapper.find('[data-testid="toggle-tester"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="endpoint-title"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="prompt-title"]').exists()).toBe(false);
    expect(wrapper.findAll('[data-testid="code-curl"]')).toHaveLength(1);
    expect(wrapper.find('[role="tablist"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="prompt-body"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="code-response"]').exists()).toBe(true);
  });
});
