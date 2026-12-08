package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"docker-log-parser/pkg/openapi"
	"docker-log-parser/pkg/store"

	"github.com/gorilla/mux"
)

// maxOpenAPISpecBytes bounds uploaded OpenAPI documents.
const maxOpenAPISpecBytes = 10 << 20

// openAPIEndpointView pairs a parsed endpoint with its generated sample prompt.
type openAPIEndpointView struct {
	Operation string               `json:"operation"`
	Endpoint  openapi.Endpoint     `json:"endpoint"`
	Prompt    openapi.SamplePrompt `json:"prompt"`
}

// openAPISpecView is the detail response for a stored spec.
type openAPISpecView struct {
	*store.OpenAPISpec
	// EffectiveBaseURL is where generated requests are sent: the linked
	// server's origin plus the spec's base path, or the spec's own base URL.
	EffectiveBaseURL string                `json:"effectiveBaseUrl"`
	Endpoints        []openAPIEndpointView `json:"endpoints"`
}

func endpointViews(spec *openapi.Spec, baseURL string) []openAPIEndpointView {
	views := make([]openAPIEndpointView, 0, len(spec.Endpoints))
	for _, endpoint := range spec.Endpoints {
		views = append(views, openAPIEndpointView{
			Operation: endpoint.Operation(),
			Endpoint:  endpoint,
			Prompt:    openapi.GenerateSamplePrompt(endpoint, baseURL),
		})
	}
	return views
}

// effectiveBaseURL combines the linked server's origin with the spec's base path.
func effectiveBaseURL(record *store.OpenAPISpec, specBaseURL string) string {
	if record == nil || record.Server == nil || record.Server.URL == "" {
		return specBaseURL
	}
	server, err := url.Parse(record.Server.URL)
	if err != nil || server.Host == "" {
		return specBaseURL
	}
	basePath := specBaseURL
	if parsed, err := url.Parse(specBaseURL); err == nil && parsed.Host != "" {
		basePath = parsed.EscapedPath()
	}
	return server.Scheme + "://" + server.Host + strings.TrimSuffix(basePath, "/")
}

func writeJSONStatus(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

// specUpload is an OpenAPI document plus metadata extracted from a request.
type specUpload struct {
	Name     string
	Raw      string
	ServerID *uint
	URL      string
	// hasServer is true when serverId was supplied (possibly null to clear it).
	hasServer bool
}

func parseUintParam(value string) (*uint, error) {
	if value == "" {
		return nil, nil
	}
	id, err := strconv.ParseUint(value, 10, 64)
	if err != nil || id == 0 {
		return nil, fmt.Errorf("invalid serverId %q", value)
	}
	u := uint(id)
	return &u, nil
}

// readSpecUpload accepts:
//   - multipart/form-data with a "file" (or "spec") field and optional name/serverId/url fields
//   - a JSON envelope {"name", "spec": <string|object>, "serverId", "url"}
//   - a raw JSON or YAML OpenAPI document, with name/serverId/url as query parameters
func readSpecUpload(w http.ResponseWriter, r *http.Request) (*specUpload, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxOpenAPISpecBytes)
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	upload := &specUpload{Name: r.URL.Query().Get("name"), URL: r.URL.Query().Get("url")}
	if v := r.URL.Query().Get("serverId"); v != "" {
		id, err := parseUintParam(v)
		if err != nil {
			return nil, err
		}
		upload.ServerID, upload.hasServer = id, true
	}

	if mediaType == "multipart/form-data" {
		if err := r.ParseMultipartForm(maxOpenAPISpecBytes); err != nil {
			return nil, fmt.Errorf("invalid multipart upload: %w", err)
		}
		if file, _, err := r.FormFile("file"); err == nil {
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil {
				return nil, err
			}
			upload.Raw = string(data)
		} else {
			upload.Raw = r.FormValue("spec")
		}
		if v := r.FormValue("name"); v != "" {
			upload.Name = v
		}
		if v := r.FormValue("url"); v != "" {
			upload.URL = v
		}
		if v := r.FormValue("serverId"); v != "" {
			id, err := parseUintParam(v)
			if err != nil {
				return nil, err
			}
			upload.ServerID, upload.hasServer = id, true
		}
		return upload, nil
	}

	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read spec: %w", err)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '{' {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &fields); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		_, isOpenAPI := fields["openapi"]
		_, isSwagger := fields["swagger"]
		if !isOpenAPI && !isSwagger {
			return readSpecEnvelope(upload, fields)
		}
	}
	upload.Raw = string(data)
	return upload, nil
}

