package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"docker-log-parser/pkg/logstore"
	"docker-log-parser/pkg/store"
	"docker-log-parser/pkg/utils"

	"github.com/gorilla/mux"
)

const testPetstore = `{
  "openapi": "3.0.0",
  "info": {"title": "Petstore", "version": "1.0"},
  "servers": [{"url": "https://petstore.example.com/v1"}],
  "paths": {
    "/pets": {
      "get": {
        "operationId": "listPets", "summary": "List pets",
        "parameters": [
          {"name": "limit", "in": "query", "schema": {"type": "integer"}},
          {"name": "status", "in": "query", "required": true, "schema": {"type": "string", "enum": ["available"]}}
        ],
        "responses": {"200": {"description": "OK"}}
      },
      "post": {
        "operationId": "createPet", "summary": "Create a pet",
        "parameters": [{"name": "X-Tenant", "in": "header", "required": true, "schema": {"type": "string", "example": "acme"}}],
        "requestBody": {"required": true, "content": {"application/json": {"schema": {"type": "object", "properties": {"name": {"type": "string", "example": "Rex"}}}}}},
        "responses": {"201": {"description": "Created"}}
      }
    },
    "/pets/{petId}": {
      "delete": {
        "operationId": "deletePet",
        "parameters": [{"name": "petId", "in": "path", "required": true, "schema": {"type": "integer", "example": 7}}],
        "responses": {"204": {"description": "Deleted"}}
      }
    }
  }
}`

const testPetstoreYAML = `
openapi: 3.0.0
info: {title: YAML Pets, version: "2"}
paths:
  /health:
    get:
      responses: {"200": {description: OK}}
`

// newReachableServer starts a test server reachable by the request pipeline.
// Inside Docker, localhost URLs are rewritten to host.docker.internal, so bind
// to a non-loopback interface address instead.
func newReachableServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	if utils.IsRunningInDocker() {
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, addr := range addrs {
				ipNet, ok := addr.(*net.IPNet)
				if !ok || ipNet.IP.IsLoopback() || ipNet.IP.IsLinkLocalUnicast() || ipNet.IP.To4() == nil {
					continue
				}
				if listener, err := net.Listen("tcp", ipNet.IP.String()+":0"); err == nil {
					server.Listener.Close()
					server.Listener = listener
					break
				}
			}
		}
	}
	server.Start()
	t.Cleanup(server.Close)
	return server
}

type capturedRequest struct {
	Method, URI, Body, ContentType, Tenant, RequestID string
}

type openAPITestEnv struct {
	t        *testing.T
	db       *store.Store
	router   *mux.Router
	target   *httptest.Server
	serverID int64
	mu       sync.Mutex
	captured []capturedRequest
}

