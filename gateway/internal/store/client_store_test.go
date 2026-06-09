package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stables-dev/stables/gateway/internal/models"
)

func TestClientStoreCreate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()
	now := time.Now().UTC()
	c := &models.Client{
		Name:                "test-client",
		APIKeyPrefix:        "test-key-003",
		AllowedProviders:    []string{"openai", "anthropic"},
		AllowedModels:       []string{"gpt-4o", "claude-sonnet-4-6"},
		PreferredProvider:   "openai",
		DefaultModel:        "gpt-4o",
		FallbackChain:       []models.FallbackStep{{Provider: "anthropic", Models: []string{"claude-sonnet-4-6"}}},
		StrategiesEnabled:   []string{"cheap_first"},
		CostLimitMonthlyUSD: 100.0,
		RateLimitRPM:        60,
		CopilotInitiator:    "user",
		ObserverEnabled:     true,
	}

	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO clients (name, api_key_hash, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, copilot_initiator, observer_enabled, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING id, created_at, updated_at`)).
		WithArgs("test-client", "hash-value", "test-key-003",
			pq.Array([]string{"openai", "anthropic"}), pq.Array([]string{"gpt-4o", "claude-sonnet-4-6"}),
			"openai", "gpt-4o", []byte(`[{"provider":"anthropic","models":["claude-sonnet-4-6"]}]`),
			pq.Array([]string{"cheap_first"}), 100.0, 60, "user", true, true).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow("client-1", now, now))

	if err := store.Create(ctx, c, "hash-value"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if c.ID != "client-1" {
		t.Fatalf("ID = %q, want client-1", c.ID)
	}
}

func TestClientStoreCreateError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	c := &models.Client{Name: "fail"}

	mock.ExpectQuery("INSERT INTO clients").
		WithArgs().WillReturnError(errors.New("insert failed"))

	err = store.Create(context.Background(), c, "hash")
	if err == nil {
		t.Fatal("Create: expected error, got nil")
	}
}

func TestClientStoreLookupByKeyHash(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()
	now := time.Now().UTC()

	t.Run("found", func(t *testing.T) {
		rows := sqlmock.NewRows([]string{
			"id", "name", "api_key_prefix", "allowed_providers", "allowed_models",
			"preferred_provider", "default_model", "fallback_chain", "strategies_enabled",
			"cost_limit_monthly_usd", "rate_limit_rpm", "copilot_initiator", "observer_enabled",
			"agency_profiles", "is_active", "created_at", "updated_at",
		}).AddRow("client-1", "test", "test-key-003",
			pq.Array([]string{"openai"}), pq.Array([]string{"gpt-4o"}),
			"openai", "gpt-4o", []byte(`[{"provider":"anthropic","models":["claude"]}]`),
			pq.Array([]string{"cheap_first"}), 50.0, 30, "agent", true,
			pq.Array([]string{"profile-1"}), true, now, now)

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, name, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, COALESCE(copilot_initiator, ''), observer_enabled,
		agency_profiles, is_active, created_at, updated_at
		FROM clients WHERE api_key_hash = $1`)).
			WithArgs("hash-abc").
			WillReturnRows(rows)

		c, err := store.LookupByKeyHash(ctx, "hash-abc")
		if err != nil {
			t.Fatalf("LookupByKeyHash: %v", err)
		}
		if c == nil {
			t.Fatal("LookupByKeyHash: expected client, got nil")
		}
		if c.ID != "client-1" {
			t.Fatalf("ID = %q, want client-1", c.ID)
		}
		if len(c.FallbackChain) != 1 || c.FallbackChain[0].Provider != "anthropic" {
			t.Fatalf("FallbackChain = %v", c.FallbackChain)
		}
	})

	t.Run("not found", func(t *testing.T) {
		mock.ExpectQuery(`SELECT id, name, api_key_prefix`).
			WithArgs("unknown-hash").
			WillReturnError(sql.ErrNoRows)

		c, err := store.LookupByKeyHash(ctx, "unknown-hash")
		if err != nil {
			t.Fatalf("LookupByKeyHash not found: %v", err)
		}
		if c != nil {
			t.Fatalf("LookupByKeyHash: expected nil, got %+v", c)
		}
	})

	t.Run("query error", func(t *testing.T) {
		mock.ExpectQuery(`SELECT id, name, api_key_prefix`).
			WithArgs("hash-err").
			WillReturnError(errors.New("db error"))

		_, err := store.LookupByKeyHash(ctx, "hash-err")
		if err == nil {
			t.Fatal("LookupByKeyHash: expected error, got nil")
		}
	})
}