func readSpecEnvelope(upload *specUpload, fields map[string]json.RawMessage) (*specUpload, error) {
	if raw, ok := fields["name"]; ok {
		if err := json.Unmarshal(raw, &upload.Name); err != nil {
			return nil, errors.New("name must be a string")
		}
	}
	if raw, ok := fields["url"]; ok {
		if err := json.Unmarshal(raw, &upload.URL); err != nil {
			return nil, errors.New("url must be a string")
		}
	}
	if raw, ok := fields["serverId"]; ok {
		upload.hasServer = true
		upload.ServerID = nil
		if string(raw) != "null" {
			var id uint
			if err := json.Unmarshal(raw, &id); err != nil || id == 0 {
				return nil, errors.New("serverId must be a positive integer or null")
			}
			upload.ServerID = &id
		}
	}
	if raw, ok := fields["spec"]; ok {
		raw = bytes.TrimSpace(raw)
		if len(raw) > 0 && raw[0] == '"' {
			if err := json.Unmarshal(raw, &upload.Raw); err != nil {
				return nil, errors.New("spec must be a string or object")
			}
		} else if string(raw) != "null" {
			upload.Raw = string(raw)
		}
	}
	return upload, nil
}

// resolveUploadServer validates serverId or creates a server from url (like saved requests do).
func (c *Controller) resolveUploadServer(upload *specUpload) (*uint, error) {
	if upload.ServerID != nil {
		server, err := c.store.GetServer(int64(*upload.ServerID))
		if err != nil {
			return nil, err
		}
		if server == nil {
			return nil, newRequestError(http.StatusNotFound, "Server not found")
		}
		return upload.ServerID, nil
	}
	if upload.URL != "" {
		if _, err := url.ParseRequestURI(upload.URL); err != nil {
			return nil, newRequestError(http.StatusBadRequest, "invalid url: %v", err)
		}
		id, err := c.store.CreateServer(&store.Server{Name: upload.URL, URL: upload.URL})
		if err != nil {
			return nil, fmt.Errorf("failed to create server: %w", err)
		}
		sid := uint(id)
		return &sid, nil
	}
	return nil, nil
}

func applyParsedSpec(record *store.OpenAPISpec, parsed *openapi.Spec, raw string) {
	record.Title = parsed.Title
	record.Version = parsed.Version
	record.SpecVersion = parsed.SpecVersion
	record.BaseURL = parsed.BaseURL
	record.EndpointCount = len(parsed.Endpoints)
	record.RawSpec = raw
	if record.Name == "" {
		record.Name = parsed.Title
	}
	if record.Name == "" {
		record.Name = "OpenAPI spec"
	}
}

// HandleParseOpenAPISpec parses a spec without storing it and returns its
// endpoints with sample prompts. POST /api/requests/openapi/parse
func (c *Controller) HandleParseOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	upload, err := readSpecUpload(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	parsed, err := openapi.Parse([]byte(upload.Raw))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	baseURL := parsed.BaseURL
	if override := r.URL.Query().Get("baseUrl"); override != "" {
		baseURL = override
	}
	writeJSONStatus(w, http.StatusOK, map[string]any{
		"title":       parsed.Title,
		"version":     parsed.Version,
		"specVersion": parsed.SpecVersion,
		"baseUrl":     parsed.BaseURL,
		"endpoints":   endpointViews(parsed, baseURL),
	})
}