func newOpenAPITestEnv(t *testing.T) *openAPITestEnv {
	t.Helper()
	db, err := store.NewStore(filepath.Join(t.TempDir(), "openapi.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	env := &openAPITestEnv{t: t, db: db}
	env.target = newReachableServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		env.mu.Lock()
		env.captured = append(env.captured, capturedRequest{
			Method: r.Method, URI: r.URL.RequestURI(), Body: string(body),
			ContentType: r.Header.Get("Content-Type"), Tenant: r.Header.Get("X-Tenant"), RequestID: r.Header.Get("X-Request-Id"),
		})
		env.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, "%s %s", r.Method, r.URL.RequestURI())
	}))
	env.serverID, err = db.CreateServer(&store.Server{Name: "pets", URL: env.target.URL + "/graphql"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ctrl := NewController(nil, logstore.NewLogStore(100, time.Hour), db, ctx, cancel, nil)
	r := mux.NewRouter()
	r.HandleFunc("/api/requests", ctrl.HandleCreateRequest).Methods("POST")
	r.HandleFunc("/api/requests/openapi/parse", ctrl.HandleParseOpenAPISpec).Methods("POST")
	r.HandleFunc("/api/requests/openapi/specs", ctrl.HandleListOpenAPISpecs).Methods("GET")
	r.HandleFunc("/api/requests/openapi/specs", ctrl.HandleCreateOpenAPISpec).Methods("POST")
	r.HandleFunc("/api/requests/openapi/specs/{id}", ctrl.HandleGetOpenAPISpec).Methods("GET")
	r.HandleFunc("/api/requests/openapi/specs/{id}", ctrl.HandleUpdateOpenAPISpec).Methods("PUT")
	r.HandleFunc("/api/requests/openapi/specs/{id}", ctrl.HandleDeleteOpenAPISpec).Methods("DELETE")
	r.HandleFunc("/api/requests/openapi/specs/{id}/generate", ctrl.HandleGenerateOpenAPIRequest).Methods("POST")
	r.HandleFunc("/api/requests/openapi/specs/{id}/requests", ctrl.HandleListOpenAPISpecRequests).Methods("GET")
	r.HandleFunc("/api/requests/{id}/openapi", ctrl.HandleLinkRequestOpenAPI).Methods("PUT")
	r.HandleFunc("/api/requests/{id}", ctrl.HandleGetRequestDetail).Methods("GET")
	r.HandleFunc("/api/samples/", ctrl.HandleCreateSampleQuery).Methods("POST")
	env.router = r
	return env
}

func (e *openAPITestEnv) call(method, path, contentType string, body io.Reader, status int) []byte {
	e.t.Helper()
	req := httptest.NewRequest(method, path, body)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	if w.Code != status {
		e.t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body.String())
	}
	return w.Body.Bytes()
}

func (e *openAPITestEnv) callJSON(method, path string, payload any, status int, out any) {
	e.t.Helper()
	var body io.Reader
	switch p := payload.(type) {
	case nil:
	case string:
		body = strings.NewReader(p)
	default:
		data, err := json.Marshal(p)
		if err != nil {
			e.t.Fatal(err)
		}
		body = bytes.NewReader(data)
	}
	data := e.call(method, path, "application/json", body, status)
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			e.t.Fatalf("decode %s: %v: %s", data, err, path)
		}
	}
}

func (e *openAPITestEnv) lastCaptured() capturedRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.captured) == 0 {
		e.t.Fatal("target server received no request")
	}
	return e.captured[len(e.captured)-1]
}

type specDetail struct {
	store.OpenAPISpec
	EffectiveBaseURL string `json:"effectiveBaseUrl"`
	Endpoints        []struct {
		Operation string `json:"operation"`
		Prompt    struct {
			Title, Prompt, URL, Curl string
		} `json:"prompt"`
	} `json:"endpoints"`
}

func TestOpenAPIParseEndpoint(t *testing.T) {
	env := newOpenAPITestEnv(t)
	var parsed struct {
		Title     string `json:"title"`
		BaseURL   string `json:"baseUrl"`
		Endpoints []struct {
			Operation string `json:"operation"`
			Prompt    struct{ URL, Prompt string }
		} `json:"endpoints"`
	}
	env.callJSON("POST", "/api/requests/openapi/parse", testPetstore, http.StatusOK, &parsed)
	if parsed.Title != "Petstore" || parsed.BaseURL != "https://petstore.example.com/v1" || len(parsed.Endpoints) != 3 {
		t.Fatalf("parse result: %+v", parsed)
	}
	if parsed.Endpoints[0].Operation != "GET /pets" || parsed.Endpoints[0].Prompt.URL != "https://petstore.example.com/v1/pets?limit=10&status=available" {
		t.Fatalf("first endpoint: %+v", parsed.Endpoints[0])
	}

	data := env.call("POST", "/api/requests/openapi/parse?baseUrl=http://override", "application/yaml", strings.NewReader(testPetstoreYAML), http.StatusOK)
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Title != "YAML Pets" || len(parsed.Endpoints) != 1 || parsed.Endpoints[0].Prompt.URL != "http://override/health" {
		t.Fatalf("yaml parse: %+v", parsed)
	}

	env.callJSON("POST", "/api/requests/openapi/parse", map[string]any{"spec": testPetstoreYAML}, http.StatusOK, &parsed)
	if parsed.Title != "YAML Pets" {
		t.Fatalf("envelope parse: %+v", parsed)
	}
	env.callJSON("POST", "/api/requests/openapi/parse", `{"name": "no spec"}`, http.StatusBadRequest, nil)
	env.callJSON("POST", "/api/requests/openapi/parse", `{"openapi": "3.0.0", "paths": []}`, http.StatusBadRequest, nil)
}

