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
    vi.restoreAllMocks();
  });

  it("shows an empty state without a prompt", () => {
    const wrapper = mount(PromptViewer, { props: { prompt: null } });
    expect(wrapper.find('[data-testid="prompt-empty"]').exists()).toBe(true);
  });

  it("shows highlighted response and cURL examples without tabs or duplicated request data", () => {
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    expect(wrapper.get('[data-testid="prompt-title"]').text()).toContain("Create a pet");
    expect(wrapper.get('[data-testid="prompt-url"]').text()).toBe(createPet.url);
    expect(wrapper.find('[role="tablist"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="prompt-body"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="code-body"]').exists()).toBe(false);
    const response = wrapper.get('[data-testid="code-response"]');
    expect(JSON.parse(response.text())).toEqual({ name: "Rex", tag: "dog", id: 42 });
    expect(response.html()).toContain("hljs-attr");
    const curl = wrapper.get('[data-testid="code-curl"]');
    expect(curl.text()).toBe(createPet.curl);
    expect(curl.html()).toContain("hljs-");
    const sections = wrapper.findAll("section");
    expect(sections[sections.length - 1].text()).toContain(createPet.curl);
  });

  it("hides the response section for endpoints without an example", async () => {
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    await wrapper.setProps({ prompt: deletePet });
    expect(wrapper.find('[data-testid="code-response"]').exists()).toBe(false);
    expect(wrapper.get('[data-testid="code-curl"]').text()).toBe(deletePet.curl);
  });

  it("can omit the standalone header when used under the editor", () => {
    const wrapper = mount(PromptViewer, { props: { prompt: createPet, showHeader: false } });
    expect(wrapper.find('[data-testid="prompt-title"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="code-response"]').exists()).toBe(true);
  });

  it("copies each example with feedback on only its own button", async () => {
    vi.useFakeTimers();
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    const responseButton = wrapper.get('[data-testid="copy-response"]');
    const curlButton = wrapper.get('[data-testid="copy-curl"]');
    await responseButton.trigger("click");
    await flushPromises();
    expect(JSON.parse(writeText.mock.calls[0][0])).toEqual({ name: "Rex", tag: "dog", id: 42 });
    expect(responseButton.text()).toBe("✓ Copied");
    expect(curlButton.text()).toBe("Copy cURL");
    await curlButton.trigger("click");
    await flushPromises();
    expect(writeText).toHaveBeenLastCalledWith(createPet.curl);
    expect(wrapper.emitted("copied")?.[1][0]).toEqual({ tab: "curl", text: createPet.curl });
    expect(curlButton.text()).toBe("✓ Copied");
    expect(responseButton.text()).toBe("Copy response");
    vi.advanceTimersByTime(2000);
    await flushPromises();
    expect(curlButton.text()).toBe("Copy cURL");
  });

  it("clears copy feedback when the endpoint changes", async () => {
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    await wrapper.get('[data-testid="copy-curl"]').trigger("click");
    await flushPromises();
    await wrapper.setProps({ prompt: deletePet });
    expect(wrapper.get('[data-testid="copy-curl"]').text()).toBe("Copy cURL");
  });

  it("reports clipboard failures", async () => {
    writeText.mockRejectedValue(new Error("denied"));
    vi.spyOn(console, "error").mockImplementation(() => {});
    const wrapper = mount(PromptViewer, { props: { prompt: createPet } });
    await wrapper.get('[data-testid="copy-curl"]').trigger("click");
    await flushPromises();
    expect(wrapper.get('[data-testid="copy-curl"]').text()).toBe("Copy failed");
  });
});
