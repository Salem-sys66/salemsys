package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateInquiry(t *testing.T) {
	tests := []struct {
		name    string
		input   inquiryInput
		wantErr bool
	}{
		{
			name: "valid monthly subscription",
			input: inquiryInput{
				Type: "subscription", Software: "Expert Automobile Algérie", Period: "monthly",
				Name: "Garage Salem", Email: "salem@example.com", Message: "Je souhaite un abonnement.",
			},
		},
		{
			name: "valid feedback without period",
			input: inquiryInput{
				Type: "feedback", Software: "FlexyCore (Télécoms & Grossistes)",
				Name: "Boutique Salem", Email: "owner@example.com", Message: "Un problème à signaler.",
			},
		},
		{
			name: "subscription requires a period",
			input: inquiryInput{
				Type: "subscription", Software: "Expert Automobile Algérie",
				Name: "Garage Salem", Email: "salem@example.com", Message: "Je souhaite un abonnement.",
			},
			wantErr: true,
		},
		{
			name: "demo cannot include a period",
			input: inquiryInput{
				Type: "demo", Software: "FlexyCore (Télécoms & Grossistes)", Period: "annual",
				Name: "Boutique Salem", Email: "owner@example.com", Message: "Je souhaite une démo.",
			},
			wantErr: true,
		},
		{
			name: "unknown product",
			input: inquiryInput{
				Type: "demo", Software: "Unknown", Name: "Salem",
				Email: "salem@example.com", Message: "Je souhaite une démo.",
			},
			wantErr: true,
		},
		{
			name: "invalid email",
			input: inquiryInput{
				Type: "feedback", Software: "FlexyCore (Télécoms & Grossistes)",
				Name: "Salem", Email: "bad email with spaces", Message: "Un problème à signaler.",
			},
			wantErr: true,
		},
		{
			name: "message too short",
			input: inquiryInput{
				Type: "feedback", Software: "FlexyCore (Télécoms & Grossistes)",
				Name: "Salem", Email: "salem@example.com", Message: "Non",
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := validateInquiry(test.input)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateInquiry() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestHandlePublicRequestRejectsInvalidInput(t *testing.T) {
	app := &application{}
	request := httptest.NewRequest(http.MethodPost, "/api/public/requests", strings.NewReader(
		`{"request_type":"demo","software":"unknown","name":"Salem","email":"salem@example.com","message":"Demo please"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()

	app.handlePublicRequest(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}

func TestServeLogo(t *testing.T) {
	app := &application{}
	request := httptest.NewRequest(http.MethodGet, "/salemsys-logo.svg", nil)
	response := httptest.NewRecorder()

	app.serveLogo(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if got := response.Header().Get("Content-Type"); got != "image/svg+xml" {
		t.Fatalf("Content-Type = %q, want image/svg+xml", got)
	}
	if !strings.Contains(response.Body.String(), "SalemSys shield ZS") {
		t.Fatal("response does not contain the SalemSys shield logo")
	}
}

func TestRequireAdmin(t *testing.T) {
	app := &application{adminEmail: "admin@example.com", adminPassword: "a-unique-password-123"}
	called := false
	handler := app.requireAdmin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))

	tests := []struct {
		name     string
		email    string
		password string
		wantCode int
	}{
		{name: "missing credentials", wantCode: http.StatusUnauthorized},
		{name: "incorrect password", email: "admin@example.com", password: "wrong", wantCode: http.StatusUnauthorized},
		{name: "valid credentials", email: "admin@example.com", password: "a-unique-password-123", wantCode: http.StatusNoContent},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			called = false
			request := httptest.NewRequest(http.MethodGet, "/api/admin/requests", nil)
			if test.email != "" || test.password != "" {
				request.SetBasicAuth(test.email, test.password)
			}
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != test.wantCode {
				t.Fatalf("status = %d, want %d", response.Code, test.wantCode)
			}
			if called != (test.wantCode == http.StatusNoContent) {
				t.Fatalf("next handler called = %v, want %v", called, test.wantCode == http.StatusNoContent)
			}
		})
	}
}

func TestUpdateInquiryStatusRejectsTrailingJSON(t *testing.T) {
	app := &application{}
	request := httptest.NewRequest(http.MethodPut, "/api/admin/requests/example-id", strings.NewReader(
		`{"status":"new"} {"status":"resolved"}`,
	))
	response := httptest.NewRecorder()

	app.updateInquiryStatus(response, request, "example-id")

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}

func TestHandleAdminSubscriptionRejectsInvalidDeviceCode(t *testing.T) {
	app := &application{
		licenseServerURL:        "https://licenses.example.com",
		licenseServerAdminToken: "server-side-secret",
	}
	request := httptest.NewRequest(http.MethodPost, "/api/admin/subscriptions", strings.NewReader(
		`{"device_code":"invalid","period":"monthly","operation_id":"123e4567-e89b-12d3-a456-426614174000"}`,
	))
	response := httptest.NewRecorder()

	app.handleAdminSubscription(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}

func TestHandleAdminSubscriptionForwardsPrivateGrant(t *testing.T) {
	const (
		deviceCode  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		operationID = "123e4567-e89b-12d3-a456-426614174000"
		adminToken  = "server-side-secret"
	)
	licenseServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/admin/subscriptions" {
			t.Errorf("path = %q, want /v1/admin/subscriptions", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+adminToken {
			t.Errorf("Authorization = %q, want bearer token", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read forwarded body: %v", err)
		}
		if !strings.Contains(string(body), deviceCode) || !strings.Contains(string(body), operationID) {
			t.Errorf("forwarded body is missing the device code or operation ID: %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"active","period":"monthly","expires_at":"2027-01-03T02:00:00Z"}`)
	}))
	defer licenseServer.Close()

	app := &application{
		licenseServerURL:        licenseServer.URL,
		licenseServerAdminToken: adminToken,
		licenseServerHTTPClient: licenseServer.Client(),
	}
	request := httptest.NewRequest(http.MethodPost, "/api/admin/subscriptions", strings.NewReader(
		`{"device_code":"`+deviceCode+`","period":"monthly","operation_id":"`+operationID+`"}`,
	))
	response := httptest.NewRecorder()

	app.handleAdminSubscription(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", response.Code, http.StatusOK, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"expires_at":"2027-01-03T02:00:00Z"`) {
		t.Fatalf("response does not contain the expiration: %s", response.Body.String())
	}
}

func TestParseSoftwareAdmins(t *testing.T) {
	valid := `[{"email":"flexy@example.com","password":"a-unique-password-123","software":"FlexyCore (Télécoms & Grossistes)"}]`
	admins, err := parseSoftwareAdmins(valid, "admin@example.com")
	if err != nil || len(admins) != 1 || admins[0].Software != "FlexyCore (Télécoms & Grossistes)" {
		t.Fatalf("parseSoftwareAdmins() = %#v, %v", admins, err)
	}
	if admins, err := parseSoftwareAdmins("", "admin@example.com"); err != nil || admins != nil {
		t.Fatalf("empty SOFTWARE_ADMINS = %#v, %v", admins, err)
	}
	invalid := map[string]string{
		"short password":   `[{"email":"a@example.com","password":"short","software":"Expert Automobile Algérie"}]`,
		"unknown software": `[{"email":"a@example.com","password":"a-unique-password-123","software":"Autre"}]`,
		"global email":     `[{"email":"ADMIN@example.com","password":"a-unique-password-123","software":"Expert Automobile Algérie"}]`,
		"duplicate email":  `[{"email":"a@example.com","password":"a-unique-password-123","software":"Expert Automobile Algérie"},{"email":"a@example.com","password":"another-unique-password","software":"World-Bus (E-Commerce)"}]`,
		"unknown field":    `[{"email":"a@example.com","password":"a-unique-password-123","software":"Expert Automobile Algérie","role":"root"}]`,
	}
	for name, raw := range invalid {
		if _, err := parseSoftwareAdmins(raw, "admin@example.com"); err == nil {
			t.Errorf("%s: invalid SOFTWARE_ADMINS accepted", name)
		}
	}
}

func TestRequireAdminSetsSoftwareScope(t *testing.T) {
	app := &application{
		adminEmail:    "admin@example.com",
		adminPassword: "a-unique-password-123",
		softwareAdmins: []softwareAdmin{
			{Email: "flexy@example.com", Password: "flexy-unique-password-1", Software: "FlexyCore (Télécoms & Grossistes)"},
		},
	}
	var got adminIdentity
	handler := app.requireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = adminFrom(r)
		w.WriteHeader(http.StatusNoContent)
	}))
	tests := []struct {
		name, email, password string
		wantCode              int
		wantSoftware          string
	}{
		{name: "global administrator", email: "admin@example.com", password: "a-unique-password-123", wantCode: http.StatusNoContent},
		{name: "software administrator", email: "flexy@example.com", password: "flexy-unique-password-1", wantCode: http.StatusNoContent, wantSoftware: "FlexyCore (Télécoms & Grossistes)"},
		{name: "software administrator wrong password", email: "flexy@example.com", password: "a-unique-password-123", wantCode: http.StatusUnauthorized},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got = adminIdentity{Software: "unset"}
			request := httptest.NewRequest(http.MethodGet, "/api/admin/requests", nil)
			request.SetBasicAuth(test.email, test.password)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.wantCode {
				t.Fatalf("status = %d, want %d", response.Code, test.wantCode)
			}
			if test.wantCode == http.StatusNoContent && got.Software != test.wantSoftware {
				t.Fatalf("identity software = %q, want %q", got.Software, test.wantSoftware)
			}
		})
	}
}

func TestSubscriptionActivationIsLimitedToExpertAuto(t *testing.T) {
	app := &application{licenseServerURL: "https://licenses.example.com", licenseServerAdminToken: "server-side-secret"}
	for _, software := range []string{"FlexyCore (Télécoms & Grossistes)", "World-Bus (E-Commerce)"} {
		request := httptest.NewRequest(http.MethodPost, "/api/admin/subscriptions", strings.NewReader(`{}`))
		request = request.WithContext(context.WithValue(request.Context(), adminContextKey{}, adminIdentity{Software: software}))
		response := httptest.NewRecorder()
		app.handleAdminSubscription(response, request)
		if response.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want %d", software, response.Code, http.StatusForbidden)
		}
	}
	if !(adminIdentity{Software: expertAutoSoftware}).canActivateSubscriptions() || !(adminIdentity{}).canActivateSubscriptions() {
		t.Fatal("Expert Auto and global administrators must be able to activate subscriptions")
	}
}