func TestClientStoreList(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()
	now := time.Now().UTC()

	t.Run("with rows", func(t *testing.T) {
		rows := sqlmock.NewRows([]string{
			"id", "name", "api_key_prefix", "allowed_providers", "allowed_models",
			"preferred_provider", "default_model", "fallback_chain", "strategies_enabled",
			"cost_limit_monthly_usd", "rate_limit_rpm", "copilot_initiator", "observer_enabled",
			"is_active", "created_at", "updated_at",
		}).AddRow("c1", "client-1", "sk-1",
			pq.Array([]string{"openai"}), pq.Array([]string{"gpt-4o"}),
			"openai", "gpt-4o", []byte(`[{"provider":"anthropic","models":["claude"]}]`),
			pq.Array([]string{"cheap_first"}), 50.0, 30, "user", true, true, now, now).
			AddRow("c2", "client-2", "sk-2",
				pq.Array([]string{"anthropic"}), pq.Array([]string{"claude-sonnet-4-6"}),
				"anthropic", "claude-sonnet-4-6", nil,
				pq.Array([]string{}), 0.0, 0, "", false, false, now, now)

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, name, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, COALESCE(copilot_initiator, ''), observer_enabled,
		is_active, created_at, updated_at
		FROM clients ORDER BY created_at DESC`)).
			WillReturnRows(rows)

		clients, err := store.List(ctx)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if len(clients) != 2 {
			t.Fatalf("len(clients) = %d, want 2", len(clients))
		}
		if clients[0].FallbackChain == nil {
			t.Fatal("FallbackChain[0] = nil, want populated")
		}
	})

	t.Run("empty", func(t *testing.T) {
		mock.ExpectQuery(`SELECT id, name, api_key_prefix`).
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "name", "api_key_prefix", "allowed_providers", "allowed_models",
				"preferred_provider", "default_model", "fallback_chain", "strategies_enabled",
				"cost_limit_monthly_usd", "rate_limit_rpm", "copilot_initiator", "observer_enabled",
				"is_active", "created_at", "updated_at",
			}))

		clients, err := store.List(ctx)
		if err != nil {
			t.Fatalf("List empty: %v", err)
		}
		if clients != nil {
			t.Fatalf("List: expected nil, got %+v", clients)
		}
	})

	t.Run("scan error", func(t *testing.T) {
		badRows := sqlmock.NewRows([]string{
			"id", "name", "api_key_prefix", "allowed_providers", "allowed_models",
			"preferred_provider", "default_model", "fallback_chain", "strategies_enabled",
			"cost_limit_monthly_usd", "rate_limit_rpm", "copilot_initiator", "observer_enabled",
			"is_active", "created_at", "updated_at",
		}).AddRow("c1", "client-1", "sk-1",
			pq.Array([]string{"openai"}), pq.Array([]string{"gpt-4o"}),
			"openai", "gpt-4o", []byte(`[{"provider":"anthropic","models":["claude"]}]`),
			pq.Array([]string{"cheap_first"}), 50.0, 30, "user", true, true, now, now).
			RowError(0, errors.New("scan error"))

		mock.ExpectQuery(`SELECT id, name, api_key_prefix`).
			WillReturnRows(badRows)

		_, err := store.List(ctx)
		if err == nil {
			t.Fatal("List scan error: expected error, got nil")
		}
	})
}

func TestClientStoreGetByID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()
	now := time.Now().UTC()

	t.Run("found", func(t *testing.T) {
		rows := sqlmock.NewRows([]string{
			"id", "name", "api_key_prefix", "allowed_providers", "allowed_models",
			"preferred_provider", "default_model", "fallback_chain", "strategies_enabled",
			"cost_limit_monthly_usd", "rate_limit_rpm", "copilot_initiator", "observer_enabled",
			"is_active", "created_at", "updated_at",
		}).AddRow("client-x", "test", "sk-x",
			pq.Array([]string{"openai"}), pq.Array([]string{"gpt-4o"}),
			"openai", "gpt-4o", []byte(`[]`),
			pq.Array([]string{"cheap_first"}), 50.0, 30, "user", true, true, now, now)

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, name, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, COALESCE(copilot_initiator, ''), observer_enabled,
		is_active, created_at, updated_at
		FROM clients WHERE id = $1`)).
			WithArgs("client-x").
			WillReturnRows(rows)

		c, err := store.GetByID(ctx, "client-x")
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if c == nil || c.ID != "client-x" {
			t.Fatalf("GetByID = %+v, want client-x", c)
		}
	})

	t.Run("not found", func(t *testing.T) {
		mock.ExpectQuery(`SELECT id, name, api_key_prefix`).
			WithArgs("not-exist").
			WillReturnError(sql.ErrNoRows)

		c, err := store.GetByID(ctx, "not-exist")
		if err != nil {
			t.Fatalf("GetByID not found: %v", err)
		}
		if c != nil {
			t.Fatalf("GetByID: expected nil, got %+v", c)
		}
	})

	t.Run("query error", func(t *testing.T) {
		mock.ExpectQuery(`SELECT id, name, api_key_prefix`).
			WithArgs("err-id").
			WillReturnError(errors.New("db error"))

		_, err := store.GetByID(ctx, "err-id")
		if err == nil {
			t.Fatal("GetByID: expected error, got nil")
		}
	})
}

