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

  it("uses the request manager by default and renders its response", async () => {
    const fetchMock = mockFetch(
      JSON.stringify({
        execution: {
          statusCode: 201,
          responseBody: '{"id":42}',
          responseHeaders: '{"Content-Type":["application/json"]}',
        },
      })
    );
    const wrapper = mount(ApiTester, { props: { prompt: byId("createPet"), serverId: 7 } });
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(fetchMock.mock.calls[0][0]).toBe("/api/requests");
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toMatchObject({
      serverId: 7,
      method: "POST",
      sync: true,
      urlOverride: byId("createPet")?.url,
    });
    expect(wrapper.get('[data-testid="tester-status"]').text()).toBe("201");
    expect(JSON.parse(wrapper.get('[data-testid="tester-response-body"]').text())).toEqual({ id: 42 });
  });

  it.each([
    [503, "Database not available", "Database not available"],
    [200, JSON.stringify({ execution: { error: "connection refused" } }), "connection refused"],
  ])("shows request manager failures (%s)", async (status, body, message) => {
    mockFetch(body, { status });
    const wrapper = mount(ApiTester, { props: { prompt: byId("listPets"), serverId: 7 } });
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(wrapper.get('[data-testid="tester-error"]').text()).toContain(message);
    expect(wrapper.find('[data-testid="tester-response"]').exists()).toBe(false);
  });

  it("requires a server rather than silently sending directly", async () => {
    const fetchMock = mockFetch("{}");
    const wrapper = mount(ApiTester, { props: { prompt: byId("listPets") } });
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(wrapper.get('[data-testid="tester-error"]').text()).toContain("Select a server");
  });

  it("shows parsed variables and encodes their edited values in the request", async () => {
    const prompt = generateSamplePrompts(
      {
        openapi: "3.0.0",
        paths: {
          "/pets/{petId}": {
            get: {
              parameters: [
                {
                  name: "petId",
                  in: "path",
                  required: true,
                  description: "Pet identifier",
                  schema: { type: "string", default: "rex" },
                },
                { name: "search", in: "query", schema: { type: "string", default: "dogs" } },
              ],
              responses: {},
            },
          },
        },
      },
      "https://example.com/v1"
    )[0];
    const fetchMock = mockFetch("{}");
    const wrapper = mount(ApiTester, { props: { prompt, useRequestManager: false } });
    expect(wrapper.get('[data-testid="tester-variables"]').text()).toContain("Pet identifier");
    expect(wrapper.get('[data-testid="tester-variables"]').text()).toContain("path · string · required");
    expect(wrapper.get('[data-testid="variable-path-petId"]').element).toHaveProperty("value", "rex");
    await wrapper.get('[data-testid="variable-path-petId"]').setValue("a/b");
    await wrapper.get('[data-testid="variable-query-search"]').setValue("dogs & cats");
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(fetchMock.mock.calls[0][0]).toBe("https://example.com/v1/pets/a%2Fb?search=dogs%20%26%20cats");
    await wrapper.get('[data-testid="variable-query-search"]').setValue("");
    expect(wrapper.get('[data-testid="tester-url"]').element).toHaveProperty(
      "value",
      "https://example.com/v1/pets/a%2Fb"
    );
  });

  it("saves the edited method, URL, headers and body as a sample query", async () => {
    const fetchMock = mockFetch('{"id":12}');
    const wrapper = mount(ApiTester, { props: { prompt: byId("createPet"), serverId: 7 } });
    await wrapper.get('[data-testid="sample-name"]').setValue("My pet");
    await wrapper.get('[data-testid="tester-url"]').setValue("https://example.com/pets");
    await wrapper.get('[data-testid="tester-headers"]').setValue("Content-Type: application/json\nX-Test: yes");
    await wrapper.get('[data-testid="tester-body"]').setValue('{"name":"Fido"}');
    await wrapper.findAll("form")[1].trigger("submit");
    await flushPromises();
    expect(fetchMock.mock.calls[0][0]).toBe("/api/samples/");
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toMatchObject({
      name: "My pet",
      serverId: 7,
      method: "POST",
      urlOverride: "https://example.com/pets",
      headers: { "Content-Type": "application/json", "X-Test": "yes" },
      requestData: '{"name":"Fido"}',
      openapiOperation: "POST /pets",
    });
    expect(wrapper.get('[data-testid="sample-saved"]').text()).toContain("saved");
  });

  it("saves server-relative paths so samples can run against another server", async () => {
    const fetchMock = mockFetch('{"id":12}');
    const wrapper = mount(ApiTester, {
      props: {
        prompt: byId("getPet"),
        serverId: 7,
        baseUrl: "https://example.com/v1",
      },
    });
    await wrapper.get('[data-testid="tester-url"]').setValue("https://example.com/v1/pets/42?include=owner");
    await wrapper.findAll("form")[1].trigger("submit");
    await flushPromises();
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toMatchObject({
      serverId: 7,
      method: "GET",
      urlOverride: "/v1/pets/42?include=owner",
      requestData: "",
    });
  });

  it("preserves explicit URLs on another host when saving", async () => {
    const fetchMock = mockFetch('{"id":12}');
    const wrapper = mount(ApiTester, {
      props: {
        prompt: byId("getPet"),
        serverId: 7,
        baseUrl: "https://example.com/v1",
      },
    });
    await wrapper.get('[data-testid="tester-url"]').setValue("https://other.example.com/pets/42");
    await wrapper.findAll("form")[1].trigger("submit");
    await flushPromises();
    expect(JSON.parse(fetchMock.mock.calls[0][1].body).urlOverride).toBe("https://other.example.com/pets/42");
  });

  it("does not turn a double-slash path into a different host", async () => {
    const fetchMock = mockFetch('{"id":12}');
    const wrapper = mount(ApiTester, {
      props: {
        prompt: byId("getPet"),
        serverId: 7,
        baseUrl: "https://example.com",
      },
    });
    await wrapper.get('[data-testid="tester-url"]').setValue("https://example.com//other.example.com/pets");
    await wrapper.findAll("form")[1].trigger("submit");
    await flushPromises();
    expect(JSON.parse(fetchMock.mock.calls[0][1].body).urlOverride).toBe("https://example.com//other.example.com/pets");
  });

  it("shows a save failure without claiming success", async () => {
    mockFetch("Cannot save", { status: 500 });
    const wrapper = mount(ApiTester, { props: { prompt: byId("getPet"), serverId: 7 } });
    await wrapper.findAll("form")[1].trigger("submit");
    await flushPromises();
    expect(wrapper.get('[data-testid="sample-error"]').text()).toContain("Cannot save");
    expect(wrapper.find('[data-testid="sample-saved"]').exists()).toBe(false);
  });

  it("does not save with a missing required variable", async () => {
    const fetchMock = mockFetch("{}");
    const wrapper = mount(ApiTester, { props: { prompt: byId("getPet"), serverId: 7 } });
    await wrapper.get('[data-testid="variable-path-petId"]').setValue("");
    await wrapper.findAll("form")[1].trigger("submit");
    await flushPromises();
    expect(fetchMock).not.toHaveBeenCalled();
    expect(wrapper.get('[data-testid="sample-error"]').text()).toContain("required variables");
  });

  it("prefills the request from the prompt", () => {
    const wrapper = mount(ApiTester, { props: { useRequestManager: false, prompt: byId("placeOrder") } });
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
    const wrapper = mount(ApiTester, { props: { useRequestManager: false, prompt: byId("getPet") } });
    expect(wrapper.find('[data-testid="tester-body"]').exists()).toBe(false);
  });

  it("sends the edited request and renders a JSON response", async () => {
    const fetchMock = mockFetch('{"id":42,"name":"Rex"}', {
      status: 201,
      statusText: "Created",
      headers: { "content-type": "application/json" },
    });
    const wrapper = mount(ApiTester, { props: { useRequestManager: false, prompt: byId("createPet") } });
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
    const wrapper = mount(ApiTester, { props: { useRequestManager: false, prompt: byId("getPet") } });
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
    const wrapper = mount(ApiTester, { props: { useRequestManager: false, prompt: byId("listPets") } });
    await wrapper.get("form").trigger("submit");
    await flushPromises();
    expect(wrapper.get('[data-testid="tester-error"]').text()).toContain("Failed to fetch");
    expect(wrapper.get('[data-testid="tester-error"]').text()).toContain("CORS");
  });

  it("resets when a different endpoint is selected", async () => {
    mockFetch("{}", { status: 200, headers: { "content-type": "application/json" } });
    const wrapper = mount(ApiTester, { props: { useRequestManager: false, prompt: byId("listPets") } });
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