// HandleListOpenAPISpecs lists stored specs. GET /api/requests/openapi/specs
func (c *Controller) HandleListOpenAPISpecs(w http.ResponseWriter, r *http.Request) {
	if c.store == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}
	specs, err := c.store.ListOpenAPISpecs()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSONStatus(w, http.StatusOK, specs)
}

// HandleCreateOpenAPISpec uploads, parses and stores a spec. POST /api/requests/openapi/specs
func (c *Controller) HandleCreateOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	if c.store == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}
	upload, err := readSpecUpload(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	parsed, err := openapi.Parse([]byte(upload.Raw))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	serverID, err := c.resolveUploadServer(upload)
	if err != nil {
		writeRequestError(w, err)
		return
	}
	record := &store.OpenAPISpec{Name: strings.TrimSpace(upload.Name), ServerID: serverID}
	applyParsedSpec(record, parsed, upload.Raw)
	if _, err := c.store.CreateOpenAPISpec(record); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	c.writeSpecDetail(w, http.StatusCreated, int64(record.ID))
}

func (c *Controller) loadSpec(r *http.Request) (*store.OpenAPISpec, *openapi.Spec, error) {
	id, err := strconv.ParseInt(mux.Vars(r)["id"], 10, 64)
	if err != nil || id <= 0 {
		return nil, nil, newRequestError(http.StatusBadRequest, "Invalid OpenAPI spec ID")
	}
	record, err := c.store.GetOpenAPISpec(id)
	if err != nil {
		return nil, nil, err
	}
	if record == nil {
		return nil, nil, newRequestError(http.StatusNotFound, "OpenAPI spec not found")
	}
	parsed, err := openapi.Parse([]byte(record.RawSpec))
	if err != nil {
		return nil, nil, fmt.Errorf("stored OpenAPI spec is invalid: %w", err)
	}
	return record, parsed, nil
}

func (c *Controller) writeSpecDetail(w http.ResponseWriter, status int, id int64) {
	record, err := c.store.GetOpenAPISpec(id)
	if err != nil || record == nil {
		http.Error(w, "OpenAPI spec not found", http.StatusInternalServerError)
		return
	}
	parsed, err := openapi.Parse([]byte(record.RawSpec))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	base := effectiveBaseURL(record, parsed.BaseURL)
	writeJSONStatus(w, status, openAPISpecView{OpenAPISpec: record, EffectiveBaseURL: base, Endpoints: endpointViews(parsed, base)})
}

// HandleGetOpenAPISpec returns a spec with its endpoints and sample prompts.
// GET /api/requests/openapi/specs/{id}
func (c *Controller) HandleGetOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	if c.store == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}
	record, _, err := c.loadSpec(r)
	if err != nil {
		writeRequestError(w, err)
		return
	}
	c.writeSpecDetail(w, http.StatusOK, int64(record.ID))
}

// HandleUpdateOpenAPISpec renames, re-links (serverId, null to unlink) or
// replaces the document of a spec. PUT /api/requests/openapi/specs/{id}
func (c *Controller) HandleUpdateOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	if c.store == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}
	record, _, err := c.loadSpec(r)
	if err != nil {
		writeRequestError(w, err)
		return
	}
	upload, err := readSpecUpload(w, r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if name := strings.TrimSpace(upload.Name); name != "" {
		record.Name = name
	}
	if upload.Raw != "" {
		parsed, err := openapi.Parse([]byte(upload.Raw))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		applyParsedSpec(record, parsed, upload.Raw)
	}
	if upload.hasServer || upload.URL != "" {
		serverID, err := c.resolveUploadServer(upload)
		if err != nil {
			writeRequestError(w, err)
			return
		}
		record.ServerID = serverID
	}
	if err := c.store.UpdateOpenAPISpec(record); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	c.writeSpecDetail(w, http.StatusOK, int64(record.ID))
}