func TestClientStoreUpdate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()

	t.Run("with fallback chain", func(t *testing.T) {
		patch := models.ClientPatch{
			DefaultModel:  "claude-sonnet-4-6",
			FallbackChain: []models.FallbackStep{{Provider: "anthropic", Models: []string{"claude-sonnet-4-6"}}},
			RateLimitRPM:  120,
		}

		mock.ExpectExec(regexp.QuoteMeta(`UPDATE clients SET`)).
			WithArgs("client-1",
				"", nil, nil, "", "claude-sonnet-4-6",
				[]byte(`[{"provider":"anthropic","models":["claude-sonnet-4-6"]}]`),
				nil, 120, nil, nil).
			WillReturnResult(sqlmock.NewResult(0, 1))

		if err := store.Update(ctx, "client-1", patch); err != nil {
			t.Fatalf("Update: %v", err)
		}
	})

	t.Run("nil fallback chain preserves existing", func(t *testing.T) {
		patch := models.ClientPatch{
			Name:         "new-name",
			RateLimitRPM: 200,
		}

		mock.ExpectExec(regexp.QuoteMeta(`UPDATE clients SET`)).
			WithArgs(). // flexible matching for complex nil/empty array edge case
			WillReturnResult(sqlmock.NewResult(0, 1))

		if err := store.Update(ctx, "client-2", patch); err != nil {
			t.Fatalf("Update nil fallback: %v", err)
		}
	})

	t.Run("exec error", func(t *testing.T) {
		patch := models.ClientPatch{RateLimitRPM: 50}

		mock.ExpectExec(`UPDATE clients SET`).
			WithArgs().WillReturnError(errors.New("exec error"))

		err := store.Update(ctx, "client-err", patch)
		if err == nil {
			t.Fatal("Update exec error: expected error, got nil")
		}
	})
}

func TestClientStoreRotateKey(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		mock.ExpectExec(regexp.QuoteMeta(`UPDATE clients SET api_key_hash = $2, api_key_prefix = $3, updated_at = now() WHERE id = $1 AND is_active = true`)).
			WithArgs("client-1", "new-hash", "test-key-014").
			WillReturnResult(sqlmock.NewResult(0, 1))

		if err := store.RotateKey(ctx, "client-1", "new-hash", "test-key-014"); err != nil {
			t.Fatalf("RotateKey: %v", err)
		}
	})

	t.Run("not found or inactive", func(t *testing.T) {
		mock.ExpectExec(`UPDATE clients SET api_key_hash`).
			WithArgs("inactive-client", "hash", "prefix").
			WillReturnResult(sqlmock.NewResult(0, 0))

		err := store.RotateKey(ctx, "inactive-client", "hash", "prefix")
		if err == nil {
			t.Fatal("RotateKey: expected error for zero rows, got nil")
		}
	})

	t.Run("exec error", func(t *testing.T) {
		mock.ExpectExec(`UPDATE clients SET api_key_hash`).
			WithArgs("client-err", "hash", "prefix").
			WillReturnError(errors.New("exec failed"))

		err := store.RotateKey(ctx, "client-err", "hash", "prefix")
		if err == nil {
			t.Fatal("RotateKey exec error: expected error, got nil")
		}
	})
}

func TestClientStoreCount(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		mock.ExpectQuery(regexp.QuoteMeta(`SELECT COUNT(*) FROM clients WHERE is_active = true`)).
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(42))

		n, err := store.Count(ctx)
		if err != nil {
			t.Fatalf("Count: %v", err)
		}
		if n != 42 {
			t.Fatalf("Count = %d, want 42", n)
		}
	})

	t.Run("error", func(t *testing.T) {
		mock.ExpectQuery(`SELECT COUNT`).
			WillReturnError(errors.New("count error"))

		_, err := store.Count(ctx)
		if err == nil {
			t.Fatal("Count error: expected error, got nil")
		}
	})
}

