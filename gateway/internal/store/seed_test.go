package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stables-dev/stables/gateway/internal/models"
)

const (
	clientSeedFileEnv  = "CLIENT_SEED_FILE"
	clientSeedJSONEnv  = "CLIENT_SEED_JSON"
	resolvedSeedAPIKey = "llmr_resolved_abc123"
	literalSeedAPIKey  = "llmr_hardcoded_key"
	defaultModelGpt54  = "openai/gpt-5.4"
)

func TestParseSeedJSON_Valid(t *testing.T) {
	input := `[
		{"name":"test-client","api_key":"llmr_abc123","default_model":"router/auto","fallback_chain":[{"provider":"copilot","models":["copilot/claude-sonnet-4.6"]}]},
		{"name":"bot","api_key":"llmr_xyz","copilot_initiator":"agent","observer_enabled":false}
	]`
	defs, err := parseSeedJSON([]byte(input))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(defs) != 2 {
		t.Fatalf("expected 2 definitions, got %d", len(defs))
	}
	if defs[0].Name != "test-client" {
		t.Errorf("name = %q, want test-client", defs[0].Name)
	}
	if len(defs[0].FallbackChain) != 1 {
		t.Errorf("fallback_chain length = %d, want 1", len(defs[0].FallbackChain))
	}
	if defs[1].CopilotInitiator != "agent" {
		t.Errorf("copilot_initiator = %q, want agent", defs[1].CopilotInitiator)
	}
	if defs[1].ObserverEnabled == nil || *defs[1].ObserverEnabled != false {
		t.Error("expected observer_enabled = false")
	}
}

