package store

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"docker-log-parser/pkg/logs"
	"docker-log-parser/pkg/sqlexplain"

	"github.com/pressly/goose/v3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

//go:embed migrations/*.sql
var embedMigrations embed.FS

// Store manages the SQLite database for request tracking
type Store struct {
	db *gorm.DB
}

// Database represents a database connection configuration for EXPLAIN queries
type Database struct {
	ID               uint           `gorm:"primaryKey" json:"id"`
	Name             string         `gorm:"not null" json:"name"`
	ConnectionString string         `gorm:"not null;column:connection_string" json:"connectionString"`
	DatabaseType     string         `gorm:"not null;column:database_type;default:postgresql" json:"databaseType"`
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
	DeletedAt        gorm.DeletedAt `gorm:"index" json:"-"`
}

func (Database) TableName() string {
	return "databases"
}

// Server represents a server configuration with URL and authentication
type Server struct {
	Headers           map[string]string `gorm:"serializer:json;type:text" json:"headers,omitempty"`
	ID                uint              `gorm:"primaryKey" json:"id"`
	Name              string            `gorm:"not null" json:"name"`
	URL               string            `gorm:"not null" json:"url"`
	BearerToken       string            `gorm:"column:bearer_token" json:"bearerToken,omitempty"`
	DevID             string            `gorm:"column:dev_id" json:"devId,omitempty"`
	ExperimentalMode  string            `gorm:"column:experimental_mode" json:"experimentalMode,omitempty"`
	DefaultDatabaseID *uint             `gorm:"column:default_database_id;index" json:"defaultDatabaseId,omitempty"`
	DefaultDatabase   *Database         `gorm:"foreignKey:DefaultDatabaseID" json:"defaultDatabase,omitempty"`
	CreatedAt         time.Time         `json:"createdAt"`
	UpdatedAt         time.Time         `json:"updatedAt"`
	DeletedAt         gorm.DeletedAt    `gorm:"index" json:"-"`
}

// SampleQuery represents a saved GraphQL/API request template (sample query)
type SampleQuery struct {
	Headers     map[string]string `gorm:"serializer:json;type:text" json:"headers,omitempty"`
	URLOverride string            `gorm:"column:url_override" json:"urlOverride,omitempty"`
	ID          uint              `gorm:"primaryKey" json:"id"`
	Name        string            `gorm:"not null" json:"name"`
	ServerID    *uint             `gorm:"column:server_id;index" json:"serverId,omitempty"`
	Server      *Server           `gorm:"foreignKey:ServerID" json:"server,omitempty"`
	RequestData string            `gorm:"not null;column:request_data" json:"requestData"`
	// OpenAPI linkage: the HTTP method (empty = POST), source spec/operation and generated prompt.
	Method           string         `gorm:"column:method" json:"method,omitempty"`
	OpenAPISpecID    *uint          `gorm:"column:openapi_spec_id;index" json:"openapiSpecId,omitempty"`
	OpenAPIOperation string         `gorm:"column:openapi_operation" json:"openapiOperation,omitempty"`
	SamplePrompt     string         `gorm:"column:sample_prompt" json:"samplePrompt,omitempty"`
	DisplayName      string         `gorm:"-" json:"displayName"` // Computed field, not stored in DB
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
	DeletedAt        gorm.DeletedAt `gorm:"index" json:"-"`
}

func (SampleQuery) TableName() string {
	return "sample_requests"
}

// Request represents a single request execution
type Request struct {
	Headers             map[string]string `gorm:"serializer:json;type:text" json:"headers,omitempty"`
	URL                 string            `json:"url,omitempty"`
	ID                  uint              `gorm:"primaryKey" json:"id"`
	SampleID            *uint             `gorm:"column:sample_id;index" json:"sampleId,omitempty"`
	ServerID            *uint             `gorm:"column:server_id;index" json:"serverId,omitempty"`
	Server              *Server           `gorm:"foreignKey:ServerID" json:"server,omitempty"`
	RequestIDHeader     string            `gorm:"not null;column:request_id_header" json:"requestIdHeader"`
	RequestBody         string            `gorm:"column:request_body" json:"requestBody,omitempty"`
	StatusCode          int               `gorm:"column:status_code" json:"statusCode"`
	DurationMS          int64             `gorm:"column:duration_ms" json:"durationMs"`
	ResponseBody        string            `gorm:"column:response_body" json:"responseBody,omitempty"`
	ResponseHeaders     string            `gorm:"column:response_headers" json:"responseHeaders,omitempty"`
	Error               string            `json:"error,omitempty"`
	IsSync              bool              `gorm:"column:is_sync;index;default:false" json:"isSync"`
	Name                string            `gorm:"column:name" json:"name"`
	DisplayName         string            `gorm:"-" json:"displayName"` // Computed field, not stored in DB
	BearerTokenOverride string            `gorm:"column:bearer_token_override" json:"bearerTokenOverride,omitempty"`
	DevIDOverride       string            `gorm:"column:dev_id_override" json:"devIdOverride,omitempty"`
	Method              string            `gorm:"column:method" json:"method,omitempty"`
	OpenAPISpecID       *uint             `gorm:"column:openapi_spec_id;index" json:"openapiSpecId,omitempty"`
	OpenAPIOperation    string            `gorm:"column:openapi_operation" json:"openapiOperation,omitempty"`
	SamplePrompt        string            `gorm:"column:sample_prompt" json:"samplePrompt,omitempty"`
	ExecutedAt          time.Time         `gorm:"not null;column:executed_at;index" json:"executedAt"`
	CreatedAt           time.Time         `json:"createdAt"`
	UpdatedAt           time.Time         `json:"updatedAt"`
	DeletedAt           gorm.DeletedAt    `gorm:"index" json:"-"`
}