func TestOpenAPISpecCRUD(t *testing.T) {
	env := newOpenAPITestEnv(t)

	// JSON envelope with an embedded spec object, linked to a server.
	var created specDetail
	env.callJSON("POST", "/api/requests/openapi/specs", fmt.Sprintf(`{"name": "Pets API", "serverId": %d, "spec": %s}`, env.serverID, testPetstore), http.StatusCreated, &created)
	if created.ID == 0 || created.Name != "Pets API" || created.Title != "Petstore" || created.EndpointCount != 3 || created.ServerID == nil || created.RawSpec == "" {
		t.Fatalf("created spec: %+v", created.OpenAPISpec)
	}
	wantBase := env.target.URL + "/v1"
	if created.EffectiveBaseURL != wantBase || len(created.Endpoints) != 3 || !strings.Contains(created.Endpoints[1].Prompt.Curl, wantBase+"/pets") {
		t.Fatalf("effective base / prompts: %q %+v", created.EffectiveBaseURL, created.Endpoints)
	}

	// Multipart file upload; name defaults to the spec title.
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	file, _ := form.CreateFormFile("file", "pets.yaml")
	file.Write([]byte(testPetstoreYAML))
	form.Close()
	var uploaded specDetail
	if err := json.Unmarshal(env.call("POST", "/api/requests/openapi/specs", form.FormDataContentType(), &buf, http.StatusCreated), &uploaded); err != nil {
		t.Fatal(err)
	}
	if uploaded.Name != "YAML Pets" || uploaded.ServerID != nil || uploaded.EffectiveBaseURL != "" || uploaded.Endpoints[0].Operation != "GET /health" {
		t.Fatalf("multipart upload: %+v", uploaded)
	}

	// Raw document with metadata in the query string; url creates a server.
	var raw specDetail
	if err := json.Unmarshal(env.call("POST", "/api/requests/openapi/specs?name=Raw&url=https://raw.example.com/api", "application/json", strings.NewReader(testPetstore), http.StatusCreated), &raw); err != nil {
		t.Fatal(err)
	}
	if raw.Name != "Raw" || raw.Server == nil || raw.Server.URL != "https://raw.example.com/api" || raw.EffectiveBaseURL != "https://raw.example.com/v1" {
		t.Fatalf("raw upload: %+v", raw)
	}

	env.callJSON("POST", "/api/requests/openapi/specs", `{"spec": "not: [valid"}`, http.StatusBadRequest, nil)
	env.callJSON("POST", "/api/requests/openapi/specs", map[string]any{"serverId": 999, "spec": testPetstoreYAML}, http.StatusNotFound, nil)
	env.callJSON("POST", "/api/requests/openapi/specs", `{"serverId": "x", "spec": "{}"}`, http.StatusBadRequest, nil)

	var list []store.OpenAPISpec
	env.callJSON("GET", "/api/requests/openapi/specs", nil, http.StatusOK, &list)
	if len(list) != 3 {
		t.Fatalf("list: %+v", list)
	}
	for _, spec := range list {
		if spec.RawSpec != "" {
			t.Fatal("list should not include raw specs")
		}
	}

	// Rename and unlink the server; then replace the document.
	var updated specDetail
	path := fmt.Sprintf("/api/requests/openapi/specs/%d", created.ID)
	env.callJSON("PUT", path, `{"name": "Renamed", "serverId": null}`, http.StatusOK, &updated)
	if updated.Name != "Renamed" || updated.ServerID != nil || updated.EndpointCount != 3 || updated.EffectiveBaseURL != "https://petstore.example.com/v1" {
		t.Fatalf("update: %+v", updated.OpenAPISpec)
	}
	env.callJSON("PUT", path, map[string]any{"spec": testPetstoreYAML}, http.StatusOK, &updated)
	if updated.Name != "Renamed" || updated.Title != "YAML Pets" || updated.EndpointCount != 1 {
		t.Fatalf("replace document: %+v", updated.OpenAPISpec)
	}
	env.callJSON("PUT", path, map[string]any{"spec": "openapi: ["}, http.StatusBadRequest, nil)

	env.callJSON("GET", "/api/requests/openapi/specs/abc", nil, http.StatusBadRequest, nil)
	env.callJSON("GET", "/api/requests/openapi/specs/999", nil, http.StatusNotFound, nil)
	env.call("DELETE", path, "", nil, http.StatusNoContent)
	env.callJSON("GET", path, nil, http.StatusNotFound, nil)
}

