package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// catalog.json is the single place where a software is declared. Adding an entry makes it appear in the
// portal tabs, cards and request form, and makes it accepted by the inbox and by SOFTWARE_ADMINS.
//
//go:embed catalog.json
var catalogJSON []byte

type catalogDemo struct {
	Type string `json:"type"`
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}

type catalogEntry struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	OptionLabel      string      `json:"option_label"`
	OptionLabelAr    string      `json:"option_label_ar,omitempty"`
	TabLabel         string      `json:"tab_label"`
	Icon             string      `json:"icon"`
	CardTitle        string      `json:"card_title"`
	CardSummary      string      `json:"card_summary"`
	CardNote         string      `json:"card_note,omitempty"`
	Live             bool        `json:"live"`
	Badge            string      `json:"badge"`
	Title            string      `json:"title"`
	Description      string      `json:"description"`
	Features         []string    `json:"features"`
	Specs            [][2]string `json:"specs"`
	TrialDays        int         `json:"trial_days"`
	Demo             catalogDemo `json:"demo"`
	SubscriptionText string      `json:"subscription_text"`
}

var catalogIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,39}$`)

// parseCatalog validates a catalog so that a typo in catalog.json is caught by tests and at start-up.
func parseCatalog(data []byte) ([]catalogEntry, error) {
	var entries []catalogEntry
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&entries); err != nil {
		return nil, fmt.Errorf("catalog.json: %w", err)
	}
	if len(entries) == 0 {
		return nil, errors.New("catalog.json must list at least one software")
	}
	ids := map[string]bool{}
	names := map[string]bool{}
	for i, entry := range entries {
		label := fmt.Sprintf("catalog.json entry %d (%q)", i+1, entry.ID)
		switch {
		case !catalogIDPattern.MatchString(entry.ID):
			return nil, fmt.Errorf("%s: id must be lowercase letters, digits and hyphens", label)
		case ids[entry.ID]:
			return nil, fmt.Errorf("%s: duplicate id", label)
		case strings.TrimSpace(entry.Name) == "" || len(entry.Name) > 120:
			return nil, fmt.Errorf("%s: name is required (120 characters at most)", label)
		case names[entry.Name]:
			return nil, fmt.Errorf("%s: duplicate name", label)
		case entry.OptionLabel == "" || entry.TabLabel == "" || entry.CardTitle == "" || entry.CardSummary == "" ||
			entry.Badge == "" || entry.Title == "" || entry.Description == "" || entry.SubscriptionText == "":
			return nil, fmt.Errorf("%s: option_label, tab_label, card_title, card_summary, badge, title, description and subscription_text are required", label)
		case len(entry.Features) == 0 || len(entry.Specs) == 0:
			return nil, fmt.Errorf("%s: features and specs are required", label)
		case entry.TrialDays < 0 || entry.TrialDays > 90:
			return nil, fmt.Errorf("%s: trial_days must be between 0 and 90", label)
		}
		switch entry.Demo.Type {
		case "link":
			parsed, err := url.Parse(entry.Demo.URL)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && !(parsed.Scheme == "http" && parsed.Hostname() == "localhost")) {
				return nil, fmt.Errorf("%s: demo.url must be an https URL", label)
			}
			fallthrough
		case "request", "pending":
			if strings.TrimSpace(entry.Demo.Text) == "" {
				return nil, fmt.Errorf("%s: demo.text is required", label)
			}
		default:
			return nil, fmt.Errorf("%s: demo.type must be link, request or pending", label)
		}
		ids[entry.ID] = true
		names[entry.Name] = true
	}
	return entries, nil
}

func mustLoadCatalog() []catalogEntry {
	entries, err := parseCatalog(catalogJSON)
	if err != nil {
		panic(err)
	}
	return entries
}

var catalog = mustLoadCatalog()

func (a *application) handleCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, http.StatusOK, map[string]any{"software": catalog})
}
