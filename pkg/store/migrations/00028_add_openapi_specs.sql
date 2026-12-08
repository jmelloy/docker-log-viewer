-- +goose Up
-- OpenAPI specs uploaded through /api/requests/openapi/specs. raw_spec keeps the
-- original document (JSON or YAML); parsed metadata is denormalized for listing.
CREATE TABLE openapi_specs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    title TEXT NOT NULL DEFAULT '',
    version TEXT NOT NULL DEFAULT '',
    spec_version TEXT NOT NULL DEFAULT '',
    base_url TEXT NOT NULL DEFAULT '',
    endpoint_count INTEGER NOT NULL DEFAULT 0,
    raw_spec TEXT NOT NULL,
    server_id INTEGER REFERENCES servers(id) ON DELETE SET NULL,
    created_at DATETIME,
    updated_at DATETIME,
    deleted_at DATETIME
);
CREATE INDEX idx_openapi_specs_server_id ON openapi_specs(server_id);
CREATE INDEX idx_openapi_specs_deleted_at ON openapi_specs(deleted_at);

-- Link saved requests and executions to the OpenAPI operation they came from,
-- keep the HTTP method (previously always POST) and the generated sample prompt.
-- (No FK constraint so the columns can be dropped in Down; specs are soft-deleted.)
ALTER TABLE sample_requests ADD COLUMN method TEXT NOT NULL DEFAULT '';
ALTER TABLE sample_requests ADD COLUMN openapi_spec_id INTEGER;
ALTER TABLE sample_requests ADD COLUMN openapi_operation TEXT NOT NULL DEFAULT '';
ALTER TABLE sample_requests ADD COLUMN sample_prompt TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_sample_requests_openapi_spec_id ON sample_requests(openapi_spec_id);

ALTER TABLE requests ADD COLUMN method TEXT NOT NULL DEFAULT '';
ALTER TABLE requests ADD COLUMN openapi_spec_id INTEGER;
ALTER TABLE requests ADD COLUMN openapi_operation TEXT NOT NULL DEFAULT '';
ALTER TABLE requests ADD COLUMN sample_prompt TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_requests_openapi_spec_id ON requests(openapi_spec_id);

-- +goose Down
DROP INDEX idx_requests_openapi_spec_id;
ALTER TABLE requests DROP COLUMN sample_prompt;
ALTER TABLE requests DROP COLUMN openapi_operation;
ALTER TABLE requests DROP COLUMN openapi_spec_id;
ALTER TABLE requests DROP COLUMN method;

DROP INDEX idx_sample_requests_openapi_spec_id;
ALTER TABLE sample_requests DROP COLUMN sample_prompt;
ALTER TABLE sample_requests DROP COLUMN openapi_operation;
ALTER TABLE sample_requests DROP COLUMN openapi_spec_id;
ALTER TABLE sample_requests DROP COLUMN method;

DROP TABLE openapi_specs;
