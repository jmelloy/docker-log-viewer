import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import PromptViewer from "../PromptViewer.vue";
import { generateSamplePrompts } from "@/utils/openapi";
import { SAMPLE_OPENAPI_SPEC } from "@/utils/openapi-sample";

const prompts = generateSamplePrompts(SAMPLE_OPENAPI_SPEC);
const createPet = prompts.find((p) => p.endpoint.operationId === "createPet");
const deletePet = prompts.find((p) => p.endpoint.operationId === "deletePet");

describe("PromptViewer", () => {
  let writeText: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("shows an empty state without a prompt", () => {
    const wrapper = mount(PromptViewer, { props: { prompt: null } });
    expect(wrapper.find('[data-testid="prompt-empty"]').exists()).toBe(true);
  });

  it("renders the title, url and highlighted prompt segments", () => {
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    expect(wrapper.get('[data-testid="prompt-title"]').text()).toBe("Create a pet");
    expect(wrapper.get('[data-testid="prompt-url"]').text()).toBe("https://petstore.example.com/v1/pets");

    const json = wrapper.findAll('[data-testid="segment-json"]');
    expect(json.length).toBe(2);
    // highlight.js wraps JSON keys in spans.
    expect(json[0].html()).toContain("hljs-attr");
    expect(json[0].text()).toContain('"name": "Rex"');

    const bash = wrapper.get('[data-testid="segment-bash"]');
    expect(bash.text()).toBe(createPet.curl);
    expect(bash.html()).toContain("hljs-");
  });

  it("only shows the body/response tabs when the endpoint has them", () => {
    const withBody = mount(PromptViewer, { props: { prompt: createPet } });
    expect(withBody.find('[data-testid="prompt-tab-body"]').exists()).toBe(true);
    expect(withBody.find('[data-testid="prompt-tab-response"]').exists()).toBe(true);

    const noBody = mount(PromptViewer, { props: { prompt: deletePet } });
    expect(noBody.find('[data-testid="prompt-tab-body"]').exists()).toBe(false);
    expect(noBody.find('[data-testid="prompt-tab-response"]').exists()).toBe(false);
  });

  it("switches tabs", async () => {
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    await wrapper.get('[data-testid="prompt-tab-curl"]').trigger("click");
    expect(wrapper.get('[data-testid="code-curl"]').text()).toBe(createPet.curl);

    await wrapper.get('[data-testid="prompt-tab-response"]').trigger("click");
    expect(JSON.parse(wrapper.get('[data-testid="code-response"]').text())).toEqual({
      name: "Rex",
      tag: "dog",
      id: 42,
    });
  });

  it("falls back to the prompt tab when the new endpoint lacks the active tab", async () => {
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    await wrapper.get('[data-testid="prompt-tab-body"]').trigger("click");
    await wrapper.setProps({ prompt: deletePet });
    expect(wrapper.get('[data-testid="prompt-tab-prompt"]').classes()).toContain("active");
  });

  it("copies the active tab to the clipboard and shows feedback", async () => {
    vi.useFakeTimers();
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    const button = wrapper.get('[data-testid="copy-button"]');

    await button.trigger("click");
    await flushPromises();
    expect(writeText).toHaveBeenCalledWith(createPet.prompt);
    expect(button.text()).toBe("✓ Copied");
    expect(wrapper.emitted("copied")?.[0][0]).toEqual({ tab: "prompt", text: createPet.prompt });

    await wrapper.get('[data-testid="prompt-tab-curl"]').trigger("click");
    await button.trigger("click");
    await flushPromises();
    expect(writeText).toHaveBeenLastCalledWith(createPet.curl);

    vi.advanceTimersByTime(2000);
    await flushPromises();
    expect(button.text()).toBe("📋 Copy");
  });

  it("reports clipboard failures", async () => {
    writeText.mockRejectedValue(new Error("denied"));
    vi.spyOn(console, "error").mockImplementation(() => {});
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    await wrapper.get('[data-testid="copy-button"]').trigger("click");
    await flushPromises();
    expect(wrapper.get('[data-testid="copy-button"]').text()).toBe("Copy failed");
  });
});
