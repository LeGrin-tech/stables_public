package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stables-dev/stables/gateway/internal/models"
)

func TestProviderAccountStoreCreateAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewProviderAccountStore(db)
	ctx := context.Background()
	createdAt := time.Now().UTC()
	updatedAt := createdAt.Add(time.Minute)
	account := &models.ProviderAccount{
		Provider:        "openai",
		Label:           "primary",
		CredentialOwner: models.CredentialOwnerHouse,
		IsActive:        true,
	}

	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO provider_accounts (provider, label, credential_owner, env_var_name, is_active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at`)).
		WithArgs("openai", "primary", models.CredentialOwnerHouse, nil, true).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(7, createdAt, updatedAt))

	if err := store.CreateAccount(ctx, account); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if account.ID != 7 {
		t.Fatalf("ID = %d, want 7", account.ID)
	}
}

func TestProviderAccountStoreListAccounts(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		args     []driver.Value
	}{
		{name: "all", provider: "", args: nil},
		{name: "filtered", provider: "openai", args: []driver.Value{"openai"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("sqlmock.New: %v", err)
			}
			defer db.Close()

			store := NewProviderAccountStore(db)
			createdAt := time.Now().UTC()
			updatedAt := createdAt.Add(time.Minute)
			rows := sqlmock.NewRows([]string{"id", "provider", "label", "credential_owner", "env_var_name", "is_active", "created_at", "updated_at"}).
				AddRow(1, "openai", "primary", models.CredentialOwnerHouse, "OPENAI_KEY", true, createdAt, updatedAt)

			query := `SELECT id, provider, label, credential_owner, COALESCE(env_var_name,''), is_active, created_at, updated_at
			FROM provider_accounts ORDER BY id`
			if tt.provider != "" {
				query = `SELECT id, provider, label, credential_owner, COALESCE(env_var_name,''), is_active, created_at, updated_at
			FROM provider_accounts WHERE provider = $1 ORDER BY id`
				mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(tt.provider).WillReturnRows(rows)
			} else {
				mock.ExpectQuery(regexp.QuoteMeta(query)).WillReturnRows(rows)
			}

			accounts, err := store.ListAccounts(context.Background(), tt.provider)
			if err != nil {
				t.Fatalf("ListAccounts: %v", err)
			}
			if len(accounts) != 1 {
				t.Fatalf("len(accounts) = %d, want 1", len(accounts))
			}
			if accounts[0].EnvVarName != "OPENAI_KEY" {
				t.Fatalf("EnvVarName = %q, want OPENAI_KEY", accounts[0].EnvVarName)
			}
		})
	}
}

func TestProviderAccountStoreGetAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewProviderAccountStore(db)
	createdAt := time.Now().UTC()
	updatedAt := createdAt.Add(time.Minute)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, provider, label, credential_owner, COALESCE(env_var_name,''), is_active, created_at, updated_at
		FROM provider_accounts WHERE id = $1`)).
		WithArgs(3).
		WillReturnRows(sqlmock.NewRows([]string{"id", "provider", "label", "credential_owner", "env_var_name", "is_active", "created_at", "updated_at"}).AddRow(3, "openai", "primary", models.CredentialOwnerHouse, "OPENAI_KEY", true, createdAt, updatedAt))

	account, err := store.GetAccount(context.Background(), 3)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if account == nil || account.ID != 3 {
		t.Fatalf("account = %+v, want ID 3", account)
	}

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, provider, label, credential_owner, COALESCE(env_var_name,''), is_active, created_at, updated_at
		FROM provider_accounts WHERE id = $1`)).
		WithArgs(4).
		WillReturnError(sql.ErrNoRows)

	account, err = store.GetAccount(context.Background(), 4)
	if err != nil {
		t.Fatalf("GetAccount no rows: %v", err)
	}
	if account != nil {
		t.Fatalf("account = %+v, want nil", account)
	}
}

func TestProviderAccountStoreDeactivateAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewProviderAccountStore(db)
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE provider_accounts SET is_active = false, updated_at = NOW() WHERE id = $1`)).
		WithArgs(9).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := store.DeactivateAccount(context.Background(), 9); err != nil {
		t.Fatalf("DeactivateAccount: %v", err)
	}
}

func TestProviderAccountStoreBindings(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewProviderAccountStore(db)
	ctx := context.Background()
	createdAt := time.Now().UTC()
	binding := &models.ClientProviderBinding{ClientID: "client-1", Provider: "openai", ProviderAccountID: 11}

	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO client_provider_bindings (client_id, provider, provider_account_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (client_id, provider) DO UPDATE SET provider_account_id = EXCLUDED.provider_account_id
		RETURNING id, created_at`)).
		WithArgs("client-1", "openai", 11).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow(5, createdAt))

	if err := store.SetBinding(ctx, binding); err != nil {
		t.Fatalf("SetBinding: %v", err)
	}
	if binding.ID != 5 {
		t.Fatalf("ID = %d, want 5", binding.ID)
	}

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, client_id, provider, provider_account_id, created_at
		FROM client_provider_bindings WHERE client_id = $1 ORDER BY provider`)).
		WithArgs("client-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "client_id", "provider", "provider_account_id", "created_at"}).AddRow(5, "client-1", "openai", 11, createdAt))

	bindings, err := store.ListBindings(ctx, "client-1")
	if err != nil {
		t.Fatalf("ListBindings: %v", err)
	}
	if len(bindings) != 1 || bindings[0].ProviderAccountID != 11 {
		t.Fatalf("bindings = %+v, want provider_account_id 11", bindings)
	}

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, client_id, provider, provider_account_id, created_at
		FROM client_provider_bindings WHERE client_id = $1 AND provider = $2`)).
		WithArgs("client-1", "openai").
		WillReturnRows(sqlmock.NewRows([]string{"id", "client_id", "provider", "provider_account_id", "created_at"}).AddRow(5, "client-1", "openai", 11, createdAt))

	got, err := store.GetBindingForProvider(ctx, "client-1", "openai")
	if err != nil {
		t.Fatalf("GetBindingForProvider: %v", err)
	}
	if got == nil || got.ID != 5 {
		t.Fatalf("binding = %+v, want ID 5", got)
	}

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, client_id, provider, provider_account_id, created_at
		FROM client_provider_bindings WHERE client_id = $1 AND provider = $2`)).
		WithArgs("client-1", "copilot").
		WillReturnError(sql.ErrNoRows)

	got, err = store.GetBindingForProvider(ctx, "client-1", "copilot")
	if err != nil {
		t.Fatalf("GetBindingForProvider no rows: %v", err)
	}
	if got != nil {
		t.Fatalf("binding = %+v, want nil", got)
	}

	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM client_provider_bindings WHERE client_id = $1 AND provider = $2`)).
		WithArgs("client-1", "openai").
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := store.DeleteBinding(ctx, "client-1", "openai"); err != nil {
		t.Fatalf("DeleteBinding: %v", err)
	}
}

func TestProviderAccountStoreListBindingsQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewProviderAccountStore(db)
	queryErr := errors.New("query failed")
	mock.ExpectQuery("SELECT id, client_id, provider, provider_account_id, created_at").
		WithArgs("client-1").
		WillReturnError(queryErr)

	_, err = store.ListBindings(context.Background(), "client-1")
	if !errors.Is(err, queryErr) {
		t.Fatalf("err = %v, want wrapped %v", err, queryErr)
	}
}