func (Request) TableName() string {
	return "requests"
}

// OpenAPISpec is an uploaded OpenAPI/Swagger document that requests can be generated from.
type OpenAPISpec struct {
	ID            uint           `gorm:"primaryKey" json:"id"`
	Name          string         `gorm:"not null" json:"name"`
	Title         string         `json:"title"`
	Version       string         `json:"version"`
	SpecVersion   string         `gorm:"column:spec_version" json:"specVersion"`
	BaseURL       string         `gorm:"column:base_url" json:"baseUrl"`
	EndpointCount int            `gorm:"column:endpoint_count" json:"endpointCount"`
	RawSpec       string         `gorm:"not null;column:raw_spec" json:"rawSpec,omitempty"`
	ServerID      *uint          `gorm:"column:server_id;index" json:"serverId,omitempty"`
	Server        *Server        `gorm:"foreignKey:ServerID" json:"server,omitempty"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
	DeletedAt     gorm.DeletedAt `gorm:"index" json:"-"`
}

func (OpenAPISpec) TableName() string {
	return "openapi_specs"
}

// RequestLogMessages represents a log entry from an execution
type RequestLogMessages struct {
	ID          uint           `gorm:"primaryKey" json:"id"`
	RequestID   uint           `gorm:"not null;column:request_id;index" json:"requestId"`
	ContainerID string         `gorm:"not null;column:container_id" json:"containerId"`
	Timestamp   time.Time      `gorm:"not null" json:"timestamp"`
	Level       string         `json:"level"`
	Message     string         `json:"message"`
	RawLog      string         `gorm:"column:raw_log" json:"rawLog"`
	Fields      string         `json:"fields"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

func (RequestLogMessages) TableName() string {
	return "request_log_messages"
}

// ContainerRetention represents log retention settings for a container
type ContainerRetention struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	ContainerName  string    `gorm:"not null;uniqueIndex" json:"containerName"`
	RetentionType  string    `gorm:"not null" json:"retentionType"`  // "count" or "time"
	RetentionValue int       `gorm:"not null" json:"retentionValue"` // number of logs or seconds
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (ContainerRetention) TableName() string {
	return "container_retention"
}

// EKSCluster is a saved EKS cluster whose pod logs are streamed.
type EKSCluster struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	Name          string    `gorm:"not null;uniqueIndex" json:"name"` // unique label
	ClusterName   string    `json:"clusterName"`                      // EKS cluster name; empty = Name
	Region        string    `gorm:"not null" json:"region"`
	Profile       string    `json:"profile"`
	Namespace     string    `json:"namespace"`
	LabelSelector string    `json:"labelSelector"`
	SinceMinutes  int       `json:"sinceMinutes"`
	Enabled       bool      `json:"enabled"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (EKSCluster) TableName() string {
	return "eks_clusters"
}

// SQLQuery represents a SQL query extracted from logs
type SQLQuery struct {
	ID               uint           `gorm:"primaryKey;autoIncrement" json:"id"`
	RequestID        uint           `gorm:"not null;column:request_id;index" json:"requestId"`
	Query            string         `gorm:"not null" json:"query"`
	NormalizedQuery  string         `gorm:"not null;column:normalized_query" json:"normalizedQuery"`
	QueryHash        string         `gorm:"column:query_hash;index" json:"queryHash,omitempty"`
	DurationMS       float64        `gorm:"column:duration_ms" json:"durationMs"`
	QueriedTable     string         `gorm:"column:table_name" json:"tableName"`
	Operation        string         `json:"operation"`
	Rows             int            `json:"rows"`
	Variables        string         `gorm:"column:variables" json:"variables,omitempty"` // Stored db.vars for EXPLAIN
	GraphQLOperation string         `gorm:"column:gql_operation" json:"graphqlOperation,omitempty"`
	ExplainPlan      string         `gorm:"column:explain_plan" json:"explainPlan,omitempty"`
	LogRequestID     string         `gorm:"column:log_request_id" json:"logRequestId,omitempty"`
	SpanID           string         `gorm:"column:span_id" json:"spanId,omitempty"`
	TraceID          string         `gorm:"column:trace_id" json:"traceId,omitempty"`
	LogFields        string         `gorm:"column:log_fields" json:"logFields,omitempty"` // JSON object of all other log fields
	CreatedAt        time.Time      `json:"createdAt"`
	UpdatedAt        time.Time      `json:"updatedAt"`
	DeletedAt        gorm.DeletedAt `gorm:"index" json:"-"`
	ContainerID      string         `gorm:"-" json:"containerId"`
}

func (SQLQuery) TableName() string {
	return "request_sql_statements"
}

func (q SQLQuery) DisplayName() string {
	return fmt.Sprintf("%s on %s", q.Operation, q.QueriedTable)
}

// RequestDetailResponse includes execution with related logs and SQL analysis
type RequestDetailResponse struct {
	Execution     Request                   `json:"execution"`
	Request       *SampleQuery              `json:"request,omitempty"`
	Logs          []RequestLogMessages      `json:"logs"`
	SQLQueries    []SQLQuery                `json:"sqlQueries"`
	SQLAnalysis   *SQLAnalysis              `json:"sqlAnalysis,omitempty"`
	IndexAnalysis *sqlexplain.IndexAnalysis `json:"indexAnalysis,omitempty"`
	Server        *Server                   `json:"server,omitempty"`
	OpenAPISpec   *OpenAPISpec              `json:"openapiSpec,omitempty"`
	DevID         string                    `json:"devId,omitempty"`
	DisplayName   string                    `json:"displayName"` // Computed field
}

// SQLAnalysis provides statistics about SQL queries
type SQLAnalysis struct {
	TotalQueries   int                `json:"totalQueries"`
	UniqueQueries  int                `json:"uniqueQueries"`
	AvgDuration    float64            `json:"avgDuration"`
	TotalDuration  float64            `json:"totalDuration"`
	TablesAccessed map[string]int     `json:"tablesAccessed"`
	NPlusOneIssues []QueryGroupResult `json:"nPlusOneIssues,omitempty"`
}

// QueryGroupResult represents grouped query statistics
type QueryGroupResult struct {
	NormalizedQuery string  `json:"normalizedQuery"`
	Count           int     `json:"count"`
	AvgDuration     float64 `json:"avgDuration"`
	Example         string  `json:"example"`
}

// SQLQueryDetail represents detailed information about a specific SQL query
type SQLQueryDetail struct {
	QueryHash         string                    `json:"queryHash"`
	Query             string                    `json:"query"`
	NormalizedQuery   string                    `json:"normalizedQuery"`
	Operation         string                    `json:"operation"`
	TableName         string                    `json:"tableName"`
	TotalExecutions   int                       `json:"totalExecutions"`
	AvgDuration       float64                   `json:"avgDuration"`
	MinDuration       float64                   `json:"minDuration"`
	MaxDuration       float64                   `json:"maxDuration"`
	ExplainPlan       string                    `json:"explainPlan,omitempty"`
	Variables         string                    `json:"variables,omitempty"`
	IndexAnalysis     *sqlexplain.IndexAnalysis `json:"indexAnalysis,omitempty"`
	RelatedExecutions []ExecutionReference      `json:"relatedExecutions"`
}

// ExecutionReference represents a minimal reference to an execution
type ExecutionReference struct {
	ID              int64     `json:"id"`
	DisplayName     string    `json:"displayName"`
	RequestIDHeader string    `json:"requestIdHeader"`
	DurationMS      float64   `json:"durationMs"`
	ExecutedAt      time.Time `json:"executedAt"`
	StatusCode      int       `json:"statusCode"`
}

// NewStore creates a new store and initializes the database
func NewStore(dbPath string) (*Store, error) {
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Get underlying SQL DB for migrations
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("failed to get SQL DB: %w", err)
	}

	// Enable foreign keys
	_, err = sqlDB.Exec("PRAGMA foreign_keys = ON")
	if err != nil {
		return nil, fmt.Errorf("failed to enable foreign keys: %w", err)
	}

	// Run migrations using goose
	goose.SetBaseFS(embedMigrations)
	if err := goose.SetDialect("sqlite3"); err != nil {
		return nil, fmt.Errorf("failed to set goose dialect: %w", err)
	}

	if err := goose.Up(sqlDB, "migrations"); err != nil {
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	return &Store{db: db}, nil
}

// Close closes the database connection
func (s *Store) Close() error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// CreateSampleQuery creates a new request template
func (s *Store) CreateSampleQuery(req *SampleQuery) (int64, error) {
	result := s.db.Create(req)
	if result.Error != nil {
		return 0, fmt.Errorf("failed to create request: %w", result.Error)
	}
	return int64(req.ID), nil
}

// GetSampleQuery retrieves a sample query by ID
func (s *Store) GetSampleQuery(id int64) (*SampleQuery, error) {
	var req SampleQuery
	result := s.db.Preload("Server").First(&req, id)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get request: %w", result.Error)
	}
	// Compute displayName
	req.DisplayName = computeDisplayName(req.Name, req.RequestData)
	return &req, nil
}

// ListSampleQueries retrieves all sample queries
func (s *Store) ListSampleQueries() ([]SampleQuery, error) {
	var sampleQueries []SampleQuery
	result := s.db.Preload("Server").Order("updated_at DESC").Find(&sampleQueries)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to list sample queries: %w", result.Error)
	}
	// Compute displayName for each sample query
	for i := range sampleQueries {
		sampleQueries[i].DisplayName = computeDisplayName(sampleQueries[i].Name, sampleQueries[i].RequestData)
	}
	return sampleQueries, nil
}

// UpdateSampleQuery replaces editable fields without changing execution history.
func (s *Store) UpdateSampleQuery(req *SampleQuery) error {
	result := s.db.Model(&SampleQuery{}).Where("id = ?", req.ID).
		Select("Name", "ServerID", "URLOverride", "RequestData", "Headers",
			"Method", "OpenAPISpecID", "OpenAPIOperation", "SamplePrompt").Updates(req)
	if result.Error != nil {
		return fmt.Errorf("failed to update saved request: %w", result.Error)
	}
	return nil
}

// DeleteSampleQuery deletes a sample query
func (s *Store) DeleteSampleQuery(id int64) error {
	result := s.db.Delete(&SampleQuery{}, id)
	if result.Error != nil {
		return fmt.Errorf("failed to delete request: %w", result.Error)
	}
	return nil
}

// CreateOpenAPISpec stores an uploaded OpenAPI document.
func (s *Store) CreateOpenAPISpec(spec *OpenAPISpec) (int64, error) {
	if err := s.db.Create(spec).Error; err != nil {
		return 0, fmt.Errorf("failed to create OpenAPI spec: %w", err)
	}
	return int64(spec.ID), nil
}

// GetOpenAPISpec retrieves an OpenAPI spec (including the raw document) by ID.
func (s *Store) GetOpenAPISpec(id int64) (*OpenAPISpec, error) {
	var spec OpenAPISpec
	result := s.db.Preload("Server").First(&spec, id)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get OpenAPI spec: %w", result.Error)
	}
	return &spec, nil
}

// ListOpenAPISpecs lists OpenAPI specs without their raw documents.
func (s *Store) ListOpenAPISpecs() ([]OpenAPISpec, error) {
	var specs []OpenAPISpec
	result := s.db.Preload("Server").Omit("raw_spec").Order("updated_at DESC").Find(&specs)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to list OpenAPI specs: %w", result.Error)
	}
	return specs, nil
}

// UpdateOpenAPISpec replaces the editable fields of an OpenAPI spec.
func (s *Store) UpdateOpenAPISpec(spec *OpenAPISpec) error {
	result := s.db.Model(&OpenAPISpec{}).Where("id = ?", spec.ID).
		Select("Name", "Title", "Version", "SpecVersion", "BaseURL", "EndpointCount", "RawSpec", "ServerID").Updates(spec)
	if result.Error != nil {
		return fmt.Errorf("failed to update OpenAPI spec: %w", result.Error)
	}
	return nil
}

// DeleteOpenAPISpec soft-deletes an OpenAPI spec. Linked requests keep their
// openapi_spec_id/operation for history.
func (s *Store) DeleteOpenAPISpec(id int64) error {
	if err := s.db.Delete(&OpenAPISpec{}, id).Error; err != nil {
		return fmt.Errorf("failed to delete OpenAPI spec: %w", err)
	}
	return nil
}

// ListRequestsByOpenAPISpec lists executions generated from an OpenAPI spec.
func (s *Store) ListRequestsByOpenAPISpec(specID int64) ([]Request, error) {
	var requests []Request
	result := s.db.Where("openapi_spec_id = ?", specID).Order("executed_at DESC").Find(&requests)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to list requests: %w", result.Error)
	}
	for i := range requests {
		requests[i].DisplayName = computeDisplayName(requests[i].Name, requests[i].RequestBody)
		if requests[i].DisplayName == "Unknown" && requests[i].OpenAPIOperation != "" {
			requests[i].DisplayName = requests[i].OpenAPIOperation
		}
	}
	return requests, nil
}

// ListSampleQueriesByOpenAPISpec lists saved requests generated from an OpenAPI spec.
func (s *Store) ListSampleQueriesByOpenAPISpec(specID int64) ([]SampleQuery, error) {
	var samples []SampleQuery
	result := s.db.Preload("Server").Where("openapi_spec_id = ?", specID).Order("updated_at DESC").Find(&samples)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to list sample queries: %w", result.Error)
	}
	for i := range samples {
		samples[i].DisplayName = computeDisplayName(samples[i].Name, samples[i].RequestData)
	}
	return samples, nil
}

// UpdateRequestOpenAPILink associates an existing execution with an OpenAPI operation.
func (s *Store) UpdateRequestOpenAPILink(requestID int64, specID *uint, operation, prompt string) error {
	result := s.db.Model(&Request{}).Where("id = ?", requestID).
		Select("OpenAPISpecID", "OpenAPIOperation", "SamplePrompt").
		Updates(&Request{OpenAPISpecID: specID, OpenAPIOperation: operation, SamplePrompt: prompt})
	if result.Error != nil {
		return fmt.Errorf("failed to link request to OpenAPI spec: %w", result.Error)
	}
	return nil
}

// CreateServer creates a new server configuration
func (s *Store) CreateServer(server *Server) (int64, error) {
	result := s.db.Create(server)
	if result.Error != nil {
		return 0, fmt.Errorf("failed to create server: %w", result.Error)
	}
	return int64(server.ID), nil
}

// GetServer retrieves a server by ID
func (s *Store) GetServer(id int64) (*Server, error) {
	var server Server
	result := s.db.Preload("DefaultDatabase").First(&server, id)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get server: %w", result.Error)
	}
	return &server, nil
}

// ListServers retrieves all servers
func (s *Store) ListServers() ([]Server, error) {
	var servers []Server
	result := s.db.Preload("DefaultDatabase").Order("name").Find(&servers)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to list servers: %w", result.Error)
	}
	return servers, nil
}

// UpdateServer updates a server configuration
func (s *Store) UpdateServer(server *Server) error {
	result := s.db.Save(server)
	if result.Error != nil {
		return fmt.Errorf("failed to update server: %w", result.Error)
	}
	return nil
}

// DeleteServer deletes a server
func (s *Store) DeleteServer(id int64) error {
	result := s.db.Delete(&Server{}, id)
	if result.Error != nil {
		return fmt.Errorf("failed to delete server: %w", result.Error)
	}
	return nil
}

// CreateDatabaseURL creates a new database URL configuration
func (s *Store) CreateDatabaseURL(dbURL *Database) (int64, error) {
	result := s.db.Create(dbURL)
	if result.Error != nil {
		return 0, fmt.Errorf("failed to create database URL: %w", result.Error)
	}
	return int64(dbURL.ID), nil
}

// GetDatabaseURL retrieves a database URL by ID
func (s *Store) GetDatabaseURL(id int64) (*Database, error) {
	var dbURL Database
	result := s.db.First(&dbURL, id)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get database URL: %w", result.Error)
	}
	return &dbURL, nil
}

// ListDatabaseURLs retrieves all database URLs
func (s *Store) ListDatabaseURLs() ([]Database, error) {
	var dbURLs []Database
	result := s.db.Order("name").Find(&dbURLs)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to list database URLs: %w", result.Error)
	}
	return dbURLs, nil
}

// UpdateDatabaseURL updates a database URL configuration
func (s *Store) UpdateDatabaseURL(dbURL *Database) error {
	result := s.db.Save(dbURL)
	if result.Error != nil {
		return fmt.Errorf("failed to update database URL: %w", result.Error)
	}
	return nil
}

// DeleteDatabaseURL deletes a database URL
func (s *Store) DeleteDatabaseURL(id int64) error {
	result := s.db.Delete(&Database{}, id)
	if result.Error != nil {
		return fmt.Errorf("failed to delete database URL: %w", result.Error)
	}
	return nil
}

// CreateRequest creates a new execution record
func (s *Store) CreateRequest(request *Request) (int64, error) {
	result := s.db.Create(request)
	if result.Error != nil {
		return 0, fmt.Errorf("failed to create request: %w", result.Error)
	}

	// Update the SampleQuery's updated_at timestamp if this execution is linked to a sample query
	if request.SampleID != nil {
		s.db.Model(&SampleQuery{}).Where("id = ?", *request.SampleID).Update("updated_at", time.Now())
	}

	return int64(request.ID), nil
}

// UpdateRequest updates an existing execution record
func (s *Store) UpdateRequest(exec *Request) error {
	result := s.db.Save(exec)
	if result.Error != nil {
		return fmt.Errorf("failed to update execution: %w", result.Error)
	}
	return nil
}

// GetRequest retrieves an execution by ID
func (s *Store) GetRequest(id int64) (*Request, error) {
	var exec Request
	result := s.db.First(&exec, id)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get execution: %w", result.Error)
	}
	return &exec, nil
}

// ListRequestsBySample retrieves all executions for a request
func (s *Store) ListRequestsBySample(sampleID int64) ([]Request, error) {
	var executions []Request
	result := s.db.Where("sample_id = ?", sampleID).Order("executed_at DESC").Find(&executions)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to list requests: %w", result.Error)
	}
	return executions, nil
}

// ListRequests retrieves all requests
func (s *Store) ListRequests(limit, offset int, search string, showAll bool) ([]Request, int64, error) {
	query := s.db.Preload("Server").Model(&Request{})
	countQuery := s.db.Model(&Request{})

	// Apply search filter to both query and count
	if search != "" {
		searchPattern := "%" + search + "%"
		searchCondition := s.db.Where(
			"request_id_header LIKE ? OR request_body LIKE ?",
			searchPattern, searchPattern,
		)
		query = query.Where(searchCondition)
		countQuery = countQuery.Where(
			"request_id_header LIKE ? OR request_body LIKE ?",
			searchPattern, searchPattern,
		)
	}

	// If NOT showing all, filter to only async queries (introspection and background queries)
	if !showAll {
		query = query.Where("is_sync = ?", false)
		countQuery = countQuery.Where("is_sync = ?", false)
	}

	// Count with filters applied
	var totalCount int64
	if err := countQuery.Count(&totalCount).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to count executions: %w", err)
	}

	// Get requests with filters
	var requests []Request
	result := query.Order("executed_at DESC").Limit(limit).Offset(offset).Find(&requests)
	if result.Error != nil {
		return nil, 0, fmt.Errorf("failed to list all executions: %w", result.Error)
	}

	// Compute displayName for each execution
	for i := range requests {
		displayName := computeDisplayName(requests[i].Name, requests[i].RequestBody)
		// If execution has a sample query, use its name
		if displayName == "Unknown" && requests[i].SampleID != nil {
			sampleQuery, err := s.GetSampleQuery(int64(*requests[i].SampleID))
			if err == nil && sampleQuery != nil {
				displayName = computeDisplayName(sampleQuery.Name, sampleQuery.RequestData)
			}
		}

		requests[i].DisplayName = displayName
	}

	return requests, totalCount, nil
}

// SaveRequestLogs saves log entries for an execution
func (s *Store) SaveRequestLogs(requestID int64, logMessages []logs.ContainerMessage) error {
	var execLogs []RequestLogMessages

	for _, msg := range logMessages {
		var level, message, rawLog string
		var fieldsJSON []byte

		if msg.Entry != nil {
			level = msg.Entry.Level
			message = msg.Entry.Message
			rawLog = msg.Entry.Raw
			if msg.Entry.Fields != nil {
				fieldsJSON, _ = json.Marshal(msg.Entry.Fields)
			}
		}

		execLogs = append(execLogs, RequestLogMessages{
			RequestID:   uint(requestID),
			ContainerID: msg.ContainerID,
			Timestamp:   msg.Timestamp,
			Level:       level,
			Message:     message,
			RawLog:      rawLog,
			Fields:      string(fieldsJSON),
		})
	}

	if len(execLogs) > 0 {
		result := s.db.Create(&execLogs)
		if result.Error != nil {
			return fmt.Errorf("failed to insert logs: %w", result.Error)
		}
	}

	return nil
}

// GetRequestLogs retrieves logs for an execution
func (s *Store) GetRequestLogs(requestID int64) ([]RequestLogMessages, error) {
	var logs []RequestLogMessages
	result := s.db.Where("request_id = ?", requestID).Order("timestamp").Find(&logs)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to get request logs: %w", result.Error)
	}
	return logs, nil
}

// SaveSQLQueries saves SQL queries for an execution
func (s *Store) SaveSQLQueries(executionID int64, queries []SQLQuery) error {
	if len(queries) == 0 {
		return nil
	}

	// Set the request ID for all queries
	for i := range queries {
		queries[i].RequestID = uint(executionID)
	}

	result := s.db.Create(&queries)
	if result.Error != nil {
		return fmt.Errorf("failed to insert queries: %w", result.Error)
	}

	return nil
}

// UpdateQueryExplainPlan updates the explain plan for a query by its hash
func (s *Store) UpdateQueryExplainPlan(executionID int64, queryHash string, explainPlan string) error {
	result := s.db.Model(&SQLQuery{}).
		Where("request_id = ? AND query_hash = ?", executionID, queryHash).
		Update("explain_plan", explainPlan)

	if result.Error != nil {
		return fmt.Errorf("failed to update explain plan: %w", result.Error)
	}

	return nil
}

// GetSQLQueries retrieves SQL queries for an execution
func (s *Store) GetSQLQueries(executionID int64) ([]SQLQuery, error) {
	var queries []SQLQuery
	result := s.db.Where("request_id = ?", executionID).Order("id").Find(&queries)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to get SQL queries: %w", result.Error)
	}
	return queries, nil
}

// GetRequestDetail retrieves full execution details with logs and SQL analysis
func (s *Store) GetRequestDetail(executionID int64) (*RequestDetailResponse, error) {
	exec, err := s.GetRequest(executionID)
	if err != nil {
		return nil, err
	}
	if exec == nil {
		return nil, nil
	}

	var req *SampleQuery
	if exec.SampleID != nil {
		req, err = s.GetSampleQuery(int64(*exec.SampleID))
		if err != nil {
			return nil, err
		}
	}

	var server *Server
	if exec.ServerID != nil {
		server, err = s.GetServer(int64(*exec.ServerID))
		if err != nil {
			return nil, err
		}
	}

	var spec *OpenAPISpec
	if exec.OpenAPISpecID != nil {
		spec, err = s.GetOpenAPISpec(int64(*exec.OpenAPISpecID))
		if err != nil {
			return nil, err
		}
		if spec != nil {
			spec.RawSpec = ""
		}
	}

	logs, err := s.GetRequestLogs(executionID)
	if err != nil {
		return nil, err
	}

	sqlQueries, err := s.GetSQLQueries(executionID)
	if err != nil {
		return nil, err
	}

	// Compute displayName for execution
	displayName := "Unknown"
	if req != nil {
		// Use sample query name if available
		displayName = computeDisplayName(req.Name, req.RequestData)
	} else if exec.RequestBody != "" {
		// Extract from requestBody if no sample query
		displayName = computeDisplayName("", exec.RequestBody)
	}
	exec.DisplayName = displayName

	detail := &RequestDetailResponse{
		Execution:   *exec,
		Request:     req,
		Logs:        logs,
		SQLQueries:  sqlQueries,
		Server:      server,
		OpenAPISpec: spec,
		DisplayName: displayName,
		DevID:       exec.DevIDOverride,
	}

	// Calculate SQL analysis
	if len(sqlQueries) > 0 {
		detail.SQLAnalysis = s.analyzeSQLQueries(sqlQueries)

		// Calculate index analysis
		detail.IndexAnalysis = s.analyzeIndexUsage(sqlQueries)
	}

	return detail, nil
}

// analyzeSQLQueries performs SQL query analysis
func (s *Store) analyzeSQLQueries(queries []SQLQuery) *SQLAnalysis {
	if len(queries) == 0 {
		return &SQLAnalysis{
			TablesAccessed: make(map[string]int),
		}
	}

	analysis := &SQLAnalysis{
		TotalQueries:   len(queries),
		TablesAccessed: make(map[string]int),
	}

	// Calculate totals
	for _, q := range queries {
		analysis.TotalDuration += q.DurationMS
		if q.QueriedTable != "" {
			analysis.TablesAccessed[q.QueriedTable]++
		}
	}
	analysis.AvgDuration = analysis.TotalDuration / float64(len(queries))

	// Group by normalized query
	queryGroups := make(map[string]*QueryGroupResult)
	for _, q := range queries {
		if _, exists := queryGroups[q.NormalizedQuery]; !exists {
			queryGroups[q.NormalizedQuery] = &QueryGroupResult{
				NormalizedQuery: q.NormalizedQuery,
				Example:         q.Query,
			}
		}
		group := queryGroups[q.NormalizedQuery]
		group.Count++
		group.AvgDuration = (group.AvgDuration*float64(group.Count-1) + q.DurationMS) / float64(group.Count)
	}

	// Count unique queries
	analysis.UniqueQueries = len(queryGroups)

	// Detect N+1 issues (queries executed more than 5 times)
	for _, group := range queryGroups {
		if group.Count > 5 {
			analysis.NPlusOneIssues = append(analysis.NPlusOneIssues, *group)
		}
	}

	return analysis
}

// analyzeIndexUsage performs index usage analysis on SQL queries
func (s *Store) analyzeIndexUsage(queries []SQLQuery) *sqlexplain.IndexAnalysis {
	// Convert SQLQuery to QueryWithPlan format for sqlexplain package
	queryWithPlans := make([]sqlexplain.QueryWithPlan, 0, len(queries))

	for _, q := range queries {
		qwp := sqlexplain.QueryWithPlan{
			Query:           q.Query,
			NormalizedQuery: q.NormalizedQuery,
			OperationName:   q.GraphQLOperation,
			Timestamp:       q.CreatedAt.Unix(),
			DurationMS:      q.DurationMS,
			QueriedTable:    q.QueriedTable,
			Operation:       q.Operation,
			Rows:            q.Rows,
			ExplainPlan:     q.ExplainPlan,
			Variables:       q.Variables,
		}
		queryWithPlans = append(queryWithPlans, qwp)
	}

	return sqlexplain.AnalyzeIndexUsage(queryWithPlans)
}

// ComputeQueryHash computes a SHA256 hash of the normalized query
func ComputeQueryHash(normalizedQuery string) string {
	hash := sha256.Sum256([]byte(normalizedQuery))
	return hex.EncodeToString(hash[:])
}

// GetContainerRetention retrieves retention settings for a container
func (s *Store) GetContainerRetention(containerName string) (*ContainerRetention, error) {
	var retention ContainerRetention
	result := s.db.Where("container_name = ?", containerName).First(&retention)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get retention: %w", result.Error)
	}
	return &retention, nil
}

// SaveContainerRetention saves or updates retention settings for a container
func (s *Store) SaveContainerRetention(retention *ContainerRetention) error {
	var existing ContainerRetention
	result := s.db.Where("container_name = ?", retention.ContainerName).First(&existing)

	if result.Error == gorm.ErrRecordNotFound {
		// Create new
		result = s.db.Create(retention)
	} else if result.Error == nil {
		// Update existing
		retention.ID = existing.ID
		result = s.db.Save(retention)
	}

	if result.Error != nil {
		return fmt.Errorf("failed to save retention: %w", result.Error)
	}
	return nil
}

// ListContainerRetentions retrieves all retention settings
func (s *Store) ListContainerRetentions() ([]ContainerRetention, error) {
	var retentions []ContainerRetention
	result := s.db.Find(&retentions)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to list retentions: %w", result.Error)
	}
	return retentions, nil
}

// DeleteContainerRetention deletes retention settings for a container
func (s *Store) DeleteContainerRetention(containerName string) error {
	result := s.db.Where("container_name = ?", containerName).Delete(&ContainerRetention{})
	if result.Error != nil {
		return fmt.Errorf("failed to delete retention: %w", result.Error)
	}
	return nil
}

// computeDisplayName computes a display name for a sample query or execution
// For sample queries: uses the name field, or extracts operationName from requestData
// For executions: uses sample query name if available, or extracts operationName from requestBody
func computeDisplayName(name string, requestData string) string {
	// If we have an explicit name, use it
	if name != "" {
		return name
	}

	// Try to extract operationName from requestData (JSON)
	if requestData != "" {
		// Try parsing as single request
		var data map[string]any
		if err := json.Unmarshal([]byte(requestData), &data); err == nil {
			if opName, ok := data["operationName"].(string); ok && opName != "" {
				return opName
			}

			// If no operationName, try to extract from query body
			if query, ok := data["query"].(string); ok && query != "" {
				if extractedName := extractOperationFromQuery(query); extractedName != "" {
					return extractedName
				}
			}
		} else {
			ouptput := []string{}
			// Try parsing as array of requests
			var dataArr []map[string]any
			if err := json.Unmarshal([]byte(requestData), &dataArr); err == nil && len(dataArr) > 0 {
				for _, data := range dataArr {
					if opName, ok := data["operationName"].(string); ok && opName != "" {
						ouptput = append(ouptput, opName)
					}
					if query, ok := data["query"].(string); ok && query != "" {
						if extractedName := extractOperationFromQuery(query); extractedName != "" {
							ouptput = append(ouptput, extractedName)
						}
					}
				}
			}
			return strings.Join(ouptput, ", ")
		}
	}

	return "Unknown"
}

// extractOperationFromQuery extracts the operation name from a GraphQL query/mutation string
func extractOperationFromQuery(query string) string {
	// Match "query OperationName" or "mutation OperationName"
	re := regexp.MustCompile(`(?i)^\s*(query|mutation)\s+(\w+)`)
	matches := re.FindStringSubmatch(query)
	if len(matches) >= 3 {
		return matches[2]
	}
	return ""
}

// GetSQLQueryDetailByHash retrieves detailed information about a SQL query by its hash
func (s *Store) GetSQLQueryDetailByHash(queryHash string) (*SQLQueryDetail, error) {
	// Get all instances of this query across executions
	var queries []SQLQuery
	result := s.db.Where("query_hash = ?", queryHash).Order("created_at DESC").Find(&queries)
	if result.Error != nil {
		return nil, fmt.Errorf("failed to get SQL queries: %w", result.Error)
	}

	if len(queries) == 0 {
		return nil, nil
	}

	// Use the first query as the template, but prefer one with an explain plan
	firstQuery := queries[0]
	for _, q := range queries {
		if q.ExplainPlan != "" {
			firstQuery = q
			break
		}
	}

	// Calculate statistics
	detail := &SQLQueryDetail{
		QueryHash:       queryHash,
		Query:           firstQuery.Query,
		NormalizedQuery: firstQuery.NormalizedQuery,
		Operation:       firstQuery.Operation,
		TableName:       firstQuery.QueriedTable,
		TotalExecutions: len(queries),
		ExplainPlan:     firstQuery.ExplainPlan,
		Variables:       firstQuery.Variables,
	}

	// Calculate duration stats
	var totalDuration float64
	detail.MinDuration = queries[0].DurationMS
	detail.MaxDuration = queries[0].DurationMS

	for _, q := range queries {
		totalDuration += q.DurationMS
		if q.DurationMS < detail.MinDuration {
			detail.MinDuration = q.DurationMS
		}
		if q.DurationMS > detail.MaxDuration {
			detail.MaxDuration = q.DurationMS
		}
	}
	detail.AvgDuration = totalDuration / float64(len(queries))

	// Get related executions
	executionIDs := make([]uint, 0, len(queries))
	for _, q := range queries {
		executionIDs = append(executionIDs, q.RequestID)
	}

	// Fetch execution details
	var executions []Request
	if len(executionIDs) > 0 {
		result = s.db.Where("id IN ?", executionIDs).Order("executed_at DESC").Find(&executions)
		if result.Error != nil {
			return nil, fmt.Errorf("failed to get executions: %w", result.Error)
		}

		// Convert to ExecutionReferences
		detail.RelatedExecutions = make([]ExecutionReference, 0, len(executions))
		for _, exec := range executions {
			// Get sample query to compute display name
			var displayName string
			if exec.SampleID != nil {
				req, err := s.GetSampleQuery(int64(*exec.SampleID))
				if err == nil && req != nil {
					displayName = computeDisplayName(req.Name, req.RequestData)
				}
			}
			if displayName == "" && exec.RequestBody != "" {
				displayName = computeDisplayName("", exec.RequestBody)
			}
			if displayName == "" {
				displayName = "Unknown"
			}

			// Find the duration for this specific query in this execution
			var queryDuration float64
			for _, q := range queries {
				if q.RequestID == exec.ID {
					queryDuration = q.DurationMS
					break
				}
			}

			detail.RelatedExecutions = append(detail.RelatedExecutions, ExecutionReference{
				ID:              int64(exec.ID),
				DisplayName:     displayName,
				RequestIDHeader: exec.RequestIDHeader,
				DurationMS:      queryDuration,
				ExecutedAt:      exec.ExecutedAt,
				StatusCode:      exec.StatusCode,
			})
		}
	}

	// Perform index analysis on all queries with this hash
	if len(queries) > 0 {
		detail.IndexAnalysis = s.analyzeIndexUsage(queries)
	}

	return detail, nil
}

// ListEKSClusters returns all saved EKS clusters ordered by name.
func (s *Store) ListEKSClusters() ([]EKSCluster, error) {
	var clusters []EKSCluster
	if err := s.db.Order("name").Find(&clusters).Error; err != nil {
		return nil, fmt.Errorf("failed to list EKS clusters: %w", err)
	}
	return clusters, nil
}

// SaveEKSCluster creates (ID == 0) or updates an EKS cluster.
func (s *Store) SaveEKSCluster(cluster *EKSCluster) error {
	if err := s.db.Save(cluster).Error; err != nil {
		return fmt.Errorf("failed to save EKS cluster: %w", err)
	}
	return nil
}

// DeleteEKSCluster deletes an EKS cluster by ID.
func (s *Store) DeleteEKSCluster(id uint) error {
	if err := s.db.Delete(&EKSCluster{}, id).Error; err != nil {
		return fmt.Errorf("failed to delete EKS cluster: %w", err)
	}
	return nil
}
