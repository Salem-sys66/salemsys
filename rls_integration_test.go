package main

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"
)

// TestInquiryRLSSeparatesSoftware needs a PostgreSQL role without SUPERUSER or BYPASSRLS in TEST_DATABASE_URL.
func TestInquiryRLSSeparatesSoftware(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS salemsys_inquiries`); err != nil {
		t.Fatal(err)
	}
	if err := createSchema(ctx, db); err != nil {
		t.Fatalf("createSchema() = %v", err)
	}
	app := &application{db: db}

	for id, software := range map[string]string{"flexy-1": "FlexyCore (Télécoms & Grossistes)", "auto-1": expertAutoSoftware} {
		tx, err := app.scopedTx(ctx, adminIdentity{}, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO salemsys_inquiries (id, request_type, software, name, email, message) VALUES ($1, 'demo', $2, 'Client', 'client@example.com', 'Bonjour')`, id, software); err != nil {
			t.Fatalf("public insert for %s: %v", software, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}

	count := func(identity adminIdentity, authenticated bool) int {
		t.Helper()
		tx, err := app.scopedTx(ctx, identity, authenticated)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var total int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM salemsys_inquiries`).Scan(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}
	if got := count(adminIdentity{}, true); got != 2 {
		t.Errorf("global administrator sees %d requests, want 2", got)
	}
	if got := count(adminIdentity{Software: expertAutoSoftware}, true); got != 1 {
		t.Errorf("Expert Auto administrator sees %d requests, want 1", got)
	}
	if got := count(adminIdentity{}, false); got != 0 {
		t.Errorf("unauthenticated scope sees %d requests, want 0", got)
	}

	update := func(identity adminIdentity, id string) int64 {
		t.Helper()
		tx, err := app.scopedTx(ctx, identity, true)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		result, err := tx.ExecContext(ctx, `UPDATE salemsys_inquiries SET status='resolved' WHERE id=$1`, id)
		if err != nil {
			t.Fatal(err)
		}
		changed, _ := result.RowsAffected()
		return changed
	}
	if update(adminIdentity{Software: expertAutoSoftware}, "flexy-1") != 0 {
		t.Error("Expert Auto administrator updated a FlexyCore request")
	}
	if update(adminIdentity{Software: expertAutoSoftware}, "auto-1") != 1 {
		t.Error("Expert Auto administrator could not update its own request")
	}

	// Without a transaction-scoped context, reading must return nothing, even through the application role.
	var visible int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM salemsys_inquiries`).Scan(&visible); err != nil {
		t.Fatal(err)
	}
	if visible != 0 {
		t.Errorf("a query without RLS context sees %d requests, want 0", visible)
	}
}