// HandleDeleteOpenAPISpec deletes a spec. DELETE /api/requests/openapi/specs/{id}
func (c *Controller) HandleDeleteOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	if c.store == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}
	id, err := strconv.ParseInt(mux.Vars(r)["id"], 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "Invalid OpenAPI spec ID", http.StatusBadRequest)
		return
	}
	if err := c.store.DeleteOpenAPISpec(id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleListOpenAPISpecRequests lists executions and saved requests generated
// from a spec. GET /api/requests/openapi/specs/{id}/requests
func (c *Controller) HandleListOpenAPISpecRequests(w http.ResponseWriter, r *http.Request) {
	if c.store == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}
	record, _, err := c.loadSpec(r)
	if err != nil {
		writeRequestError(w, err)
		return
	}
	executions, err := c.store.ListRequestsByOpenAPISpec(int64(record.ID))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	samples, err := c.store.ListSampleQueriesByOpenAPISpec(int64(record.ID))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSONStatus(w, http.StatusOK, map[string]any{"executions": executions, "samples": samples})
}

// generateRequestInput selects an endpoint and customises the generated request.
type generateRequestInput struct {
	// Operation is "METHOD /path" or an operationId. Alternatively use Method + Path.
	Operation string `json:"operation,omitempty"`
	Method    string `json:"method,omitempty"`
	Path      string `json:"path,omitempty"`
	openapi.RequestOptions

	// ServerID overrides the server linked to the spec.
	ServerID *uint `json:"serverId,omitempty"`
	// Save stores the generated request (and its prompt) as a saved sample.
	Save bool   `json:"save,omitempty"`
	Name string `json:"name,omitempty"`
	// Execute sends the generated request through POST /api/requests.
	Execute                  bool   `json:"execute,omitempty"`
	Sync                     bool   `json:"sync,omitempty"`
	BearerTokenOverride      string `json:"bearerTokenOverride,omitempty"`
	DevIDOverride            string `json:"devIdOverride,omitempty"`
	ExperimentalModeOverride string `json:"experimentalModeOverride,omitempty"`
}

