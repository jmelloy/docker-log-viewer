package openapi

import (
	"encoding/json"
	"strings"
	"testing"
)

const petstoreJSON = `{
  "openapi": "3.0.3",
  "info": {"title": "Petstore", "version": "1.2.3"},
  "servers": [{"url": "https://{env}.example.com/v1/", "variables": {"env": {"default": "api"}}}],
  "paths": {
    "/pets": {
      "get": {
        "operationId": "listPets",
        "summary": "List all pets",
        "tags": ["pets"],
        "parameters": [
          {"name": "limit", "in": "query", "schema": {"type": "integer"}},
          {"name": "status", "in": "query", "required": true, "schema": {"type": "string", "enum": ["available", "sold"]}},
          {"name": "X-Trace", "in": "header", "schema": {"type": "string"}}
        ],
        "responses": {"200": {"description": "A list of pets", "content": {"application/json": {"schema": {"type": "array", "items": {"$ref": "#/components/schemas/Pet"}}}}}}
      },
      "post": {
        "operationId": "createPet",
        "summary": "Create a pet",
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/NewPet"}}}},
        "responses": {"201": {"description": "Created"}}
      }
    },
    "/pets/{petId}": {
      "parameters": [{"$ref": "#/components/parameters/PetId"}],
      "get": {
        "operationId": "getPet",
        "summary": "Get a pet",
        "parameters": [{"name": "Authorization", "in": "header", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"$ref": "#/components/responses/PetResponse"}}
      },
      "delete": {"deprecated": true, "responses": {"204": {"description": "Deleted"}}}
    }
  },
  "components": {
    "parameters": {"PetId": {"name": "petId", "in": "path", "required": true, "schema": {"type": "integer", "example": 42}}},
    "responses": {"PetResponse": {"description": "A pet", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Pet"}}}}},
    "schemas": {
      "NewPet": {"type": "object", "required": ["name"], "properties": {"name": {"type": "string", "example": "Rex"}, "tag": {"type": "string"}}},
      "Pet": {"allOf": [{"$ref": "#/components/schemas/NewPet"}, {"type": "object", "properties": {"id": {"type": "integer", "format": "int64"}, "parent": {"$ref": "#/components/schemas/Pet"}}}]}
    }
  }
}`

