/** Small OpenAPI 3 document used by the "Load example" button on the OpenAPI page. */
export const SAMPLE_OPENAPI_SPEC = {
  openapi: "3.0.3",
  info: { title: "Petstore", version: "1.0.0" },
  servers: [{ url: "https://petstore.example.com/v1" }],
  paths: {
    "/pets": {
      get: {
        operationId: "listPets",
        summary: "List pets",
        tags: ["pets"],
        parameters: [
          { name: "limit", in: "query", schema: { type: "integer" }, description: "Maximum number of pets to return" },
          { name: "status", in: "query", schema: { type: "string", enum: ["available", "pending", "sold"] } },
        ],
        responses: {
          "200": {
            description: "A list of pets",
            content: { "application/json": { schema: { type: "array", items: { $ref: "#/components/schemas/Pet" } } } },
          },
        },
      },
      post: {
        operationId: "createPet",
        summary: "Create a pet",
        tags: ["pets"],
        requestBody: {
          required: true,
          content: { "application/json": { schema: { $ref: "#/components/schemas/NewPet" } } },
        },
        responses: {
          "201": {
            description: "The created pet",
            content: { "application/json": { schema: { $ref: "#/components/schemas/Pet" } } },
          },
        },
      },
    },
    "/pets/{petId}": {
      parameters: [{ name: "petId", in: "path", required: true, schema: { type: "integer", example: 42 } }],
      get: {
        operationId: "getPet",
        summary: "Get a pet by ID",
        tags: ["pets"],
        responses: {
          "200": {
            description: "A pet",
            content: { "application/json": { schema: { $ref: "#/components/schemas/Pet" } } },
          },
          "404": { description: "Pet not found" },
        },
      },
      delete: {
        operationId: "deletePet",
        summary: "Delete a pet",
        tags: ["pets"],
        deprecated: true,
        responses: { "204": { description: "Deleted" } },
      },
    },
    "/store/orders": {
      post: {
        operationId: "placeOrder",
        summary: "Place an order",
        tags: ["store"],
        parameters: [{ name: "X-Request-ID", in: "header", schema: { type: "string", format: "uuid" } }],
        requestBody: {
          content: {
            "application/json": {
              schema: {
                type: "object",
                required: ["petId"],
                properties: {
                  petId: { type: "integer", example: 42 },
                  quantity: { type: "integer", minimum: 1 },
                  shipDate: { type: "string", format: "date-time" },
                },
              },
            },
          },
        },
        responses: { "200": { description: "Order placed" } },
      },
    },
    "/health": {
      get: { summary: "Health check", responses: { "200": { description: "OK" } } },
    },
  },
  components: {
    schemas: {
      NewPet: {
        type: "object",
        required: ["name"],
        properties: {
          name: { type: "string", example: "Rex" },
          tag: { type: "string", example: "dog" },
        },
      },
      Pet: {
        allOf: [
          { $ref: "#/components/schemas/NewPet" },
          { type: "object", required: ["id"], properties: { id: { type: "integer", example: 42 } } },
        ],
      },
    },
  },
};
