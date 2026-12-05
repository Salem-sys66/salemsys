package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedCatalogIsValid(t *testing.T) {
	entries, err := parseCatalog(catalogJSON)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(catalog) {
		t.Fatalf("loaded %d entries, catalog has %d", len(entries), len(catalog))
	}
	if !validSoftware(expertAutoSoftware) {
		t.Fatalf("catalog.json must declare %q because its subscriptions are activated from /admin", expertAutoSoftware)
	}
	if validSoftware("Logiciel inconnu") {
		t.Fatal("an undeclared software was accepted")
	}
}

func TestParseCatalogRejectsMistakes(t *testing.T) {
	const entry = `{"id":"demo-app","name":"Demo App","option_label":"Demo App","tab_label":"Demo","icon":"x","card_title":"Demo",
		"card_summary":"s","live":false,"badge":"b","title":"t","description":"d","features":["f"],"specs":[["k","v"]],
		"trial_days":0,"demo":{"type":"request","text":"Demo"},"subscription_text":"Abonnement"}`
	if _, err := parseCatalog([]byte("[" + entry + "]")); err != nil {
		t.Fatalf("valid entry rejected: %v", err)
	}
	tests := map[string]string{
		"empty catalog":      `[]`,
		"duplicate id":       "[" + entry + "," + strings.Replace(entry, `"name":"Demo App"`, `"name":"Other"`, 1) + "]",
		"duplicate name":     "[" + entry + "," + strings.Replace(entry, `"id":"demo-app"`, `"id":"other"`, 1) + "]",
		"bad id":             "[" + strings.Replace(entry, `"id":"demo-app"`, `"id":"Demo App"`, 1) + "]",
		"unknown field":      "[" + strings.Replace(entry, `"icon":"x"`, `"icon":"x","price":1`, 1) + "]",
		"missing title":      "[" + strings.Replace(entry, `"title":"t"`, `"title":""`, 1) + "]",
		"trial too long":     "[" + strings.Replace(entry, `"trial_days":0`, `"trial_days":365`, 1) + "]",
		"unknown demo type":  "[" + strings.Replace(entry, `"type":"request"`, `"type":"download"`, 1) + "]",
		"insecure demo link": "[" + strings.Replace(entry, `"demo":{"type":"request","text":"Demo"}`, `"demo":{"type":"link","text":"Demo","url":"http://example.com/app"}`, 1) + "]",
		"javascript link":    "[" + strings.Replace(entry, `"demo":{"type":"request","text":"Demo"}`, `"demo":{"type":"link","text":"Demo","url":"javascript:alert(1)"}`, 1) + "]",
	}
	for name, raw := range tests {
		if _, err := parseCatalog([]byte(raw)); err == nil {
			t.Errorf("%s: invalid catalog accepted", name)
		}
	}
}

func TestHandleCatalog(t *testing.T) {
	app := &application{}
	response := httptest.NewRecorder()
	app.handleCatalog(response, httptest.NewRequest(http.MethodGet, "/api/public/catalog", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
	var body struct {
		Software []catalogEntry `json:"software"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || len(body.Software) != len(catalog) {
		t.Fatalf("catalog response = %v, err = %v", body, err)
	}
	post := httptest.NewRecorder()
	app.handleCatalog(post, httptest.NewRequest(http.MethodPost, "/api/public/catalog", nil))
	if post.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want %d", post.Code, http.StatusMethodNotAllowed)
	}
}