func mustParse(t *testing.T, doc string) *Spec {
	t.Helper()
	spec, err := Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestParseOpenAPI3(t *testing.T) {
	spec := mustParse(t, petstoreJSON)
	if spec.Title != "Petstore" || spec.Version != "1.2.3" || spec.SpecVersion != "3.0.3" {
		t.Fatalf("bad info: %+v", spec)
	}
	if spec.BaseURL != "https://api.example.com/v1" {
		t.Fatalf("server variables not substituted: %q", spec.BaseURL)
	}
	var ops []string
	for _, e := range spec.Endpoints {
		ops = append(ops, e.Operation())
	}
	if got := strings.Join(ops, ","); got != "GET /pets,POST /pets,GET /pets/{petId},DELETE /pets/{petId}" {
		t.Fatalf("endpoints not in document order: %s", got)
	}

	get, ok := spec.FindEndpoint("get /pets/{petId}")
	if !ok || get.OperationID != "getPet" {
		t.Fatal("FindEndpoint by method+path failed")
	}
	if len(get.PathParameters) != 1 || get.PathParameters[0].Example != float64(42) || !get.PathParameters[0].Required {
		t.Fatalf("shared $ref path parameter not resolved: %+v", get.PathParameters)
	}
	pet, ok := get.Responses[0].Example.(map[string]any)
	if !ok || pet["name"] != "Rex" || pet["id"] != 1 || pet["parent"] != nil {
		t.Fatalf("allOf / recursive example wrong: %#v", get.Responses[0].Example)
	}

	list, _ := spec.FindEndpoint("listPets")
	if list.QueryParameters[0].Example != 10 {
		t.Fatalf("limit should get friendly example, got %v", list.QueryParameters[0].Example)
	}
	if list.QueryParameters[1].Example != "available" {
		t.Fatalf("enum example: %v", list.QueryParameters[1].Example)
	}
	create, _ := spec.FindEndpoint("POST /pets")
	if create.RequestBody == nil || !create.RequestBody.Required || create.RequestBody.ContentType != "application/json" {
		t.Fatalf("request body: %+v", create.RequestBody)
	}
	if body := create.RequestBody.Example.(map[string]any); body["name"] != "Rex" || body["tag"] != "string" {
		t.Fatalf("body example: %#v", body)
	}
	del, _ := spec.FindEndpoint("DELETE /pets/{petId}")
	if !del.Deprecated {
		t.Fatal("deprecated flag lost")
	}
	if _, ok := spec.FindEndpoint("PATCH /pets"); ok {
		t.Fatal("found nonexistent endpoint")
	}
}

func TestParseSwagger2YAML(t *testing.T) {
	spec := mustParse(t, `
swagger: "2.0"
info: {title: Legacy, version: "1"}
host: legacy.example.com
basePath: /api
schemes: [http]
consumes: [application/json]
paths:
  /users/{id}:
    put:
      parameters:
        - {name: id, in: path, type: string, format: uuid}
        - name: body
          in: body
          required: true
          schema: {$ref: "#/definitions/User"}
      responses:
        "200": {description: OK, schema: {$ref: "#/definitions/User"}}
  /upload:
    post:
      parameters:
        - {name: file, in: formData, type: file, required: true}
        - {name: note, in: formData, type: string}
      responses: {"200": {description: OK}}
definitions:
  User: {type: object, properties: {email: {type: string, format: email}, age: {type: integer, minimum: 18}}}
`)
	if spec.BaseURL != "http://legacy.example.com/api" || spec.SpecVersion != "2.0" {
		t.Fatalf("bad swagger base URL: %+v", spec)
	}
	put, ok := spec.FindEndpoint("PUT /users/{id}")
	if !ok {
		t.Fatal("PUT endpoint missing")
	}
	if put.PathParameters[0].Example != "123e4567-e89b-12d3-a456-426614174000" {
		t.Fatalf("uuid example: %v", put.PathParameters[0].Example)
	}
	body := put.RequestBody.Example.(map[string]any)
	if body["email"] != "user@example.com" || body["age"] != float64(18) {
		t.Fatalf("body example: %#v", body)
	}
	if put.Responses[0].ContentType != "application/json" || put.Responses[0].Example == nil {
		t.Fatalf("swagger response: %+v", put.Responses[0])
	}
	upload, _ := spec.FindEndpoint("POST /upload")
	if upload.RequestBody.ContentType != "multipart/form-data" || !upload.RequestBody.Required {
		t.Fatalf("formData body: %+v", upload.RequestBody)
	}
}

func TestParseErrors(t *testing.T) {
	for name, doc := range map[string]string{
		"empty":      "",
		"not object": "[1,2]",
		"bad json":   "{",
		"no version": `{"paths": {}}`,
		"bad paths":  `{"openapi": "3.0.0", "paths": []}`,
		"bad yaml":   "openapi: [",
	} {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestGenerateSamplePrompt(t *testing.T) {
	spec := mustParse(t, petstoreJSON)
	list, _ := spec.FindEndpoint("listPets")
	prompt := GenerateSamplePrompt(*list, spec.BaseURL)
	if prompt.Title != "List all pets" || prompt.Operation != "GET /pets" {
		t.Fatalf("title: %+v", prompt)
	}
	if prompt.URL != "https://api.example.com/v1/pets?limit=10&status=available" {
		t.Fatalf("url: %s", prompt.URL)
	}
	for _, want := range []string{
		"Call GET /pets to list all pets.",
		"Query parameters:",
		"  - limit=10 (integer, optional)",
		"  - status=available (string, required)",
		"Headers:",
		"Expected response: 200 A list of pets",
		"curl -X GET 'https://api.example.com/v1/pets?limit=10&status=available'",
		"-H 'X-Trace: string'",
	} {
		if !strings.Contains(prompt.Prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt.Prompt)
		}
	}

	create, _ := spec.FindEndpoint("createPet")
	prompt = GenerateSamplePrompt(*create, "")
	if !strings.Contains(prompt.Curl, `-d '{"name":"Rex","tag":"string"}'`) || !strings.Contains(prompt.Prompt, "Request body (application/json, required):") {
		t.Fatalf("body prompt:\n%s", prompt.Prompt)
	}
	del, _ := spec.FindEndpoint("DELETE /pets/{petId}")
	prompt = GenerateSamplePrompt(*del, "")
	if prompt.Title != "DELETE /pets/{petId}" || !strings.Contains(prompt.Prompt, "deprecated") {
		t.Fatalf("deprecated prompt: %+v", prompt)
	}
	if got := len(GenerateSamplePrompts(spec)); got != 4 {
		t.Fatalf("expected 4 prompts, got %d", got)
	}
}

func TestBuildRequest(t *testing.T) {
	spec := mustParse(t, petstoreJSON)
	list, _ := spec.FindEndpoint("listPets")

	req, err := BuildRequest(*list, spec.BaseURL, RequestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "GET" || req.Path != "/v1/pets?status=available" || req.URL != "https://api.example.com/v1/pets?status=available" || req.Body != "" || req.Headers != nil {
		t.Fatalf("default request should only include required params: %+v", req)
	}

	req, err = BuildRequest(*list, spec.BaseURL, RequestOptions{IncludeOptional: true, Query: map[string]string{"status": "sold out", "extra": "1"}, Headers: map[string]string{"X-Custom": "yes"}})
	if err != nil {
		t.Fatal(err)
	}
	if req.Path != "/v1/pets?limit=10&status=sold%20out&extra=1" || req.Headers["X-Trace"] != "string" || req.Headers["X-Custom"] != "yes" {
		t.Fatalf("overrides: %+v", req)
	}

	get, _ := spec.FindEndpoint("getPet")
	req, err = BuildRequest(*get, "", RequestOptions{PathParams: map[string]string{"petId": "a/b"}})
	if err != nil {
		t.Fatal(err)
	}
	if req.Path != "/pets/a%2Fb" || req.Headers != nil {
		t.Fatalf("path param / reserved header handling: %+v", req)
	}
	if _, err := BuildRequest(*get, "", RequestOptions{PathParams: map[string]string{"nope": "1"}}); err == nil {
		t.Fatal("expected unknown path parameter error")
	}
	if _, err := BuildRequest(*get, "", RequestOptions{PathParams: map[string]string{"petId": ""}}); err == nil {
		t.Fatal("expected empty path parameter error")
	}

	create, _ := spec.FindEndpoint("createPet")
	req, err = BuildRequest(*create, "/base", RequestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "POST" || req.Path != "/base/pets" || req.Headers["Content-Type"] != "application/json" {
		t.Fatalf("post request: %+v", req)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(req.Body), &body); err != nil || body["name"] != "Rex" {
		t.Fatalf("generated body %q: %v", req.Body, err)
	}
	req, err = BuildRequest(*create, "", RequestOptions{Body: json.RawMessage(`{"name":"Fido"}`)})
	if err != nil || req.Body != `{"name":"Fido"}` {
		t.Fatalf("body override: %+v %v", req, err)
	}
	if _, err := BuildRequest(*create, "", RequestOptions{Body: json.RawMessage(`{bad`)}); err == nil {
		t.Fatal("expected invalid body error")
	}
}

func TestBuildRequestFormBody(t *testing.T) {
	spec := mustParse(t, `{"swagger":"2.0","paths":{"/login":{"post":{"parameters":[
		{"name":"user","in":"formData","type":"string","required":true},
		{"name":"remember","in":"formData","type":"boolean"}],"responses":{}}}}}`)
	login, _ := spec.FindEndpoint("POST /login")
	req, err := BuildRequest(*login, "", RequestOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if req.ContentType != "application/x-www-form-urlencoded" || req.Body != "remember=true&user=string" {
		t.Fatalf("form body: %+v", req)
	}
	req, err = BuildRequest(*login, "", RequestOptions{Body: json.RawMessage(`"user=raw"`)})
	if err != nil || req.Body != "user=raw" {
		t.Fatalf("raw form body: %+v %v", req, err)
	}
}