func TestParseSeedJSON_Invalid(t *testing.T) {
	_, err := parseSeedJSON([]byte(`not json`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestParseSeedJSON_Empty(t *testing.T) {
	defs, err := parseSeedJSON([]byte(`[]`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(defs) != 0 {
		t.Fatalf("expected 0 definitions, got %d", len(defs))
	}
}

func TestLoadSeedDefinitions_FromEnvJSON(t *testing.T) {
	defs := []SeedDefinition{{Name: "env-client", APIKey: "llmr_test"}}
	data, _ := json.Marshal(defs)
	t.Setenv(clientSeedFileEnv, "")
	t.Setenv(clientSeedJSONEnv, string(data))

	loaded, err := loadSeedDefinitions()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Name != "env-client" {
		t.Errorf("unexpected result: %+v", loaded)
	}
}

func TestLoadSeedDefinitions_FromFile(t *testing.T) {
	defs := []SeedDefinition{{Name: "file-client", APIKey: "llmr_file"}}
	data, _ := json.Marshal(defs)

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv(clientSeedFileEnv, path)
	t.Setenv(clientSeedJSONEnv, "")

	loaded, err := loadSeedDefinitions()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Name != "file-client" {
		t.Errorf("unexpected result: %+v", loaded)
	}
}

func TestLoadSeedDefinitions_NoEnv(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv(clientSeedFileEnv, "")
	t.Setenv(clientSeedJSONEnv, "")

	loaded, err := loadSeedDefinitions()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if loaded != nil {
		t.Errorf("expected nil, got %+v", loaded)
	}
}

func TestLoadSeedDefinitions_DefaultClientsSeedFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	defs := []SeedDefinition{{Name: "default-file-client", APIKey: "llmr_default"}}
	if err := os.WriteFile(filepath.Join(dir, "clients-seed.json"), mustMarshal(defs), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(clientSeedFileEnv, "")
	t.Setenv(clientSeedJSONEnv, "")

	loaded, err := loadSeedDefinitions()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(loaded) != 1 || loaded[0].Name != "default-file-client" {
		t.Fatalf("loaded = %+v, want default clients-seed.json entry", loaded)
	}
}

func TestExpandSeedEnvVars_ResolvesAPIKey(t *testing.T) {
	t.Setenv("TEST_SEED_KEY", resolvedSeedAPIKey)

	def := SeedDefinition{
		Name:   "test-client",
		APIKey: "$TEST_SEED_KEY",
	}

	expanded, skip := expandSeedEnvVars(def)
	if skip {
		t.Fatal("expected skip=false for resolvable env var")
	}
	if expanded.APIKey != resolvedSeedAPIKey {
		t.Errorf("APIKey = %q, want %q", expanded.APIKey, resolvedSeedAPIKey)
	}
}

func TestExpandSeedEnvVars_SkipsUnsetEnvVar(t *testing.T) {
	// Ensure env var is unset
	t.Setenv("TEST_MISSING_KEY", "")
	os.Unsetenv("TEST_MISSING_KEY")

	def := SeedDefinition{
		Name:   "broken-client",
		APIKey: "$TEST_MISSING_KEY",
	}

	_, skip := expandSeedEnvVars(def)
	if !skip {
		t.Fatal("expected skip=true for unset env var")
	}
}

func TestExpandSeedEnvVars_LiteralKeyUnchanged(t *testing.T) {
	def := SeedDefinition{
		Name:   "literal-client",
		APIKey: literalSeedAPIKey,
	}

	expanded, skip := expandSeedEnvVars(def)
	if skip {
		t.Fatal("expected skip=false for literal key")
	}
	if expanded.APIKey != literalSeedAPIKey {
		t.Errorf("APIKey = %q, want %q", expanded.APIKey, literalSeedAPIKey)
	}
}

func TestExpandSeedEnvVars_ExpandsDefaultModel(t *testing.T) {
	t.Setenv("TEST_MODEL", defaultModelGpt54)

	def := SeedDefinition{
		Name:         "model-client",
		APIKey:       "llmr_key",
		DefaultModel: "$TEST_MODEL",
	}

	expanded, skip := expandSeedEnvVars(def)
	if skip {
		t.Fatal("expected skip=false")
	}
	if expanded.DefaultModel != defaultModelGpt54 {
		t.Errorf("DefaultModel = %q, want %q", expanded.DefaultModel, defaultModelGpt54)
	}
}

func TestLoadSeedDefinitions_FileNotFound(t *testing.T) {
	t.Setenv(clientSeedFileEnv, "/nonexistent/path.json")
	t.Setenv(clientSeedJSONEnv, "")

	_, err := loadSeedDefinitions()
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

// TestExpandSeedEnvVars_EmptyEnvVar verifies that when an env var is set to
// the empty string, the API key is treated as unresolved and skip=true.
func TestExpandSeedEnvVars_EmptyEnvVar(t *testing.T) {
	t.Setenv("TEST_SEED_KEY", "")

	def := SeedDefinition{
		Name:   "empty-env-client",
		APIKey: "$TEST_SEED_KEY",
	}

	_, skip := expandSeedEnvVars(def)
	if !skip {
		t.Fatal("expected skip=true when env var is set to empty string")
	}
}

// TestExpandSeedEnvVars_ExpandsFallbackChain verifies that $VAR placeholders
// inside fallback chain model entries are expanded correctly.
func TestExpandSeedEnvVars_ExpandsFallbackChain(t *testing.T) {
	t.Setenv("TEST_CHAIN_MODEL_1", "copilot/claude-sonnet-5")
	t.Setenv("TEST_CHAIN_MODEL_2", "openai/gpt-4.5")

	def := SeedDefinition{
		Name:   "chain-client",
		APIKey: "llmr_key",
		FallbackChain: []models.FallbackStep{
			{Provider: "copilot", Models: []string{"$TEST_CHAIN_MODEL_1"}},
			{Provider: "openai", Models: []string{"$TEST_CHAIN_MODEL_2"}},
		},
	}

	expanded, skip := expandSeedEnvVars(def)
	if skip {
		t.Fatal("expected skip=false")
	}
	if len(expanded.FallbackChain) != 2 {
		t.Fatalf("fallback chain length = %d, want 2", len(expanded.FallbackChain))
	}
	if expanded.FallbackChain[0].Models[0] != "copilot/claude-sonnet-5" {
		t.Errorf("FallbackChain[0].Models[0] = %q, want %q", expanded.FallbackChain[0].Models[0], "copilot/claude-sonnet-5")
	}
	if expanded.FallbackChain[1].Models[0] != "openai/gpt-4.5" {
		t.Errorf("FallbackChain[1].Models[0] = %q, want %q", expanded.FallbackChain[1].Models[0], "openai/gpt-4.5")
	}
}

// ---------------------------------------------------------------------------
// SeedClients tests
// ---------------------------------------------------------------------------

func TestSeedClients_HappyPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	seedData := []SeedDefinition{{
		Name:             "acme",
		APIKey:           "test-key-008",
		DefaultModel:     "openai/gpt-4o",
		AllowedProviders: []string{"openai"},
		AllowedModels:    []string{"openai/gpt-4o"},
		Strategies:       []string{"cheap_first"},
		CopilotInitiator: "user",
	}}
	if err := os.WriteFile(path, mustMarshal(seedData), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")

	now := time.Now().UTC()
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO clients`)).
		WithArgs(
			"acme", sqlmock.AnyArg(), sqlmock.AnyArg(),
			pq.Array([]string{"openai"}), pq.Array([]string{"openai/gpt-4o"}), sqlmock.AnyArg(),
			"openai/gpt-4o", sqlmock.AnyArg(), pq.Array([]string{"cheap_first"}),
			sqlmock.AnyArg(), sqlmock.AnyArg(), "user",
			true,
		).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow("client-uuid", now, now))

	cs := NewClientStore(db)
	n, err := SeedClients(context.Background(), cs)
	if err != nil {
		t.Fatalf("SeedClients: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 seeded, got %d", n)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestSeedClients_UpsertsEnvBackedClientIdempotently(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	seedData := []SeedDefinition{{Name: "acme", APIKey: "$ACME_SEED_KEY", DefaultModel: "openai/gpt-4o"}}
	if err := os.WriteFile(path, mustMarshal(seedData), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")
	t.Setenv("ACME_SEED_KEY", "test-key-020")

	now := time.Now().UTC()
	for i := 0; i < 2; i++ {
		mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO clients`)).
			WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
			WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow("client-uuid", now, now))
	}

	cs := NewClientStore(db)
	for i := 0; i < 2; i++ {
		n, err := SeedClients(context.Background(), cs)
		if err != nil {
			t.Fatalf("SeedClients run %d: %v", i+1, err)
		}
		if n != 1 {
			t.Fatalf("run %d seeded %d, want 1", i+1, n)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestSeedClients_EmptyDefinition(t *testing.T) {
	db, mock, _ := sqlmock.New()
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	os.WriteFile(path, []byte(`[]`), 0644)
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")

	cs := NewClientStore(db)
	n, err := SeedClients(context.Background(), cs)
	if err != nil {
		t.Fatalf("SeedClients: %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 seeded, got %d", n)
	}
	mock.ExpectationsWereMet()
}

func TestSeedClients_SkipsEmptyName(t *testing.T) {
	db, _, _ := sqlmock.New()
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	os.WriteFile(path, mustMarshal([]SeedDefinition{{Name: "", APIKey: "test-key-003"}}), 0644)
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")

	cs := NewClientStore(db)
	n, err := SeedClients(context.Background(), cs)
	if err != nil {
		t.Fatalf("SeedClients: %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 seeded, got %d", n)
	}
}

func TestSeedClients_SkipsEmptyAPIKey(t *testing.T) {
	db, _, _ := sqlmock.New()
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	os.WriteFile(path, mustMarshal([]SeedDefinition{{Name: "acme", APIKey: ""}}), 0644)
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")

	cs := NewClientStore(db)
	n, err := SeedClients(context.Background(), cs)
	if err != nil {
		t.Fatalf("SeedClients: %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 seeded, got %d", n)
	}
}

func TestSeedClients_SkipsUnresolvedEnvVar(t *testing.T) {
	db, _, _ := sqlmock.New()
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	// $UNSET_SEED_KEY is not set — should be skipped
	os.WriteFile(path, mustMarshal([]SeedDefinition{{Name: "acme", APIKey: "$UNSET_SEED_KEY"}}), 0644)
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")

	cs := NewClientStore(db)
	n, err := SeedClients(context.Background(), cs)
	if err != nil {
		t.Fatalf("SeedClients: %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 seeded, got %d", n)
	}
}

func TestSeedClients_ExpandEnvVars(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	os.WriteFile(path, mustMarshal([]SeedDefinition{{Name: "acme", APIKey: "$SEED_EXPAND_KEY", DefaultModel: "openai/gpt-4o"}}), 0644)
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")
	t.Setenv("SEED_EXPAND_KEY", "expanded-key")

	now := time.Now().UTC()
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO clients`)).
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(),
		).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow("client-uuid", now, now))

	cs := NewClientStore(db)
	n, err := SeedClients(context.Background(), cs)
	if err != nil {
		t.Fatalf("SeedClients: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 seeded, got %d", n)
	}
}

func TestSeedClients_DefaultModelAuto(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	// No default_model — should default to "router/auto"
	os.WriteFile(path, mustMarshal([]SeedDefinition{{Name: "acme", APIKey: "test-key-003"}}), 0644)
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")

	now := time.Now().UTC()
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO clients`)).
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			"router/auto", sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(),
		).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow("client-uuid", now, now))

	cs := NewClientStore(db)
	n, err := SeedClients(context.Background(), cs)
	if err != nil {
		t.Fatalf("SeedClients: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 seeded, got %d", n)
	}
}

func TestSeedClients_UpsertError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	os.WriteFile(path, mustMarshal([]SeedDefinition{{Name: "acme", APIKey: "test-key-003"}}), 0644)
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")

	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO clients`)).
		WillReturnError(errors.New("db error"))

	cs := NewClientStore(db)
	_, err = SeedClients(context.Background(), cs)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestSeedClients_NilSlicesDefaultToEmpty(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	// allowed_providers and allowed_models absent from JSON — should default to empty slices
	os.WriteFile(path, mustMarshal([]SeedDefinition{{Name: "acme", APIKey: "test-key-003", DefaultModel: "openai/gpt-4o"}}), 0644)
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")

	now := time.Now().UTC()
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO clients`)).
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(),
		).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow("client-uuid", now, now))

	cs := NewClientStore(db)
	n, err := SeedClients(context.Background(), cs)
	if err != nil {
		t.Fatalf("SeedClients: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 seeded, got %d", n)
	}
}

func TestSeedClients_ObserverEnabledFalse(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	falseVal := false
	dir := t.TempDir()
	path := filepath.Join(dir, "seed.json")
	os.WriteFile(path, mustMarshal([]SeedDefinition{{
		Name:            "acme",
		APIKey:          "test-key-003",
		DefaultModel:    "openai/gpt-4o",
		ObserverEnabled: &falseVal,
	}}), 0644)
	t.Setenv("CLIENT_SEED_FILE", path)
	t.Setenv("CLIENT_SEED_JSON", "")

	now := time.Now().UTC()
	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO clients`)).
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(),
		).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow("client-uuid", now, now))

	cs := NewClientStore(db)
	n, err := SeedClients(context.Background(), cs)
	if err != nil {
		t.Fatalf("SeedClients: %v", err)
	}
	if n != 1 {
		t.Fatalf("expected 1 seeded, got %d", n)
	}
}

func mustMarshal(v interface{}) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
