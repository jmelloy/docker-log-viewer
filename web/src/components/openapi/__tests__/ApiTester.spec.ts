import { afterEach, describe, expect, it, vi } from "vitest";
import { mount, flushPromises } from "@vue/test-utils";
import ApiTester from "../ApiTester.vue";
import { generateSamplePrompts } from "@/utils/openapi";
import { SAMPLE_OPENAPI_SPEC } from "@/utils/openapi-sample";

const prompts = generateSamplePrompts(SAMPLE_OPENAPI_SPEC);
const byId = (id: string) => prompts.find((p) => p.endpoint.operationId === id);

function mockFetch(body: string, init: ResponseInit = { status: 200 }) {
  const fn = vi.fn().mockResolvedValue(new Response(body, init));
  vi.stubGlobal("fetch", fn);
  return fn;
}

describe("ApiTester", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("prefills the request from the prompt", () => {
    const wrapper = mount(ApiTester, { props: { prompt: byId("placeOrder") } });
    expect(wrapper.get('[data-testid="tester-method"]').text()).toBe("POST");
    expect((wrapper.get('[data-testid="tester-url"]').element as HTMLInputElement).value).toBe(
      "https://petstore.example.com/v1/store/orders"
    );
    const headers = (wrapper.get('[data-testid="tester-headers"]').element as HTMLTextAreaElement).value;
    expect(headers).toContain("X-Request-ID: 123e4567-e89b-12d3-a456-426614174000");
    expect(headers).toContain("Content-Type: application/json");
    const body = (wrapper.get('[data-testid="tester-body"]').element as HTMLTextAreaElement).value;
    expect(JSON.parse(body)).toMatchObject({ petId: 42, quantity: 1 });
  });

  it("hides the body field for endpoints without a request body", () => {
    const wrapper = mount(ApiTester, { props: { prompt: byId("getPet") } });
    expect(wrapper.find('[data-testid="tester-body"]').exists()).toBe(false);
  });

  it("sends the edited request and renders a JSON response", async () => {
    const fetchMock = mockFetch('{"id":42,"name":"Rex"}', {
      status: 201,
      statusText: "Created",
      headers: { "content-type": "application/json" },
    });
    const wrapper = mount(ApiTester, { props: { prompt: byId("createPet") } });
    await wrapper.get('[data-testid="tester-url"]').setValue("http://localhost:8080/pets");
    await wrapper.get('[data-testid="tester-body"]').setValue('{"name":"Fido"}');
    await wrapper.get("form").trigger("submit");
    await flushPromises();

    expect(fetchMock).toHaveBeenCalledOnce();
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe("http://localhost:8080/pets");
    expect(init.method).toBe("POST");
    expect(init.body).toBe('{"name":"Fido"}');
    expect(init.headers).toEqual({ "Content-Type": "application/json" });

    expect(wrapper.get('[data-testid="tester-status"]').text()).toBe("201 Created");
    expect(wrapper.get('[data-testid="tester-status"]').classes()).toContain("status-ok");
    const body = wrapper.get('[data-testid="tester-response-body"]');
    expect(JSON.parse(body.text())).toEqual({ id: 42, name: "Rex" });
    expect(body.html()).toContain("hljs-attr");
    expect(wrapper.emitted("response")).toHaveLength(1);
  });

  it("does not send a body for GET requests and escapes non-JSON responses", async () => {
    const fetchMock = mockFetch("<b>nope</b>", { status: 404, statusText: "Not Found" });
    const wrapper = mount(ApiTester, { props: { prompt: byId("getPet") } });
    await wrapper.get("form").trigger("submit");
    await flushPromises();

    expect(fetchMock.mock.calls[0][1].body).toBeUndefined();
    expect(wrapper.get('[data-testid="tester-status"]').classes()).toContain("status-error");
    const body = wrapper.get('[data-testid="tester-response-body"]');
    expect(body.text()).toBe("<b>nope</b>");
    expect(body.find("b").exists()).toBe(false);
  });

  it("shows network errors with a CORS hint", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));
    const wrapper = mount(ApiTester, { props: { prompt: byId("listPets") } });
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(wrapper.get('[data-testid="tester-error"]').text()).toContain("Failed to fetch");
    expect(wrapper.get('[data-testid="tester-error"]').text()).toContain("CORS");
  });

  it("resets when a different endpoint is selected", async () => {
    mockFetch("{}", { status: 200, headers: { "content-type": "application/json" } });
    const wrapper = mount(ApiTester, { props: { prompt: byId("listPets") } });
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(wrapper.find('[data-testid="tester-response"]').exists()).toBe(true);

    await wrapper.setProps({ prompt: byId("getPet") });
    expect(wrapper.find('[data-testid="tester-response"]').exists()).toBe(false);
    expect((wrapper.get('[data-testid="tester-url"]').element as HTMLInputElement).value).toBe(
      "https://petstore.example.com/v1/pets/42"
    );
  });
});