func TestOpenAPIGenerateAndExecute(t *testing.T) {
	env := newOpenAPITestEnv(t)
	var spec specDetail
	env.callJSON("POST", "/api/requests/openapi/specs", fmt.Sprintf(`{"serverId": %d, "spec": %s}`, env.serverID, testPetstore), http.StatusCreated, &spec)
	generatePath := fmt.Sprintf("/api/requests/openapi/specs/%d/generate", spec.ID)

	// Generate only: returns a POST /api/requests payload, nothing is sent.
	var generated struct {
		Operation string             `json:"operation"`
		Request   createRequestInput `json:"request"`
		Prompt    struct{ Prompt string }
		Status    string `json:"status"`
	}
	env.callJSON("POST", generatePath, map[string]any{"operation": "listPets", "query": map[string]string{"limit": "5"}}, http.StatusOK, &generated)
	req := generated.Request
	if generated.Operation != "GET /pets" || req.Method != "GET" || req.URLOverride != "/v1/pets?limit=5&status=available" || req.RequestData != "" ||
		req.ServerID == nil || int64(*req.ServerID) != env.serverID || req.OpenAPISpecID == nil || *req.OpenAPISpecID != spec.ID || req.OpenAPIOperation != "GET /pets" ||
		!strings.Contains(req.SamplePrompt, "Call GET /pets to list pets.") || generated.Status != "" {
		t.Fatalf("generated payload: %+v", generated)
	}
	if len(env.captured) != 0 {
		t.Fatal("generate without execute must not send a request")
	}

	// The generated payload executes as-is through POST /api/requests.
	req.Sync = true
	var result struct {
		Status    string        `json:"status"`
		Execution store.Request `json:"execution"`
	}
	env.callJSON("POST", "/api/requests", req, http.StatusOK, &result)
	got := env.lastCaptured()
	if result.Status != "completed" || got.Method != "GET" || got.URI != "/v1/pets?limit=5&status=available" || got.Body != "" || got.ContentType != "" {
		t.Fatalf("executed GET: %+v %+v", result, got)
	}
	if result.Execution.Method != "GET" || result.Execution.OpenAPIOperation != "GET /pets" || result.Execution.StatusCode != http.StatusCreated {
		t.Fatalf("stored execution: %+v", result.Execution)
	}

	// Generate + save + execute in one call.
	var combined struct {
		SampleID  int64              `json:"sampleId"`
		Request   createRequestInput `json:"request"`
		Status    string             `json:"status"`
		Execution store.Request      `json:"execution"`
	}
	env.callJSON("POST", generatePath, map[string]any{
		"method": "post", "path": "/pets", "body": map[string]string{"name": "Fido"},
		"save": true, "execute": true, "sync": true,
	}, http.StatusOK, &combined)
	got = env.lastCaptured()
	if combined.Status != "completed" || got.Method != "POST" || got.URI != "/v1/pets" || got.Body != `{"name":"Fido"}` || got.Tenant != "acme" || got.ContentType != "application/json" || got.RequestID == "" {
		t.Fatalf("executed POST: %+v", got)
	}
	sample, err := env.db.GetSampleQuery(combined.SampleID)
	if err != nil || sample == nil {
		t.Fatalf("sample not saved: %v", err)
	}
	if sample.Name != "Create a pet" || sample.Method != "POST" || sample.URLOverride != "/v1/pets" || sample.OpenAPISpecID == nil || sample.OpenAPIOperation != "POST /pets" ||
		!strings.Contains(sample.SamplePrompt, "Request body (application/json, required)") || sample.Headers["X-Tenant"] != "acme" {
		t.Fatalf("saved sample: %+v", sample)
	}
	if combined.Execution.SampleID == nil || int64(*combined.Execution.SampleID) != combined.SampleID {
		t.Fatalf("execution not linked to saved sample: %+v", combined.Execution)
	}

	// Re-running the saved sample inherits its method and OpenAPI link.
	env.callJSON("POST", "/api/requests", map[string]any{"serverId": env.serverID, "sampleId": combined.SampleID, "requestData": `{"name":"Again"}`, "sync": true}, http.StatusOK, &result)
	got = env.lastCaptured()
	if got.Method != "POST" || got.URI != "/v1/pets" || result.Execution.OpenAPISpecID == nil || result.Execution.OpenAPIOperation != "POST /pets" || result.Execution.SamplePrompt == "" {
		t.Fatalf("sample re-run: %+v %+v", got, result.Execution)
	}

	// Path parameters and detail view.
	env.callJSON("POST", generatePath, map[string]any{"operation": "DELETE /pets/{petId}", "pathParams": map[string]string{"petId": "12"}, "execute": true, "sync": true}, http.StatusOK, &combined)
	if got = env.lastCaptured(); got.Method != "DELETE" || got.URI != "/v1/pets/12" {
		t.Fatalf("executed DELETE: %+v", got)
	}
	var detail store.RequestDetailResponse
	env.callJSON("GET", fmt.Sprintf("/api/requests/%d", combined.Execution.ID), nil, http.StatusOK, &detail)
	if detail.OpenAPISpec == nil || detail.OpenAPISpec.ID != spec.ID || detail.OpenAPISpec.RawSpec != "" || detail.Execution.Method != "DELETE" {
		t.Fatalf("request detail: %+v", detail)
	}

	var linked struct {
		Executions []store.Request     `json:"executions"`
		Samples    []store.SampleQuery `json:"samples"`
	}
	env.callJSON("GET", fmt.Sprintf("/api/requests/openapi/specs/%d/requests", spec.ID), nil, http.StatusOK, &linked)
	if len(linked.Executions) != 4 || len(linked.Samples) != 1 {
		t.Fatalf("linked requests: %d executions, %d samples", len(linked.Executions), len(linked.Samples))
	}

	// Errors.
	env.callJSON("POST", generatePath, `{}`, http.StatusBadRequest, nil)
	env.callJSON("POST", generatePath, `{"operation": "GET /nope"}`, http.StatusNotFound, nil)
	env.callJSON("POST", generatePath, `{"operation": "deletePet", "pathParams": {"bogus": "1"}}`, http.StatusBadRequest, nil)
	env.callJSON("POST", generatePath, `{"operation": "listPets", "serverId": 999}`, http.StatusNotFound, nil)
	env.callJSON("POST", "/api/requests/openapi/specs/999/generate", `{"operation": "listPets"}`, http.StatusNotFound, nil)

	var unlinked specDetail
	env.callJSON("POST", "/api/requests/openapi/specs", map[string]any{"spec": testPetstoreYAML}, http.StatusCreated, &unlinked)
	env.callJSON("POST", fmt.Sprintf("/api/requests/openapi/specs/%d/generate", unlinked.ID), `{"operation": "GET /health", "execute": true}`, http.StatusBadRequest, nil)
	env.callJSON("POST", fmt.Sprintf("/api/requests/openapi/specs/%d/generate", unlinked.ID), fmt.Sprintf(`{"operation": "GET /health", "serverId": %d, "execute": true, "sync": true}`, env.serverID), http.StatusOK, nil)
	if got = env.lastCaptured(); got.URI != "/health" || got.Method != "GET" {
		t.Fatalf("serverId override: %+v", got)
	}
}

