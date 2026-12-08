package httputil

import (
	"io"
	"net/http"
	"testing"
)

func TestGenerateRequestID(t *testing.T) {
	id1 := GenerateRequestID()
	id2 := GenerateRequestID()

	if id1 == "" {
		t.Error("GenerateRequestID returned empty string")
	}

	if len(id1) != 8 {
		t.Errorf("Expected ID length of 8, got %d", len(id1))
	}

	// IDs should be different
	if id1 == id2 {
		t.Error("GenerateRequestID returned same ID twice")
	}
}

func TestMakeHTTPRequest_InvalidURL(t *testing.T) {
	_, _, _, err := MakeHTTPRequest("://invalid-url", []byte("test"), "test-id", "", "", "")
	if err == nil {
		t.Error("Expected error for invalid URL, got nil")
	}
}

func TestCollectLogsForRequest(t *testing.T) {
	// This test is skipped because it requires a real logstore
	// The function is tested indirectly through integration tests
	t.Skip("Requires logstore setup")
}

func TestContainsErrorsKey(t *testing.T) {
	tests := []struct {
		name     string
		data     any
		expected bool
	}{
		{
			name:     "no errors",
			data:     map[string]any{"data": "value"},
			expected: false,
		},
		{
			name:     "has errors key",
			data:     map[string]any{"errors": []any{map[string]any{"message": "error"}}},
			expected: true,
		},
		{
			name:     "empty errors",
			data:     map[string]any{"errors": []any{}},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hasErrors, _, _ := ContainsErrorsKey(tt.data, "")
			if hasErrors != tt.expected {
				t.Errorf("Expected hasErrors=%v, got %v", tt.expected, hasErrors)
			}
		})
	}
}

func TestMakeHTTPRequestWithMethod(t *testing.T) {
	var gotMethod, gotContentType, gotBody string
	server := newReachableServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotContentType = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusAccepted)
	}))

	status, _, _, err := MakeHTTPRequestWithMethod("get", server.URL, nil, "rid", "", "", "")
	if err != nil || status != http.StatusAccepted || gotMethod != "GET" || gotContentType != "" || gotBody != "" {
		t.Fatalf("GET: status=%d err=%v method=%s ct=%q body=%q", status, err, gotMethod, gotContentType, gotBody)
	}
	_, _, _, err = MakeHTTPRequestWithMethod("PATCH", server.URL, []byte("a=b"), "rid", "", "", "", map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	if err != nil || gotMethod != "PATCH" || gotContentType != "application/x-www-form-urlencoded" || gotBody != "a=b" {
		t.Fatalf("PATCH: err=%v method=%s ct=%q body=%q", err, gotMethod, gotContentType, gotBody)
	}
	_, _, _, err = MakeHTTPRequest(server.URL, []byte("{}"), "rid", "", "", "")
	if err != nil || gotMethod != "POST" || gotContentType != "application/json" {
		t.Fatalf("legacy POST: err=%v method=%s ct=%q", err, gotMethod, gotContentType)
	}
	if _, _, _, err := MakeHTTPRequestWithMethod("CONNECT", server.URL, nil, "rid", "", "", ""); err == nil {
		t.Fatal("expected unsupported method error")
	}
}
