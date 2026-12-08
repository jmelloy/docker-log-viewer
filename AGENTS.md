# Docker Log Parser - Agent Guide

## Overview

Real-time Docker log monitoring and analysis tool with SQL query insights.

## Quick Start

```bash
# Build viewer
go build -o docker-log-viewer cmd/viewer/main.go

# Run
./docker-log-viewer

# Access
http://localhost:9000
```

## Build Commands

```bash
# Log viewer
go build -o docker-log-viewer cmd/viewer/main.go

# Comparison tool
go build -o compare cmd/compare/main.go

# Run tests
go test ./...

# Frontend tests (node --test utils + Vitest component specs)
cd web && npm test
```

## Architecture

### Commands
- **cmd/viewer**: Web-based log viewer with WebSocket streaming
- **cmd/compare**: CLI tool for comparing API endpoints

### Packages
- **pkg/logs**: Docker client integration and log parsing
  - `docker.go`: Docker API, container monitoring, log streaming
  - `parser.go`: Log format parsing (key=value, JSON, structured)
- **pkg/openapi**: OpenAPI 3.x / Swagger 2.0 (JSON or YAML) parsing, sample prompt
  generation and executable request building (Go port of `web/src/utils/openapi.ts`)
- **pkg/sqlexplain**: PostgreSQL EXPLAIN functionality
  - `explain.go`: Database connection, query execution, variable substitution

### Frontend
- **web/**: Vue 3 multi-page application (MPA)
  - 4 separate HTML pages, each with its own Vue app instance
  - Fully reactive data binding with Vue's composition API
  - Real-time WebSocket updates
  - SQL analyzer panel
  - PEV2-powered EXPLAIN visualization
  - Template-based rendering (no manual DOM manipulation)
  - OpenAPI Prompts page (`/openapi`): upload/paste a spec, browse endpoints,
    copy generated sample prompts, and try requests (`src/views/OpenAPIView.vue`,
    `src/components/openapi/`, built on `src/utils/openapi.ts`)

## Key Features

### 1. Real-time Log Streaming
- Monitors all running Docker containers
- WebSocket-based updates
- Auto-detects new/stopped containers (5s polling)
- Strips Docker stream multiplexing headers

### 2. Log Parsing
Supports multiple formats:
- **Structured**: `key=value` with quoted strings, nested JSON, arrays
- **Timestamps**: `Oct 3 19:57:52.076536`
- **Log levels**: DBG, TRC, INF, WRN, ERR, FATAL
- **File locations**: `pkg/handlers/stripe.go:85`
- **ANSI-aware delineation**: Uses ANSI escape codes to identify log entry boundaries
  - Detects when lines start with ANSI codes (common for new log entries)
  - Identifies continuation lines (no ANSI, leading whitespace)
  - Improves multi-line log handling beyond just SQL entries
- **ANSI stripping**: Removes color escape sequences after boundary detection

### 3. Filtering
- Container selection (grouped by Docker Compose project)
- Log level filtering
- Live text search
- Trace filtering (click request_id, span_id, trace_id)

### 4. SQL Query Analyzer
Auto-activates when filtering by trace/request/span:
- Query stats (count, duration, slow queries)
- N+1 detection (queries executed >5 times)
- Tables accessed
- PostgreSQL EXPLAIN plans with PEV2 visualization (requires DATABASE_URL)
- Interactive execution plan tree with cost analysis

### 5. OpenAPI → /api/requests pipeline
Specs are stored in `openapi_specs`; `requests` and `sample_requests` carry `method`,
`openapi_spec_id`, `openapi_operation` and `sample_prompt`.
- `POST /api/requests/openapi/parse` – parse without storing (endpoints + prompts)
- `GET|POST /api/requests/openapi/specs` – list / upload (JSON envelope
  `{name, spec, serverId|url}`, raw JSON/YAML body, or multipart `file`)
- `GET|PUT|DELETE /api/requests/openapi/specs/{id}` – detail (endpoints + prompts), update, delete
- `POST /api/requests/openapi/specs/{id}/generate` – `{operation | method+path, pathParams, query,
  headers, body, includeOptional, serverId, save, name, execute, sync}`; the returned `request`
  is a ready-to-send `POST /api/requests` body
- `GET /api/requests/openapi/specs/{id}/requests` – executions and saved samples from a spec
- `PUT /api/requests/{id}/openapi` – link/unlink an execution to an operation
- `POST /api/requests` accepts `method` (default POST; `requestData` optional when a method
  or OpenAPI spec is given) plus `openapiSpecId`, `openapiOperation`, `samplePrompt`

### 6. Log Details Modal
- Click any log to view full details
- ANSI colors converted to HTML
- Parsed fields
- JSON pretty-print

## Code Conventions

### Go
- Use context for cancellation
- Mutex protection for shared state
- WebSocket message types: `log`, `containers`
- Log entries limited to 100KB
- Container monitoring every 5 seconds

### Vue.js (Frontend)
- Each HTML page is a separate Vue 3 application with reactive data
- Computed properties for derived state
- v-model for two-way data binding
- Template-based rendering with v-for and v-if
- Methods for event handlers
- Separate PEV2 Vue app for EXPLAIN modal
- No manual DOM manipulation

### Parser Rules
- Custom key=value parser with quoted strings, nested braces, escapes
- First `key=` occurrence determines message boundary
- Dotted keys supported: `db.error`, `db.table`
- **ANSI Escape Code Delineation**:
  - ANSI codes analyzed before stripping to identify log boundaries
  - `startsWithANSI()`: Detects lines beginning with `\x1b[`
  - `IsLikelyNewLogEntry()`: Multi-heuristic boundary detection
    - Checks for ANSI codes at start
    - Checks for timestamps near beginning
    - Checks for log levels at start
    - Rejects lines with leading whitespace (continuation lines)
  - Improves multi-line log handling for SQL queries, stack traces, etc.
  - Backward compatible with existing log formats
- **ANSI-Aware Field Boundary Parsing**:
  - `parseKeyValuePairsWithANSI()`: Uses ANSI codes as field boundary hints
  - ANSI codes around field names help identify where fields start
  - ANSI codes in field values are stripped automatically
  - Particularly useful for colored log output where spacing is ambiguous
  - Falls back to regular parsing when no ANSI codes present

## Common Tasks

### Add a filter type
1. Add reactive state to Vue app's `data()` 
2. Update `shouldShowLog()` computed property or method
3. Add UI controls in template with v-model
4. Event handlers automatically wired via Vue directives

### Parse a new format
1. Update regex in `pkg/logs/parser.go`
2. Add extraction in `ParseLogLine()`
3. Update `LogEntry` struct if needed

### Add WebSocket message
1. Define struct in `cmd/viewer/main.go`
2. Add broadcast function
3. Handle in `ws.onmessage` in Vue app
4. Update reactive data in the handler

## Testing

```bash
# Run all tests
go test ./...

# Specific package
go test ./pkg/logs
go test ./pkg/sqlexplain
```

Manual testing:
- Multiple containers (Docker Compose)
- Various log formats
- ANSI color codes
- Container start/stop events

## Performance

- Last 10,000 logs in memory
- UI displays last 1,000 filtered logs via computed property
- WebSocket broadcast to all clients
- Vue's virtual DOM for efficient rendering
- Reactive updates only re-render affected components

## Environment

```bash
# Optional: PostgreSQL for EXPLAIN feature
export DATABASE_URL="postgresql://user:pass@localhost:5432/db"
```

## Known Limitations

- Log lines >100KB are skipped
- Docker multiplexing assumes stdout/stderr/stdin (0/1/2)
- Trace filter requires exact match