func TestCreateRequestMethodValidation(t *testing.T) {
	env := newOpenAPITestEnv(t)
	// Legacy requests still require a body and default to POST.
	env.callJSON("POST", "/api/requests", map[string]any{"serverId": env.serverID}, http.StatusBadRequest, nil)
	var result struct {
		Execution store.Request `json:"execution"`
	}
	env.callJSON("POST", "/api/requests", map[string]any{"serverId": env.serverID, "requestData": "{}", "sync": true}, http.StatusOK, &result)
	if got := env.lastCaptured(); got.Method != "POST" || got.URI != "/graphql" || got.ContentType != "application/json" || result.Execution.Method != "" {
		t.Fatalf("legacy POST: %+v %+v", got, result.Execution)
	}
	env.callJSON("POST", "/api/requests", map[string]any{"serverId": env.serverID, "method": "head", "urlOverride": "/ping", "sync": true}, http.StatusOK, &result)
	if got := env.lastCaptured(); got.Method != "HEAD" || got.URI != "/ping" || result.Execution.Method != "HEAD" {
		t.Fatalf("HEAD: %+v", got)
	}
	env.callJSON("POST", "/api/requests", map[string]any{"serverId": env.serverID, "method": "CONNECT"}, http.StatusBadRequest, nil)
	env.callJSON("POST", "/api/requests", map[string]any{"serverId": env.serverID, "method": "GET", "openapiSpecId": 999}, http.StatusNotFound, nil)

	// Saved samples validate method and spec links.
	env.callJSON("POST", "/api/samples/", map[string]any{"name": "bad", "method": "BREW"}, http.StatusBadRequest, nil)
	env.callJSON("POST", "/api/samples/", map[string]any{"name": "bad", "openapiSpecId": 999}, http.StatusNotFound, nil)
	var saved struct {
		ID int64 `json:"id"`
	}
	env.callJSON("POST", "/api/samples/", map[string]any{"name": "get", "method": "get", "serverId": env.serverID, "urlOverride": "/items"}, http.StatusOK, &saved)
	if sample, _ := env.db.GetSampleQuery(saved.ID); sample == nil || sample.Method != "GET" {
		t.Fatalf("sample method not normalized: %+v", sample)
	}
	env.callJSON("POST", "/api/requests", map[string]any{"serverId": env.serverID, "sampleId": saved.ID, "sync": true}, http.StatusOK, nil)
	if got := env.lastCaptured(); got.Method != "GET" || got.URI != "/items" {
		t.Fatalf("sample GET: %+v", got)
	}
}

