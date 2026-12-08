import { describe, expect, it } from "vitest";
import { mount } from "@vue/test-utils";
import EndpointNavigator from "../EndpointNavigator.vue";
import { parseOpenAPISpec } from "@/utils/openapi";
import { SAMPLE_OPENAPI_SPEC } from "@/utils/openapi-sample";

const { endpoints } = parseOpenAPISpec(SAMPLE_OPENAPI_SPEC);

describe("EndpointNavigator", () => {
  it("renders endpoints grouped by tag", () => {
    const wrapper = mount(EndpointNavigator, { props: { endpoints } });
    const groups = wrapper.findAll('[data-testid="endpoint-group"]');
    expect(groups.map((g) => g.find(".endpoint-group-name").text())).toEqual(["pets", "store", "Untagged"]);
    expect(wrapper.findAll('[data-testid="endpoint-item"]')).toHaveLength(endpoints.length);
    expect(wrapper.get('[data-testid="endpoint-count"]').text()).toBe("6 of 6 endpoints");
  });

  it("emits select with the clicked endpoint and highlights the selected key", async () => {
    const wrapper = mount(EndpointNavigator, { props: { endpoints, selectedKey: "POST /store/orders" } });
    const items = wrapper.findAll('[data-testid="endpoint-item"]');
    const selected = items.filter((i) => i.classes("selected"));
    expect(selected).toHaveLength(1);
    expect(selected[0].text()).toContain("/store/orders");

    await items[1].trigger("click");
    expect(wrapper.emitted("select")?.[0][0]).toMatchObject({ method: "post", path: "/pets" });
  });

  it("filters by search text and method", async () => {
    const wrapper = mount(EndpointNavigator, { props: { endpoints } });
    await wrapper.get('[data-testid="endpoint-search"]').setValue("pet");
    expect(wrapper.findAll('[data-testid="endpoint-item"]')).toHaveLength(4);

    await wrapper.get('[data-testid="endpoint-method-filter"]').setValue("get");
    const items = wrapper.findAll('[data-testid="endpoint-item"]');
    expect(items.map((i) => i.find(".endpoint-path").text())).toEqual(["/pets", "/pets/{petId}"]);

    await wrapper.get('[data-testid="endpoint-search"]').setValue("nothing-matches");
    expect(wrapper.get('[data-testid="endpoint-empty"]').text()).toContain("No endpoints match");
  });

  it("only offers methods used by the spec", () => {
    const wrapper = mount(EndpointNavigator, { props: { endpoints } });
    const options = wrapper.findAll('[data-testid="endpoint-method-filter"] option').map((o) => o.text());
    expect(options).toEqual(["All", "GET", "POST", "DELETE"]);
  });

  it("collapses and expands a tag group", async () => {
    const wrapper = mount(EndpointNavigator, { props: { endpoints } });
    const header = wrapper.get(".endpoint-group-header");
    await header.trigger("click");
    expect(header.attributes("aria-expanded")).toBe("false");
    expect(wrapper.findAll(".endpoint-list")[0].attributes("style")).toContain("display: none");
    await header.trigger("click");
    expect(header.attributes("aria-expanded")).toBe("true");
  });

  it("marks deprecated endpoints and shows an empty state", () => {
    const wrapper = mount(EndpointNavigator, { props: { endpoints } });
    expect(wrapper.findAll(".endpoint-item.deprecated")).toHaveLength(1);
    const empty = mount(EndpointNavigator, { props: { endpoints: [] } });
    expect(empty.get('[data-testid="endpoint-empty"]').text()).toContain("No endpoints found");
  });
});
