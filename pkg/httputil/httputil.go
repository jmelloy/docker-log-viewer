package httputil

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"docker-log-parser/pkg/logs"
	"docker-log-parser/pkg/logstore"
	"docker-log-parser/pkg/utils"
)

// GenerateRequestID generates a random 8-character hex string for request tracking
func GenerateRequestID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// ResolveRequestURL resolves an optional endpoint against the configured server URL.
func ResolveRequestURL(serverURL, endpoint string) (string, error) {
	base, err := url.Parse(strings.TrimSpace(serverURL))
	if err != nil {
		return "", fmt.Errorf("invalid server URL: %w", err)
	}
	ref, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil {
		return "", fmt.Errorf("invalid request URL: %w", err)
	}
	resolved := base.ResolveReference(ref)
	if (resolved.Scheme != "http" && resolved.Scheme != "https") || resolved.Hostname() == "" || resolved.User != nil {
		return "", fmt.Errorf("request URL must use HTTP or HTTPS with a host and no embedded credentials")
	}
	return resolved.String(), nil
}

// MakeHTTPRequest executes an HTTP POST request with the given parameters
// Returns: statusCode, responseBody, responseHeaders (as JSON), error
func MakeHTTPRequest(url string, data []byte, requestID, bearerToken, devID, experimentalMode string, customHeaders ...map[string]string) (int, string, string, error) {
	return MakeHTTPRequestWithMethod("POST", url, data, requestID, bearerToken, devID, experimentalMode, customHeaders...)
}

// allowedMethods are the HTTP methods the request pipeline may send.
var allowedMethods = map[string]bool{
	"GET": true, "PUT": true, "POST": true, "DELETE": true,
	"OPTIONS": true, "HEAD": true, "PATCH": true, "TRACE": true,
}

// NormalizeMethod upper-cases an HTTP method, defaulting to POST, and rejects unknown methods.
func NormalizeMethod(method string) (string, error) {
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		return "POST", nil
	}
	if !allowedMethods[method] {
		return "", fmt.Errorf("unsupported HTTP method %q", method)
	}
	return method, nil
}

// MakeHTTPRequestWithMethod executes an HTTP request with an explicit method.
// An empty body is sent without a Content-Type unless one is supplied in customHeaders.
func MakeHTTPRequestWithMethod(method, url string, data []byte, requestID, bearerToken, devID, experimentalMode string, customHeaders ...map[string]string) (int, string, string, error) {
	method, err := NormalizeMethod(method)
	if err != nil {
		return 0, "", "", err
	}
	for _, headers := range customHeaders {
		if err := ValidateHeaders(headers); err != nil {
			return 0, "", "", err
		}
	}
	// Replace localhost with host.docker.internal if running in Docker
	url = utils.ReplaceLocalhostWithDockerHost(url)

	var body io.Reader
	if len(data) > 0 {
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return 0, "", "", err
	}

	if len(data) > 0 || method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Request-Id", requestID)

	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	if devID != "" {
		req.Header.Set("X-GlueDev-UserID", devID)
	}
	if experimentalMode != "" {
		req.Header.Set("x-glue-experimental-mode", experimentalMode)
	}

	for name, value := range MergeHeaders(customHeaders...) {
		req.Header.Set(name, value)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", "", err
	}
	defer resp.Body.Close()

	// Capture response headers as JSON
	headersJSON, _ := json.Marshal(resp.Header)

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "", string(headersJSON), err
	}

	return resp.StatusCode, string(bodyBytes), string(headersJSON), nil
}

// CollectLogsForRequest searches the log store for logs matching the given request ID
func CollectLogsForRequest(requestID string, logStore *logstore.LogStore, timeout time.Duration) []logs.ContainerMessage {
	// Wait for logs to arrive
	time.Sleep(timeout)

	// Search LogStore for matching request ID
	filters := []logstore.FieldFilter{
		{Name: "request_id", Value: requestID},
	}
	storeResults := logStore.SearchByFields(filters, 100000)

	// Convert pointers to values
	collected := make([]logs.ContainerMessage, 0, len(storeResults))
	for _, storeMsg := range storeResults {
		collected = append(collected, *storeMsg)
	}

	return collected
}

// ContainsErrorsKey recursively checks if the data contains an "errors" key
// Returns: hasErrors, errorMessage, keyPath
func ContainsErrorsKey(data any, key string) (bool, string, string) {
	errors := map[string]string{}

	switch v := data.(type) {
	case map[string]any:
		if _, exists := v["errors"]; exists {
			if errors, ok := v["errors"].([]any); ok && len(errors) > 0 {
				if first, ok := errors[0].(map[string]any); ok {
					message, _ := json.Marshal(first)
					return true, string(message), key
				}
			}
			return true, "Unknown error", key
		}
		for k, value := range v {
			if hasErrors, message, key := ContainsErrorsKey(value, fmt.Sprintf("%s.%s", key, k)); hasErrors {
				return true, message, key
			}
		}
	case []any:
		for i, item := range v {
			if hasErrors, message, key := ContainsErrorsKey(item, fmt.Sprintf("%s.[%d]", key, i)); hasErrors {
				errors[key] = message
			}
		}
	}
	if len(errors) > 0 {
		var errorsString strings.Builder
		for k, v := range errors {
			errorsString.WriteString(fmt.Sprintf("%s: %s\n", k, v))
		}
		return true, errorsString.String(), ""
	}
	return false, "", key
}