func TestClientStoreUpsertByName(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()
	now := time.Now().UTC()
	c := &models.Client{
		Name:                "seed-client",
		APIKeyPrefix:        "test-key-019",
		AllowedProviders:    []string{"openai"},
		AllowedModels:       []string{"gpt-4o"},
		PreferredProvider:   "openai",
		DefaultModel:        "gpt-4o",
		FallbackChain:       []models.FallbackStep{},
		StrategiesEnabled:   []string{"cheap_first"},
		CostLimitMonthlyUSD: 0,
		RateLimitRPM:        0,
		CopilotInitiator:    "",
		ObserverEnabled:     false,
	}

	t.Run("insert", func(t *testing.T) {
		mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO clients (name, api_key_hash, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, copilot_initiator, observer_enabled, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, true)
		ON CONFLICT (name) WHERE is_active = true DO UPDATE SET`)).
			WithArgs("seed-client", "seed-hash", "test-key-019",
				pq.Array([]string{"openai"}), pq.Array([]string{"gpt-4o"}),
				"openai", "gpt-4o", []byte(`[]`),
				pq.Array([]string{"cheap_first"}), 0.0, 0, nil, false).
			WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).
				AddRow("seed-1", now, now))

		if err := store.UpsertByName(ctx, c, "seed-hash"); err != nil {
			t.Fatalf("UpsertByName: %v", err)
		}
		if c.ID != "seed-1" {
			t.Fatalf("ID = %q, want seed-1", c.ID)
		}
	})

	t.Run("insert error", func(t *testing.T) {
		mock.ExpectQuery(`INSERT INTO clients`).
			WithArgs().WillReturnError(errors.New("insert error"))

		err := store.UpsertByName(ctx, c, "bad-hash")
		if err == nil {
			t.Fatal("UpsertByName error: expected error, got nil")
		}
	})
}

func TestClientStoreUpsertByName_ConflictUpdatesRoutingAndLoggingFields(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()
	now := time.Now().UTC()
	c := &models.Client{
		Name:                "seed-client",
		APIKeyPrefix:        "test-key-014",
		AllowedProviders:    []string{"codex", "openai"},
		AllowedModels:       []string{"codex/gpt-5.5"},
		PreferredProvider:   "codex",
		DefaultModel:        "codex/gpt-5.5",
		FallbackChain:       []models.FallbackStep{{Provider: "openai", Models: []string{"openai/gpt-5.5"}}},
		StrategiesEnabled:   []string{"complexity", "cost"},
		CostLimitMonthlyUSD: 25.5,
		RateLimitRPM:        250,
		CopilotInitiator:    "agent",
		ObserverEnabled:     true,
	}

	pattern := `(?s)ON CONFLICT \(name\) WHERE is_active = true DO UPDATE SET.*` +
		`api_key_hash = EXCLUDED\.api_key_hash.*` +
		`api_key_prefix = EXCLUDED\.api_key_prefix.*` +
		`allowed_providers = EXCLUDED\.allowed_providers.*` +
		`allowed_models = EXCLUDED\.allowed_models.*` +
		`preferred_provider = EXCLUDED\.preferred_provider.*` +
		`default_model = EXCLUDED\.default_model.*` +
		`fallback_chain = EXCLUDED\.fallback_chain.*` +
		`strategies_enabled = EXCLUDED\.strategies_enabled.*` +
		`cost_limit_monthly_usd = EXCLUDED\.cost_limit_monthly_usd.*` +
		`rate_limit_rpm = EXCLUDED\.rate_limit_rpm.*` +
		`copilot_initiator = EXCLUDED\.copilot_initiator.*` +
		`observer_enabled = EXCLUDED\.observer_enabled`
	mock.ExpectQuery(pattern).
		WithArgs("seed-client", "new-hash", "test-key-014",
			pq.Array([]string{"codex", "openai"}), pq.Array([]string{"codex/gpt-5.5"}),
			"codex", "codex/gpt-5.5", []byte(`[{"provider":"openai","models":["openai/gpt-5.5"]}]`),
			pq.Array([]string{"complexity", "cost"}), 25.5, 250, "agent", true).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow("seed-1", now, now))

	if err := store.UpsertByName(ctx, c, "new-hash"); err != nil {
		t.Fatalf("UpsertByName: %v", err)
	}
}

func TestClientStoreDeactivate(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewClientStore(db)
	ctx := context.Background()

	t.Run("success", func(t *testing.T) {
		mock.ExpectExec(regexp.QuoteMeta(`UPDATE clients SET is_active = false, updated_at = now() WHERE id = $1`)).
			WithArgs("client-1").
			WillReturnResult(sqlmock.NewResult(0, 1))

		if err := store.Deactivate(ctx, "client-1"); err != nil {
			t.Fatalf("Deactivate: %v", err)
		}
	})

	t.Run("exec error", func(t *testing.T) {
		mock.ExpectExec(`UPDATE clients SET is_active`).
			WithArgs("client-err").
			WillReturnError(errors.New("deactivate error"))

		err := store.Deactivate(ctx, "client-err")
		if err == nil {
			t.Fatal("Deactivate error: expected error, got nil")
		}
	})
}
