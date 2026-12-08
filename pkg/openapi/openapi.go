// Package openapi parses OpenAPI 3.x / Swagger 2.0 documents, generates
// human-readable sample prompts and builds executable HTTP requests for the
// /api/requests pipeline.
//
// It is a Go port of web/src/utils/openapi.ts (PR #158) so the backend and the
// UI produce the same endpoints, examples and prompts. In addition to JSON,
// YAML documents are accepted.
package openapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"sigs.k8s.io/yaml"
)

// HTTPMethods lists the operation keys recognised on a path item, in output order.
var HTTPMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

const maxExampleDepth = 8

// Schema is a (resolved) JSON schema object.
type Schema = map[string]any

// Parameter is a normalized path, query or header parameter.
type Parameter struct {
	Name        string `json:"name"`
	In          string `json:"in"`
	Required    bool   `json:"required"`
	Description string `json:"description,omitempty"`
	Schema      Schema `json:"schema"`
	Example     any    `json:"example"`
}

// RequestBody describes the preferred request media type for an operation.
type RequestBody struct {
	ContentType string `json:"contentType"`
	Required    bool   `json:"required"`
	Description string `json:"description,omitempty"`
	Schema      Schema `json:"schema"`
	Example     any    `json:"example"`
}

// Response describes one declared response.
type Response struct {
	Status      string `json:"status"`
	Description string `json:"description,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Schema      Schema `json:"schema,omitempty"`
	Example     any    `json:"example,omitempty"`
}

// Endpoint is one operation (method + path) of the spec.
type Endpoint struct {
	Path             string       `json:"path"`
	Method           string       `json:"method"`
	OperationID      string       `json:"operationId,omitempty"`
	Summary          string       `json:"summary,omitempty"`
	Description      string       `json:"description,omitempty"`
	Tags             []string     `json:"tags"`
	Deprecated       bool         `json:"deprecated"`
	PathParameters   []Parameter  `json:"pathParameters"`
	QueryParameters  []Parameter  `json:"queryParameters"`
	HeaderParameters []Parameter  `json:"headerParameters"`
	RequestBody      *RequestBody `json:"requestBody"`
	Responses        []Response   `json:"responses"`
}

// Operation returns the canonical "METHOD /path" key that identifies the endpoint.
func (e Endpoint) Operation() string {
	return strings.ToUpper(e.Method) + " " + e.Path
}

// Spec is a parsed OpenAPI document.
type Spec struct {
	Title       string     `json:"title"`
	Version     string     `json:"version"`
	SpecVersion string     `json:"specVersion"`
	BaseURL     string     `json:"baseUrl"`
	Endpoints   []Endpoint `json:"endpoints"`
}

// FindEndpoint looks an endpoint up by "METHOD /path" (case-insensitive method)
// or by operationId.
func (s *Spec) FindEndpoint(selector string) (*Endpoint, bool) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return nil, false
	}
	if method, path, ok := strings.Cut(selector, " "); ok {
		method = strings.ToLower(method)
		path = strings.TrimSpace(path)
		for i := range s.Endpoints {
			if s.Endpoints[i].Method == method && s.Endpoints[i].Path == path {
				return &s.Endpoints[i], true
			}
		}
	}
	for i := range s.Endpoints {
		if s.Endpoints[i].OperationID != "" && s.Endpoints[i].OperationID == selector {
			return &s.Endpoints[i], true
		}
	}
	return nil, false
}

// Parse parses a JSON or YAML OpenAPI document.
func Parse(data []byte) (*Spec, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("OpenAPI spec is empty")
	}
	jsonData := trimmed
	if trimmed[0] != '{' && trimmed[0] != '[' {
		converted, err := yaml.YAMLToJSON(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid OpenAPI YAML: %w", err)
		}
		jsonData = converted
	}
	var doc any
	if err := json.Unmarshal(jsonData, &doc); err != nil {
		return nil, fmt.Errorf("invalid OpenAPI JSON: %w", err)
	}
	root, ok := doc.(map[string]any)
	if !ok {
		return nil, errors.New("OpenAPI spec must be a JSON object")
	}
	return parseDocument(root, pathOrder(jsonData))
}

// pathOrder returns the keys of the top-level "paths" object in document order.
func pathOrder(data []byte) []string {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil
	}
	raw, ok := top["paths"]
	if !ok {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return keys
		}
		key, _ := tok.(string)
		keys = append(keys, key)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return keys
		}
	}
	return keys
}

func parseDocument(doc map[string]any, order []string) (*Spec, error) {
	specVersion := stringOf(doc["openapi"])
	if specVersion == "" {
		specVersion = stringOf(doc["swagger"])
	}
	if specVersion == "" {
		return nil, errors.New(`OpenAPI spec must include an "openapi" or "swagger" version field`)
	}
	rawPaths, hasPaths := doc["paths"]
	paths, ok := rawPaths.(map[string]any)
	if hasPaths && rawPaths != nil && !ok {
		return nil, errors.New(`OpenAPI "paths" must be an object`)
	}
	_, hasOpenAPI := doc["openapi"]
	isSwagger2 := doc["swagger"] != nil && !hasOpenAPI
	resolver := &refResolver{doc: doc}

	// Use document order when available, falling back to sorted keys (e.g. for YAML).
	keys := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, key := range order {
		if _, ok := paths[key]; ok && !seen[key] {
			keys = append(keys, key)
			seen[key] = true
		}
	}
	var rest []string
	for key := range paths {
		if !seen[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	keys = append(keys, rest...)

	spec := &Spec{SpecVersion: specVersion, BaseURL: baseURL(doc, isSwagger2), Endpoints: []Endpoint{}}
	if info, ok := doc["info"].(map[string]any); ok {
		spec.Title = stringOf(info["title"])
		spec.Version = stringOf(info["version"])
	}
	for _, path := range keys {
		pathItem, ok := resolver.deref(paths[path]).(map[string]any)
		if !ok {
			continue
		}
		shared, _ := pathItem["parameters"].([]any)
		for _, method := range HTTPMethods {
			operation, ok := pathItem[method].(map[string]any)
			if !ok {
				continue
			}
			spec.Endpoints = append(spec.Endpoints, parseOperation(path, method, operation, shared, doc, resolver, isSwagger2))
		}
	}
	return spec, nil
}

var serverVarPattern = regexp.MustCompile(`\{([^}]+)\}`)

func baseURL(doc map[string]any, isSwagger2 bool) string {
	if isSwagger2 {
		basePath := stringOf(doc["basePath"])
		host := stringOf(doc["host"])
		if host == "" {
			return strings.TrimSuffix(basePath, "/")
		}
		scheme := "https"
		if schemes, ok := doc["schemes"].([]any); ok && len(schemes) > 0 {
			if s := stringOf(schemes[0]); s != "" {
				scheme = s
			}
		}
		return strings.TrimSuffix(scheme+"://"+host+basePath, "/")
	}
	servers, _ := doc["servers"].([]any)
	if len(servers) == 0 {
		return ""
	}
	server, ok := servers[0].(map[string]any)
	if !ok {
		return ""
	}
	rawURL, ok := server["url"].(string)
	if !ok {
		return ""
	}
	variables, _ := server["variables"].(map[string]any)
	resolved := serverVarPattern.ReplaceAllStringFunc(rawURL, func(match string) string {
		name := match[1 : len(match)-1]
		if variable, ok := variables[name].(map[string]any); ok {
			if value, ok := variable["default"]; ok && value != nil {
				return paramValue(value)
			}
		}
		return match
	})
	return strings.TrimSuffix(resolved, "/")
}

func parseOperation(path, method string, operation map[string]any, shared []any, doc map[string]any, resolver *refResolver, isSwagger2 bool) Endpoint {
	// Operation-level parameters override path-level ones with the same name + location.
	var order []string
	merged := map[string]map[string]any{}
	ownParams, _ := operation["parameters"].([]any)
	for _, raw := range append(append([]any{}, shared...), ownParams...) {
		param, ok := resolver.deref(raw).(map[string]any)
		if !ok || stringOf(param["name"]) == "" || stringOf(param["in"]) == "" {
			continue
		}
		key := stringOf(param["in"]) + ":" + stringOf(param["name"])
		if _, exists := merged[key]; !exists {
			order = append(order, key)
		}
		merged[key] = param
	}

	endpoint := Endpoint{
		Path:             path,
		Method:           method,
		OperationID:      stringOf(operation["operationId"]),
		Summary:          stringOf(operation["summary"]),
		Description:      stringOf(operation["description"]),
		Tags:             []string{},
		Deprecated:       truthy(operation["deprecated"]),
		PathParameters:   []Parameter{},
		QueryParameters:  []Parameter{},
		HeaderParameters: []Parameter{},
		Responses:        []Response{},
	}
	if tags, ok := operation["tags"].([]any); ok {
		for _, tag := range tags {
			if s, ok := tag.(string); ok {
				endpoint.Tags = append(endpoint.Tags, s)
			}
		}
	}

	var formParams []map[string]any
	for _, key := range order {
		param := merged[key]
		switch stringOf(param["in"]) {
		case "body":
			schema := resolver.resolveSchema(param["schema"], nil)
			contentType := firstString(operation["consumes"])
			if contentType == "" {
				contentType = firstString(doc["consumes"])
			}
			if contentType == "" {
				contentType = "application/json"
			}
			endpoint.RequestBody = &RequestBody{
				ContentType: contentType,
				Required:    truthy(param["required"]),
				Description: stringOf(param["description"]),
				Schema:      schema,
				Example:     GenerateExample(schema),
			}
		case "formData":
			formParams = append(formParams, param)
		case "path":
			parsed := parseParameter(param, resolver)
			parsed.Required = true
			endpoint.PathParameters = append(endpoint.PathParameters, parsed)
		case "query":
			endpoint.QueryParameters = append(endpoint.QueryParameters, parseParameter(param, resolver))
		case "header":
			endpoint.HeaderParameters = append(endpoint.HeaderParameters, parseParameter(param, resolver))
		}
	}

	if len(formParams) > 0 && endpoint.RequestBody == nil {
		properties := map[string]any{}
		required := []any{}
		hasFile, anyRequired := false, false
		for _, param := range formParams {
			name := stringOf(param["name"])
			properties[name] = parameterSchema(param, resolver)
			if truthy(param["required"]) {
				required = append(required, name)
				anyRequired = true
			}
			if stringOf(param["type"]) == "file" {
				hasFile = true
			}
		}
		schema := Schema{"type": "object", "properties": properties, "required": required}
		contentType := firstString(operation["consumes"])
		if contentType == "" {
			contentType = "application/x-www-form-urlencoded"
			if hasFile {
				contentType = "multipart/form-data"
			}
		}
		endpoint.RequestBody = &RequestBody{ContentType: contentType, Required: anyRequired, Schema: schema, Example: GenerateExample(schema)}
	}

	if !isSwagger2 && operation["requestBody"] != nil {
		if body, ok := resolver.deref(operation["requestBody"]).(map[string]any); ok {
			if contentType, media := pickMediaType(body["content"]); contentType != "" {
				schema := resolver.resolveSchema(media["schema"], nil)
				example := mediaExample(media, resolver)
				if example == nil {
					example = GenerateExample(schema)
				}
				endpoint.RequestBody = &RequestBody{
					ContentType: contentType,
					Required:    truthy(body["required"]),
					Description: stringOf(body["description"]),
					Schema:      schema,
					Example:     example,
				}
			}
		}
	}

	responses, _ := operation["responses"].(map[string]any)
	statuses := make([]string, 0, len(responses))
	for status := range responses {
		statuses = append(statuses, status)
	}
	sort.Strings(statuses)
	for _, status := range statuses {
		response, ok := resolver.deref(responses[status]).(map[string]any)
		if !ok {
			continue
		}
		parsed := Response{Status: status, Description: stringOf(response["description"])}
		if isSwagger2 {
			if response["schema"] != nil {
				parsed.ContentType = firstString(operation["produces"])
				if parsed.ContentType == "" {
					parsed.ContentType = firstString(doc["produces"])
				}
				if parsed.ContentType == "" {
					parsed.ContentType = "application/json"
				}
				parsed.Schema = resolver.resolveSchema(response["schema"], nil)
				if examples, ok := response["examples"].(map[string]any); ok && examples[parsed.ContentType] != nil {
					parsed.Example = examples[parsed.ContentType]
				} else {
					parsed.Example = GenerateExample(parsed.Schema)
				}
			}
		} else if contentType, media := pickMediaType(response["content"]); contentType != "" {
			parsed.ContentType = contentType
			parsed.Schema = resolver.resolveSchema(media["schema"], nil)
			parsed.Example = mediaExample(media, resolver)
			if parsed.Example == nil {
				parsed.Example = GenerateExample(parsed.Schema)
			}
		}
		endpoint.Responses = append(endpoint.Responses, parsed)
	}
	return endpoint
}

var jsonMediaPattern = regexp.MustCompile(`[/+]json\b`)

// pickMediaType prefers JSON media types, falling back to the first declared one.
func pickMediaType(content any) (string, map[string]any) {
	media, ok := content.(map[string]any)
	if !ok || len(media) == 0 {
		return "", nil
	}
	types := make([]string, 0, len(media))
	for t := range media {
		types = append(types, t)
	}
	sort.Strings(types)
	chosen := types[0]
	if _, ok := media["application/json"]; ok {
		chosen = "application/json"
	} else {
		for _, t := range types {
			if jsonMediaPattern.MatchString(t) {
				chosen = t
				break
			}
		}
	}
	value, _ := media[chosen].(map[string]any)
	if value == nil {
		value = map[string]any{}
	}
	return chosen, value
}

func mediaExample(media map[string]any, resolver *refResolver) any {
	if example, ok := media["example"]; ok {
		return example
	}
	if examples, ok := media["examples"].(map[string]any); ok && len(examples) > 0 {
		names := make([]string, 0, len(examples))
		for name := range examples {
			names = append(names, name)
		}
		sort.Strings(names)
		if first, ok := resolver.deref(examples[names[0]]).(map[string]any); ok {
			if value, ok := first["value"]; ok {
				return value
			}
		}
	}
	return nil
}

func parameterSchema(param map[string]any, resolver *refResolver) Schema {
	if param["schema"] != nil {
		return resolver.resolveSchema(param["schema"], nil)
	}
	schema := Schema{}
	for _, key := range []string{"type", "format", "items", "enum", "default"} {
		if value, ok := param[key]; ok {
			schema[key] = value
		}
	}
	return resolver.resolveSchema(schema, nil)
}

func parseParameter(param map[string]any, resolver *refResolver) Parameter {
	name := stringOf(param["name"])
	schema := parameterSchema(param, resolver)
	example, ok := param["example"]
	if !ok || example == nil {
		if example = exampleForName(name, schema); example == nil {
			example = GenerateExample(schema)
		}
	}
	return Parameter{
		Name:        name,
		In:          stringOf(param["in"]),
		Required:    truthy(param["required"]),
		Description: stringOf(param["description"]),
		Schema:      schema,
		Example:     example,
	}
}

var (
	pageName   = regexp.MustCompile(`(?i)^page$`)
	limitName  = regexp.MustCompile(`(?i)^(limit|per_?page|page_?size|size|count)$`)
	offsetName = regexp.MustCompile(`(?i)^(offset|skip)$`)
)

// exampleForName gives friendlier examples for common pagination parameters.
func exampleForName(name string, schema Schema) any {
	if schema["example"] != nil || schema["default"] != nil {
		return nil
	}
	if enum, ok := schema["enum"].([]any); ok && len(enum) > 0 {
		return nil
	}
	switch schemaType(schema) {
	case "integer", "number":
		switch {
		case pageName.MatchString(name):
			return 1
		case limitName.MatchString(name):
			return 10
		case offsetName.MatchString(name):
			return 0
		}
	}
	return nil
}

type refResolver struct {
	doc map[string]any
}

// lookup resolves a local JSON pointer like "#/components/schemas/User".
func (r *refResolver) lookup(ref string) any {
	if !strings.HasPrefix(ref, "#/") {
		return nil
	}
	var node any = r.doc
	for _, part := range strings.Split(ref[2:], "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(unescapePointer(part), "~1", "/"), "~0", "~")
		switch n := node.(type) {
		case map[string]any:
			node = n[part]
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(n) {
				return nil
			}
			node = n[idx]
		default:
			return nil
		}
	}
	return node
}

func unescapePointer(part string) string {
	if !strings.Contains(part, "%") {
		return part
	}
	var out strings.Builder
	for i := 0; i < len(part); i++ {
		if part[i] == '%' && i+2 < len(part) {
			if b, err := strconv.ParseUint(part[i+1:i+3], 16, 8); err == nil {
				out.WriteByte(byte(b))
				i += 2
				continue
			}
		}
		out.WriteByte(part[i])
	}
	return out.String()
}

// deref follows $ref chains on non-schema objects (parameters, responses, path items).
func (r *refResolver) deref(value any) any {
	seen := map[string]bool{}
	for {
		obj, ok := value.(map[string]any)
		if !ok {
			return value
		}
		ref, ok := obj["$ref"].(string)
		if !ok || seen[ref] {
			return value
		}
		seen[ref] = true
		value = r.lookup(ref)
	}
}

// resolveSchema returns a copy of the schema with local $refs inlined. Recursive
// references are left as {"$ref": ...} so consumers can see where the cycle is.
func (r *refResolver) resolveSchema(value any, stack []string) Schema {
	schema, ok := value.(map[string]any)
	if !ok {
		return Schema{}
	}
	if ref, ok := schema["$ref"].(string); ok {
		if contains(stack, ref) || len(stack) > 32 {
			return Schema{"$ref": ref}
		}
		target, ok := r.lookup(ref).(map[string]any)
		if !ok {
			return Schema{"$ref": ref}
		}
		out := r.resolveSchema(target, append(append([]string{}, stack...), ref))
		for key, sibling := range schema {
			if key != "$ref" {
				out[key] = sibling
			}
		}
		return out
	}
	out := Schema{}
	for key, v := range schema {
		switch key {
		case "properties":
			if props, ok := v.(map[string]any); ok {
				resolved := map[string]any{}
				for name, prop := range props {
					resolved[name] = r.resolveSchema(prop, stack)
				}
				out[key] = resolved
				continue
			}
		case "items", "not", "additionalProperties":
			if _, ok := v.(map[string]any); ok {
				out[key] = r.resolveSchema(v, stack)
				continue
			}
		case "allOf", "oneOf", "anyOf":
			if list, ok := v.([]any); ok {
				resolved := make([]any, len(list))
				for i, item := range list {
					resolved[i] = r.resolveSchema(item, stack)
				}
				out[key] = resolved
				continue
			}
		}
		out[key] = v
	}
	return out
}

func asSchema(value any) Schema {
	if schema, ok := value.(map[string]any); ok {
		return schema
	}
	return nil
}

func schemaType(schema Schema) string {
	switch t := schema["type"].(type) {
	case string:
		return t
	case []any:
		for _, item := range t {
			if s, ok := item.(string); ok && s != "null" {
				return s
			}
		}
		return ""
	}
	if schema["properties"] != nil || schema["additionalProperties"] != nil {
		return "object"
	}
	if schema["items"] != nil {
		return "array"
	}
	return ""
}

// GenerateExample builds example data for a (resolved) schema.
func GenerateExample(schema Schema) any {
	return generateExample(schema, 0)
}

func generateExample(schema Schema, depth int) any {
	if schema == nil || depth > maxExampleDepth {
		return nil
	}
	if example, ok := schema["example"]; ok && example != nil {
		return example
	}
	if examples, ok := schema["examples"].([]any); ok && len(examples) > 0 {
		return examples[0]
	}
	if value, ok := schema["const"]; ok && value != nil {
		return value
	}
	if value, ok := schema["default"]; ok && value != nil {
		return value
	}
	if enum, ok := schema["enum"].([]any); ok && len(enum) > 0 {
		return enum[0]
	}
	if _, ok := schema["$ref"]; ok && len(schema) == 1 {
		return nil // unresolved / recursive reference
	}

	if allOf, ok := schema["allOf"].([]any); ok && len(allOf) > 0 {
		parts := make([]any, len(allOf))
		allObjects := true
		for i, part := range allOf {
			parts[i] = generateExample(asSchema(part), depth+1)
			if _, ok := parts[i].(map[string]any); !ok {
				allObjects = false
			}
		}
		if allObjects {
			result := map[string]any{}
			for _, part := range parts {
				for k, v := range part.(map[string]any) {
					result[k] = v
				}
			}
			if schema["properties"] != nil {
				rest := Schema{}
				for k, v := range schema {
					if k != "allOf" {
						rest[k] = v
					}
				}
				if own, ok := generateExample(rest, depth+1).(map[string]any); ok {
					for k, v := range own {
						result[k] = v
					}
				}
			}
			return result
		}
		for _, part := range parts {
			if part != nil {
				return part
			}
		}
		return nil
	}
	choices, _ := schema["oneOf"].([]any)
	if len(choices) == 0 {
		choices, _ = schema["anyOf"].([]any)
	}
	if len(choices) > 0 {
		choice := asSchema(choices[0])
		for _, c := range choices {
			if s := asSchema(c); s != nil && schemaType(s) != "null" {
				choice = s
				break
			}
		}
		return generateExample(choice, depth+1)
	}

	switch schemaType(schema) {
	case "object":
		result := map[string]any{}
		props, hasProps := schema["properties"].(map[string]any)
		for name, prop := range props {
			result[name] = generateExample(asSchema(prop), depth+1)
		}
		if !hasProps {
			if additional := asSchema(schema["additionalProperties"]); additional != nil {
				result["key"] = generateExample(additional, depth+1)
			}
		}
		return result
	case "array":
		if items := asSchema(schema["items"]); items != nil {
			return []any{generateExample(items, depth+1)}
		}
		return []any{}
	case "integer":
		if minimum, ok := schema["minimum"].(float64); ok {
			return math.Ceil(minimum)
		}
		return 1
	case "number":
		if minimum, ok := schema["minimum"].(float64); ok {
			return minimum
		}
		return 1.5
	case "boolean":
		return true
	case "string":
		return stringExample(stringOf(schema["format"]))
	case "file":
		return "<file>"
	}
	return nil
}

func stringExample(format string) string {
	switch format {
	case "date-time":
		return "2024-01-01T00:00:00Z"
	case "date":
		return "2024-01-01"
	case "time":
		return "00:00:00"
	case "email":
		return "user@example.com"
	case "uuid":
		return "123e4567-e89b-12d3-a456-426614174000"
	case "uri", "url":
		return "https://example.com"
	case "hostname":
		return "example.com"
	case "ipv4":
		return "192.168.0.1"
	case "ipv6":
		return "::1"
	case "byte":
		return "ZXhhbXBsZQ=="
	case "binary":
		return "<binary>"
	case "password":
		return "********"
	}
	return "string"
}

// helpers

func stringOf(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return fmt.Sprint(value)
}

func truthy(value any) bool {
	b, ok := value.(bool)
	return ok && b
}

func firstString(value any) string {
	if list, ok := value.([]any); ok && len(list) > 0 {
		if s, ok := list[0].(string); ok {
			return s
		}
	}
	return ""
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// paramValue renders a parameter example the way it appears in a URL or header.
func paramValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			parts[i] = paramValue(item)
		}
		return strings.Join(parts, ",")
	case map[string]any:
		return marshalJSON(v, false)
	case int:
		return strconv.Itoa(v)
	}
	return stringOf(value)
}

// marshalJSON encodes like JSON.stringify (no HTML escaping).
func marshalJSON(value any, indent bool) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(buf.String(), "\n")
}
