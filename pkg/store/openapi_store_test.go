package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

func TestOpenAPISpecStore(t *testing.T) {
	s, err := NewStore(filepath.Join(t.TempDir(), "openapi.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	serverID, err := s.CreateServer(&Server{Name: "api", URL: "https://api.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	sid := uint(serverID)
	specID, err := s.CreateOpenAPISpec(&OpenAPISpec{Name: "Pets", Title: "Petstore", EndpointCount: 2, RawSpec: `{"openapi":"3.0.0"}`, ServerID: &sid})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := s.GetOpenAPISpec(specID)
	if err != nil || spec == nil || spec.Server == nil || spec.RawSpec == "" {
		t.Fatalf("get spec: %+v %v", spec, err)
	}
	list, err := s.ListOpenAPISpecs()
	if err != nil || len(list) != 1 || list[0].RawSpec != "" || list[0].Name != "Pets" {
		t.Fatalf("list specs: %+v %v", list, err)
	}

	spec.Name, spec.ServerID = "Renamed", nil
	if err := s.UpdateOpenAPISpec(spec); err != nil {
		t.Fatal(err)
	}
	if spec, _ = s.GetOpenAPISpec(specID); spec.Name != "Renamed" || spec.ServerID != nil {
		t.Fatalf("update spec: %+v", spec)
	}

	link := uint(specID)
	sampleID, err := s.CreateSampleQuery(&SampleQuery{Name: "list", Method: "GET", OpenAPISpecID: &link, OpenAPIOperation: "GET /pets", SamplePrompt: "Call GET /pets."})
	if err != nil {
		t.Fatal(err)
	}
	reqID, err := s.CreateRequest(&Request{RequestIDHeader: "r1", Method: "GET", OpenAPISpecID: &link, OpenAPIOperation: "GET /pets", ExecutedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRequest(&Request{RequestIDHeader: "r2", ExecutedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	requests, err := s.ListRequestsByOpenAPISpec(specID)
	if err != nil || len(requests) != 1 || requests[0].DisplayName != "GET /pets" {
		t.Fatalf("requests by spec: %+v %v", requests, err)
	}
	samples, err := s.ListSampleQueriesByOpenAPISpec(specID)
	if err != nil || len(samples) != 1 || samples[0].ID != uint(sampleID) || samples[0].SamplePrompt == "" {
		t.Fatalf("samples by spec: %+v %v", samples, err)
	}

	// Updating a sample keeps (or replaces) the OpenAPI fields.
	sample, _ := s.GetSampleQuery(sampleID)
	sample.Method, sample.OpenAPISpecID, sample.OpenAPIOperation, sample.SamplePrompt = "", nil, "", ""
	if err := s.UpdateSampleQuery(sample); err != nil {
		t.Fatal(err)
	}
	if sample, _ = s.GetSampleQuery(sampleID); sample.Method != "" || sample.OpenAPISpecID != nil {
		t.Fatalf("sample OpenAPI fields not cleared: %+v", sample)
	}

	detail, err := s.GetRequestDetail(reqID)
	if err != nil || detail.OpenAPISpec == nil || detail.OpenAPISpec.RawSpec != "" {
		t.Fatalf("detail spec: %+v %v", detail, err)
	}

	if err := s.UpdateRequestOpenAPILink(reqID, nil, "", ""); err != nil {
		t.Fatal(err)
	}
	if req, _ := s.GetRequest(reqID); req.OpenAPISpecID != nil || req.OpenAPIOperation != "" || req.Method != "GET" {
		t.Fatalf("unlink: %+v", req)
	}

	if err := s.DeleteOpenAPISpec(specID); err != nil {
		t.Fatal(err)
	}
	if spec, _ := s.GetOpenAPISpec(specID); spec != nil {
		t.Fatal("spec not deleted")
	}
}

func TestOpenAPIMigrationReversible(t *testing.T) {
	s, err := NewStore(filepath.Join(t.TempDir(), "migrate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sqlDB, err := s.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(sqlDB, "migrations", 27); err != nil {
		t.Fatalf("down: %v", err)
	}
	if err := goose.Up(sqlDB, "migrations"); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
