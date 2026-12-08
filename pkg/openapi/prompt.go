package openapi

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// SamplePrompt is a human-readable description of how to call one endpoint,
// plus a ready-to-run curl command.
type SamplePrompt struct {
	Operation string `json:"operation"`
	Title     string `json:"title"`
	Prompt    string `json:"prompt"`
	URL       string `json:"url"`
	Body      any    `json:"body,omitempty"`
	Curl      string `json:"curl"`
}

func encodeURIComponent(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

// BuildExampleURL fills path params and all query params with their examples.
func BuildExampleURL(endpoint Endpoint, baseURL string) string {
	path := endpoint.Path
	for _, param := range endpoint.PathParameters {
		path = strings.ReplaceAll(path, "{"+param.Name+"}", encodeURIComponent(paramValue(param.Example)))
	}
	query := make([]string, 0, len(endpoint.QueryParameters))
	for _, param := range endpoint.QueryParameters {
		query = append(query, encodeURIComponent(param.Name)+"="+encodeURIComponent(paramValue(param.Example)))
	}
	if len(query) > 0 {
		return baseURL + path + "?" + strings.Join(query, "&")
	}
	return baseURL + path
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func describeParam(param Parameter) string {
	notes := []string{}
	if t := schemaType(param.Schema); t != "" {
		notes = append(notes, t)
	}
	if param.Required {
		notes = append(notes, "required")
	} else {
		notes = append(notes, "optional")
	}
	line := fmt.Sprintf("  - %s=%s (%s)", param.Name, paramValue(param.Example), strings.Join(notes, ", "))
	if param.Description != "" {
		line += " - " + param.Description
	}
	return line
}

var capitalisedWord = regexp.MustCompile(`^[A-Z][a-z]`)

func lowerFirst(text string) string {
	trimmed := strings.TrimSuffix(strings.TrimSpace(text), ".")
	if capitalisedWord.MatchString(trimmed) {
		return strings.ToLower(trimmed[:1]) + trimmed[1:]
	}
	return trimmed
}

// GenerateSamplePrompt builds the prompt text and curl command for one endpoint.
func GenerateSamplePrompt(endpoint Endpoint, baseURL string) SamplePrompt {
	method := strings.ToUpper(endpoint.Method)
	exampleURL := BuildExampleURL(endpoint, baseURL)
	title := endpoint.Summary
	if title == "" {
		title = endpoint.OperationID
	}
	if title == "" {
		title = method + " " + endpoint.Path
	}
	first := fmt.Sprintf("Call %s %s", method, endpoint.Path)
	if endpoint.Summary != "" {
		first += " to " + lowerFirst(endpoint.Summary)
	}
	lines := []string{first + "."}
	if endpoint.Description != "" && endpoint.Description != endpoint.Summary {
		lines = append(lines, endpoint.Description)
	}
	if endpoint.Deprecated {
		lines = append(lines, "Note: this endpoint is deprecated.")
	}
	for _, section := range []struct {
		label  string
		params []Parameter
	}{
		{"Path parameters", endpoint.PathParameters},
		{"Query parameters", endpoint.QueryParameters},
		{"Headers", endpoint.HeaderParameters},
	} {
		if len(section.params) == 0 {
			continue
		}
		lines = append(lines, "", section.label+":")
		for _, param := range section.params {
			lines = append(lines, describeParam(param))
		}
	}

	body := endpoint.RequestBody
	if body != nil {
		required := ""
		if body.Required {
			required = ", required"
		}
		lines = append(lines, "", fmt.Sprintf("Request body (%s%s):", body.ContentType, required), marshalJSON(body.Example, true))
	}

	var success *Response
	for i := range endpoint.Responses {
		if strings.HasPrefix(endpoint.Responses[i].Status, "2") {
			success = &endpoint.Responses[i]
			break
		}
	}
	if success == nil && len(endpoint.Responses) > 0 {
		success = &endpoint.Responses[0]
	}
	if success != nil {
		line := "Expected response: " + success.Status
		if success.Description != "" {
			line += " " + success.Description
		}
		lines = append(lines, "", line)
		if success.Example != nil {
			lines = append(lines, marshalJSON(success.Example, true))
		}
	}

	curl := []string{fmt.Sprintf("curl -X %s %s", method, shellQuote(exampleURL))}
	for _, header := range endpoint.HeaderParameters {
		curl = append(curl, "-H "+shellQuote(header.Name+": "+paramValue(header.Example)))
	}
	prompt := SamplePrompt{Operation: endpoint.Operation(), Title: title, URL: exampleURL}
	if body != nil {
		curl = append(curl, "-H "+shellQuote("Content-Type: "+body.ContentType))
		data, ok := body.Example.(string)
		if !ok {
			data = marshalJSON(body.Example, false)
		}
		curl = append(curl, "-d "+shellQuote(data))
		prompt.Body = body.Example
	}
	prompt.Curl = strings.Join(curl, " \\\n  ")
	lines = append(lines, "", "Example:", prompt.Curl)
	prompt.Prompt = strings.Join(lines, "\n")
	return prompt
}

// GenerateSamplePrompts generates one prompt per endpoint using the spec's base URL.
func GenerateSamplePrompts(spec *Spec) []SamplePrompt {
	prompts := make([]SamplePrompt, 0, len(spec.Endpoints))
	for _, endpoint := range spec.Endpoints {
		prompts = append(prompts, GenerateSamplePrompt(endpoint, spec.BaseURL))
	}
	return prompts
}

// RequestOptions customise the request generated for an endpoint. Values not
// supplied fall back to the examples derived from the spec.
type RequestOptions struct {
	PathParams map[string]string `json:"pathParams,omitempty"`
	Query      map[string]string `json:"query,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
	// Body replaces the example request body. For JSON media types it is sent
	// as-is; a JSON string is sent verbatim for other media types; an object
	// is form-encoded for application/x-www-form-urlencoded.
	Body json.RawMessage `json:"body,omitempty"`
	// IncludeOptional also sends optional query/header parameters with their
	// example values. By default only required ones (and overrides) are sent.
	IncludeOptional bool `json:"includeOptional,omitempty"`
}

// GeneratedRequest is an executable request derived from an endpoint.
type GeneratedRequest struct {
	Method string `json:"method"`
	// Path is the request target relative to the server root, including the
	// spec's base path and query string (suitable for urlOverride).
	Path string `json:"path"`
	// URL is Path resolved against the spec's base URL.
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers,omitempty"`
	ContentType string            `json:"contentType,omitempty"`
	Body        string            `json:"body"`
}

// reservedHeaders are ignored as header parameters per the OpenAPI spec;
// they are controlled by the request pipeline (auth, body media type).
var reservedHeaders = map[string]bool{"accept": true, "content-type": true, "authorization": true}

func isJSONMedia(contentType string) bool {
	return contentType == "application/json" || jsonMediaPattern.MatchString(contentType)
}

// BuildRequest turns an endpoint plus overrides into an executable request.
func BuildRequest(endpoint Endpoint, baseURL string, opts RequestOptions) (*GeneratedRequest, error) {
	known := map[string]bool{}
	path := endpoint.Path
	for _, param := range endpoint.PathParameters {
		known[param.Name] = true
		value, ok := opts.PathParams[param.Name]
		if !ok {
			value = paramValue(param.Example)
		}
		if value == "" {
			return nil, fmt.Errorf("path parameter %q is required", param.Name)
		}
		path = strings.ReplaceAll(path, "{"+param.Name+"}", url.PathEscape(value))
	}
	for name := range opts.PathParams {
		if !known[name] {
			return nil, fmt.Errorf("unknown path parameter %q for %s", name, endpoint.Operation())
		}
	}

	query := url.Values{}
	var queryOrder []string
	addQuery := func(name, value string) {
		if _, ok := query[name]; !ok {
			queryOrder = append(queryOrder, name)
		}
		query[name] = []string{value}
	}
	for _, param := range endpoint.QueryParameters {
		if value, ok := opts.Query[param.Name]; ok {
			addQuery(param.Name, value)
		} else if param.Required || opts.IncludeOptional {
			addQuery(param.Name, paramValue(param.Example))
		}
	}
	extra := make([]string, 0, len(opts.Query))
	for name := range opts.Query {
		if _, ok := query[name]; !ok {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	for _, name := range extra {
		addQuery(name, opts.Query[name])
	}

	headers := map[string]string{}
	for _, param := range endpoint.HeaderParameters {
		if reservedHeaders[strings.ToLower(param.Name)] {
			continue
		}
		if param.Required || opts.IncludeOptional {
			headers[param.Name] = paramValue(param.Example)
		}
	}
	for name, value := range opts.Headers {
		headers[name] = value
	}

	generated := &GeneratedRequest{Method: strings.ToUpper(endpoint.Method)}
	if body := endpoint.RequestBody; body != nil || len(opts.Body) > 0 {
		contentType := "application/json"
		var example any
		if body != nil {
			contentType = body.ContentType
			example = body.Example
		}
		encoded, err := encodeBody(contentType, example, opts.Body)
		if err != nil {
			return nil, err
		}
		generated.ContentType = contentType
		generated.Body = encoded
		if encoded != "" && !hasHeader(headers, "Content-Type") {
			headers["Content-Type"] = contentType
		}
	}
	if len(headers) > 0 {
		generated.Headers = headers
	}

	basePath := baseURL
	origin := ""
	if parsed, err := url.Parse(baseURL); err == nil && parsed.Host != "" {
		origin = parsed.Scheme + "://" + parsed.Host
		basePath = parsed.EscapedPath()
	}
	generated.Path = strings.TrimSuffix(basePath, "/") + path
	if len(queryOrder) > 0 {
		parts := make([]string, 0, len(queryOrder))
		for _, name := range queryOrder {
			parts = append(parts, encodeURIComponent(name)+"="+encodeURIComponent(query.Get(name)))
		}
		generated.Path += "?" + strings.Join(parts, "&")
	}
	generated.URL = origin + generated.Path
	return generated, nil
}

func hasHeader(headers map[string]string, name string) bool {
	for key := range headers {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

func encodeBody(contentType string, example any, override json.RawMessage) (string, error) {
	var value any = example
	if len(override) > 0 {
		if !json.Valid(override) {
			return "", fmt.Errorf("body must be valid JSON")
		}
		if isJSONMedia(contentType) {
			return string(override), nil
		}
		if err := json.Unmarshal(override, &value); err != nil {
			return "", err
		}
	}
	if text, ok := value.(string); ok && !isJSONMedia(contentType) {
		return text, nil
	}
	if strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
		if fields, ok := value.(map[string]any); ok {
			keys := make([]string, 0, len(fields))
			for key := range fields {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			form := make([]string, 0, len(keys))
			for _, key := range keys {
				form = append(form, url.QueryEscape(key)+"="+url.QueryEscape(paramValue(fields[key])))
			}
			return strings.Join(form, "&"), nil
		}
	}
	if value == nil {
		return "", nil
	}
	return marshalJSON(value, false), nil
}