// HandleGenerateOpenAPIRequest builds an executable request for one endpoint of
// a stored spec; optionally saves it as a sample and/or executes it.
// POST /api/requests/openapi/specs/{id}/generate
//
// The returned "request" object is a ready-to-send POST /api/requests body.
func (c *Controller) HandleGenerateOpenAPIRequest(w http.ResponseWriter, r *http.Request) {
	if c.store == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}
	record, parsed, err := c.loadSpec(r)
	if err != nil {
		writeRequestError(w, err)
		return
	}
	var input generateRequestInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxOpenAPISpecBytes)).Decode(&input); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	selector := input.Operation
	if selector == "" && input.Method != "" && input.Path != "" {
		selector = input.Method + " " + input.Path
	}
	if selector == "" {
		http.Error(w, "operation (or method and path) is required", http.StatusBadRequest)
		return
	}
	endpoint, ok := parsed.FindEndpoint(selector)
	if !ok {
		http.Error(w, fmt.Sprintf("Endpoint %q not found in OpenAPI spec", selector), http.StatusNotFound)
		return
	}

	serverID := record.ServerID
	if input.ServerID != nil {
		server, err := c.store.GetServer(int64(*input.ServerID))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if server == nil {
			http.Error(w, "Server not found", http.StatusNotFound)
			return
		}
		serverID = input.ServerID
		record.Server = server
	}

	base := effectiveBaseURL(record, parsed.BaseURL)
	generated, err := openapi.BuildRequest(*endpoint, base, input.RequestOptions)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	prompt := openapi.GenerateSamplePrompt(*endpoint, base)
	specID := record.ID
	payload := createRequestInput{
		ServerID:                 serverID,
		URLOverride:              generated.Path,
		Method:                   generated.Method,
		Headers:                  generated.Headers,
		RequestData:              generated.Body,
		OpenAPISpecID:            &specID,
		OpenAPIOperation:         endpoint.Operation(),
		SamplePrompt:             prompt.Prompt,
		Name:                     input.Name,
		Sync:                     input.Sync,
		BearerTokenOverride:      input.BearerTokenOverride,
		DevIDOverride:            input.DevIDOverride,
		ExperimentalModeOverride: input.ExperimentalModeOverride,
	}

	response := map[string]any{
		"operation": endpoint.Operation(),
		"endpoint":  endpoint,
		"prompt":    prompt,
		"generated": generated,
	}

	if input.Save {
		name := strings.TrimSpace(input.Name)
		if name == "" {
			name = prompt.Title
		}
		sample := &store.SampleQuery{
			Name:             name,
			ServerID:         serverID,
			URLOverride:      generated.Path,
			Headers:          generated.Headers,
			RequestData:      generated.Body,
			Method:           generated.Method,
			OpenAPISpecID:    &specID,
			OpenAPIOperation: endpoint.Operation(),
			SamplePrompt:     prompt.Prompt,
		}
		sampleID, err := c.store.CreateSampleQuery(sample)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		sid := uint(sampleID)
		payload.SampleID = &sid
		response["sampleId"] = sampleID
	}
	response["request"] = payload

	if input.Execute {
		if payload.ServerID == nil {
			http.Error(w, "serverId is required to execute: link the spec to a server or pass serverId", http.StatusBadRequest)
			return
		}
		result, err := c.submitRequest(payload)
		if err != nil {
			writeRequestError(w, err)
			return
		}
		for key, value := range result {
			response[key] = value
		}
	}
	writeJSONStatus(w, http.StatusOK, response)
}

// HandleLinkRequestOpenAPI associates an existing execution with an OpenAPI
// operation (or clears the link with {"openapiSpecId": null}).
// PUT /api/requests/{id}/openapi
func (c *Controller) HandleLinkRequestOpenAPI(w http.ResponseWriter, r *http.Request) {
	if c.store == nil {
		http.Error(w, "Database not available", http.StatusServiceUnavailable)
		return
	}
	requestID, err := strconv.ParseInt(mux.Vars(r)["id"], 10, 64)
	if err != nil || requestID <= 0 {
		http.Error(w, "Invalid execution ID", http.StatusBadRequest)
		return
	}
	execution, err := c.store.GetRequest(requestID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if execution == nil {
		http.Error(w, "Execution not found", http.StatusNotFound)
		return
	}
	var input struct {
		OpenAPISpecID *uint  `json:"openapiSpecId"`
		Operation     string `json:"operation"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	operation, prompt := "", ""
	if input.OpenAPISpecID != nil {
		record, err := c.store.GetOpenAPISpec(int64(*input.OpenAPISpecID))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if record == nil {
			http.Error(w, "OpenAPI spec not found", http.StatusNotFound)
			return
		}
		parsed, err := openapi.Parse([]byte(record.RawSpec))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if input.Operation == "" {
			http.Error(w, "operation is required", http.StatusBadRequest)
			return
		}
		endpoint, ok := parsed.FindEndpoint(input.Operation)
		if !ok {
			http.Error(w, fmt.Sprintf("Endpoint %q not found in OpenAPI spec", input.Operation), http.StatusNotFound)
			return
		}
		operation = endpoint.Operation()
		prompt = openapi.GenerateSamplePrompt(*endpoint, effectiveBaseURL(record, parsed.BaseURL)).Prompt
	}
	if err := c.store.UpdateRequestOpenAPILink(requestID, input.OpenAPISpecID, operation, prompt); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	updated, err := c.store.GetRequest(requestID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSONStatus(w, http.StatusOK, updated)
}