func TestLinkRequestToOpenAPI(t *testing.T) {
	env := newOpenAPITestEnv(t)
	var spec specDetail
	env.callJSON("POST", "/api/requests/openapi/specs", map[string]any{"spec": testPetstore, "serverId": env.serverID}, http.StatusCreated, &spec)
	id, err := env.db.CreateRequest(&store.Request{RequestIDHeader: "abc", RequestBody: "{}", ExecutedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/requests/%d/openapi", id)

	var linked store.Request
	env.callJSON("PUT", path, map[string]any{"openapiSpecId": spec.ID, "operation": "createPet"}, http.StatusOK, &linked)
	if linked.OpenAPISpecID == nil || *linked.OpenAPISpecID != spec.ID || linked.OpenAPIOperation != "POST /pets" || !strings.Contains(linked.SamplePrompt, env.target.URL+"/v1/pets") {
		t.Fatalf("link: %+v", linked)
	}
	env.callJSON("PUT", path, map[string]any{"openapiSpecId": spec.ID, "operation": "nope"}, http.StatusNotFound, nil)
	env.callJSON("PUT", path, map[string]any{"openapiSpecId": spec.ID}, http.StatusBadRequest, nil)
	env.callJSON("PUT", path, map[string]any{"openapiSpecId": 999, "operation": "createPet"}, http.StatusNotFound, nil)
	env.callJSON("PUT", "/api/requests/999/openapi", map[string]any{"openapiSpecId": nil}, http.StatusNotFound, nil)

	linked = store.Request{}
	env.callJSON("PUT", path, map[string]any{"openapiSpecId": nil}, http.StatusOK, &linked)
	if linked.OpenAPISpecID != nil || linked.OpenAPIOperation != "" || linked.SamplePrompt != "" {
		t.Fatalf("unlink: %+v", linked)
	}
}
