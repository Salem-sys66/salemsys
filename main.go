package main

import (
	"context"
	"crypto/rand"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

//go:embed index.html admin.html salemsys-logo.svg
var siteFiles embed.FS

const maxRequestBody = 5 * 1024 * 1024
const maxSubscriptionRequestBody = 1024
const expertAutoSoftware = "Expert Automobile Algérie"

//go:embed demo-expert-auto.html
var demoExpertAutoHTML []byte

//go:embed expert-auto.html
var expertAutoAppHTML []byte

//go:embed ocr
var ocrFS embed.FS

//go:embed z-scanner.html
var zScannerHTML []byte

//go:embed logo_expauto.png
var expertAutoLogoPNG []byte

type application struct {
	db                      *sql.DB
	adminEmail              string
	adminPassword           string
	softwareAdmins          []softwareAdmin
	licenseServerURL        string
	licenseServerAdminToken string
	licenseServerHTTPClient *http.Client
}

// softwareAdmin can only read and update the inquiries of one software; PostgreSQL row-level security enforces it.
type softwareAdmin struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	PaymentRef string `json:"payment_ref"`
	DeviceCode string `json:"device_code"`
	ProofData  string `json:"proof_data"`
	Software   string `json:"software"`
}

// adminIdentity is the authenticated inbox scope. An empty Software means the global administrator.
type adminIdentity struct {
	Software string
}

type adminContextKey struct{}

func (i adminIdentity) global() bool { return i.Software == "" }

func (i adminIdentity) canActivateSubscriptions() bool {
	return i.global() || i.Software == expertAutoSoftware
}

func adminFrom(r *http.Request) adminIdentity {
	identity, _ := r.Context().Value(adminContextKey{}).(adminIdentity)
	return identity
}

// validSoftware accepts the software declared in catalog.json; each one has its own inbox scope.
func validSoftware(name string) bool {
	for _, candidate := range catalog {
		if candidate.Name == name {
			return true
		}
	}
	return false
}

// parseSoftwareAdmins reads the SOFTWARE_ADMINS secret: a JSON array of {"email","password","software"}.
func parseSoftwareAdmins(raw, globalEmail string) ([]softwareAdmin, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var admins []softwareAdmin
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&admins); err != nil {
		return nil, fmt.Errorf("SOFTWARE_ADMINS must be a JSON array of email, password and software: %w", err)
	}
	seen := map[string]bool{strings.ToLower(globalEmail): true}
	for i := range admins {
		admins[i].Email = strings.TrimSpace(admins[i].Email)
		key := strings.ToLower(admins[i].Email)
		switch {
		case admins[i].Email == "" || len(admins[i].Email) > 254:
			return nil, errors.New("SOFTWARE_ADMINS contains an invalid email")
		case seen[key]:
			return nil, fmt.Errorf("SOFTWARE_ADMINS email %q is duplicated or reuses the global administrator", admins[i].Email)
		case len(admins[i].Password) < 16:
			return nil, fmt.Errorf("SOFTWARE_ADMINS password for %q must contain at least 16 characters", admins[i].Email)
		case !validSoftware(admins[i].Software):
			return nil, fmt.Errorf("SOFTWARE_ADMINS software %q is not a known software", admins[i].Software)
		}
		seen[key] = true
	}
	return admins, nil
}

type inquiry struct {
	ID        string    `json:"id"`
	Type      string    `json:"request_type"`
	Software  string    `json:"software"`
	Period    string    `json:"period"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Message   string    `json:"message"`
	ProofData string    `json:"proof_data"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type inquiryInput struct {
	Type       string `json:"request_type"`
	Software   string `json:"software"`
	Period     string `json:"period"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Message    string `json:"message"`
	Phone      string `json:"phone"`
	Password   string `json:"password"`
	PaymentRef string `json:"payment_ref"`
	DeviceCode string `json:"device_code"`
	ProofData  string `json:"proof_data"`
	Website    string `json:"website"`
}

type subscriptionGrantInput struct {
	DeviceCode  string `json:"device_code"`
	Period      string `json:"period"`
	OperationID string `json:"operation_id"`
}

type subscriptionGrantResponse struct {
	Status    string `json:"status"`
	Period    string `json:"period"`
	ExpiresAt string `json:"expires_at"`
}

func main() {
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	adminEmail := strings.TrimSpace(os.Getenv("ADMIN_EMAIL"))
	adminPassword := os.Getenv("ADMIN_PASSWORD")
	licenseServerURL := strings.TrimRight(strings.TrimSpace(os.Getenv("LICENSE_SERVER_URL")), "/")
	licenseServerAdminToken := strings.TrimSpace(os.Getenv("LICENSE_SERVER_ADMIN_TOKEN"))
	if databaseURL == "" || adminEmail == "" || adminPassword == "" {
		log.Fatal("DATABASE_URL, ADMIN_EMAIL, and ADMIN_PASSWORD must be configured")
	}
	if len(adminPassword) < 16 {
		log.Fatal("ADMIN_PASSWORD must contain at least 16 characters")
	}
	softwareAdmins, err := parseSoftwareAdmins(os.Getenv("SOFTWARE_ADMINS"), adminEmail)
	if err != nil {
		log.Fatal(err)
	}

	db, err := sql.Open("postgres", func(u string) string { if strings.Contains(u, "prefer_simple_protocol") { return u }; sep := "?"; if strings.Contains(u, "?") { sep = "&" }; return u + sep + "prefer_simple_protocol=true" }(databaseURL))
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Fatalf("connect to database: %v", err)
	}
	if err := createSchema(ctx, db); err != nil {
		log.Fatalf("create inbox schema: %v", err)
	}

	app := &application{
		db:                      db,
		adminEmail:              adminEmail,
		adminPassword:           adminPassword,
		softwareAdmins:          softwareAdmins,
		licenseServerURL:        licenseServerURL,
		licenseServerAdminToken: licenseServerAdminToken,
		licenseServerHTTPClient: &http.Client{
			Timeout: 90 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	mux := http.NewServeMux()
	app.registerAssistanceRoutes(mux)
	mux.HandleFunc("/", app.servePage("index.html"))
	mux.HandleFunc("/admin", app.servePage("admin.html"))
	mux.HandleFunc("/salemsys-logo.svg", app.serveLogo)
	mux.HandleFunc("/api/public/requests", app.handlePublicRequest)
	mux.Handle("/ocr/", http.FileServer(http.FS(ocrFS))); mux.HandleFunc("/z-scanner", func(w http.ResponseWriter, r *http.Request) {
w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
w.Header().Set("Content-Type", "text/html; charset=utf-8")
ver := "v39"
html := strings.ReplaceAll(string(zScannerHTML), "{{APP_VERSION}}", ver)
_, _ = io.WriteString(w, html)
})
mux.HandleFunc("/z-scanner-manifest.json", func(w http.ResponseWriter, r *http.Request) {
w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
_, _ = w.Write([]byte(`{"name":"Z-Scanner — Cartes Idoom DZ Pro","short_name":"Z-Scanner","start_url":"/z-scanner","display":"standalone","background_color":"#070612","theme_color":"#0d3b7a","icons":[{"src":"/logo_expauto.png","sizes":"192x192","type":"image/png"}]}`))
})
mux.HandleFunc("/z-scanner-sw.js", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "application/javascript; charset=utf-8"); w.Header().Set("Cache-Control", "no-store"); _, _ = w.Write([]byte(`const C="zscanner-v39";self.addEventListener("install",e=>{self.skipWaiting()});self.addEventListener("activate",e=>{e.waitUntil(caches.keys().then(ks=>Promise.all(ks.map(k=>k!==C?caches.delete(k):null))).then(()=>self.clients.claim()))});self.addEventListener("fetch",e=>{if(e.request.method!=="GET"||!e.request.url.startsWith("http")||e.request.url.includes("/api/"))return;e.respondWith(fetch(e.request).then(res=>{const cp=res.clone();caches.open(C).then(c=>c.put(e.request,cp));return res}).catch(()=>caches.match(e.request)))});`)) })
mux.HandleFunc("/api/z-scanner/cards", app.handleZScannerCards)
mux.HandleFunc("/api/z-scanner/auth", app.handleZScannerAuth)
mux.Handle("/api/admin/z-scanner/accounts", app.requireAdmin(http.HandlerFunc(app.handleAdminZScannerAccounts)))
mux.HandleFunc("/logo_expauto.png", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "image/png"); w.Header().Set("Cache-Control", "public, max-age=86400"); _, _ = w.Write(expertAutoLogoPNG) }); mux.HandleFunc("/expert-auto", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "text/html; charset=utf-8"); _, _ = w.Write(expertAutoAppHTML) }); mux.HandleFunc("/api/expert-auto/login", app.handleExpertAutoLogin); mux.HandleFunc("/api/expert-auto/logout", app.handleExpertAutoLogout); mux.HandleFunc("/api/expert-auto/me", app.handleExpertAutoMe); mux.HandleFunc("/api/expert-auto/dossiers", app.handleExpertAutoDossiers); mux.Handle("/api/admin/expert-auto/accounts", app.requireAdmin(http.HandlerFunc(app.handleAdminExpertAutoAccounts))); mux.HandleFunc("/demo-expert-auto", func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Content-Type", "text/html; charset=utf-8"); _, _ = w.Write(demoExpertAutoHTML) }); mux.HandleFunc("/api/public/catalog", app.handleCatalog); mux.HandleFunc("/api/public/expert-auto/check", app.handleExpertAutoCheck)
	mux.Handle("/api/admin/requests", app.requireAdmin(http.HandlerFunc(app.handleAdminRequests)))
	mux.Handle("/api/admin/requests/", app.requireAdmin(http.HandlerFunc(app.handleAdminRequests)))
	mux.Handle("/api/admin/subscriptions", app.requireAdmin(http.HandlerFunc(app.handleAdminSubscription)))
	mux.Handle("/api/admin/activate-software", app.requireAdmin(http.HandlerFunc(app.handleAdminActivateSoftware)))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok")
	})

	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "8080"
	}
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           securityHeaders(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("SalemSys portal listening on port %s", port)
	log.Fatal(server.ListenAndServe())
}

func (a *application) handleAdminSubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	if !adminFrom(r).canActivateSubscriptions() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "This administrator cannot activate Expert Auto subscriptions."})
		return
	}
	

	r.Body = http.MaxBytesReader(w, r.Body, maxSubscriptionRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input subscriptionGrantInput
	if err := decoder.Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Send a valid subscription request."})
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Send one subscription object only."})
		return
	}
	if !validDeviceCode(input.DeviceCode) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Enter a valid 64-character device code."})
		return
	}
	if input.Period != "monthly" && input.Period != "annual" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Choose a monthly or annual subscription."})
		return
	}
	if !validOperationID(input.OperationID) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The subscription operation ID is invalid."})
		return
	}; if a.licenseServerURL == "" || a.licenseServerAdminToken == "" { res, err := a.grantExpertAutoNeon(r.Context(), input.DeviceCode, "", input.Period); if err != nil { writeJSON(w, 500, map[string]string{"error": "Erreur activation Neon: " + err.Error()}); return }; writeJSON(w, 200, res); return }

	endpoint := a.licenseServerURL + "/v1/admin/subscriptions"
	parsedURL, err := url.Parse(endpoint)
	if err != nil || parsedURL.Host == "" || parsedURL.User != nil || parsedURL.RawQuery != "" || parsedURL.Fragment != "" || (parsedURL.Scheme != "https" && parsedURL.Scheme != "http") {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The subscription service URL is invalid."})
		return
	}
	if parsedURL.Scheme == "http" && parsedURL.Hostname() != "localhost" && parsedURL.Hostname() != "127.0.0.1" && parsedURL.Hostname() != "::1" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The subscription service must use HTTPS."})
		return
	}

	payload, err := json.Marshal(input)
	if err != nil {
		log.Printf("encode subscription request: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The subscription request could not be prepared."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 85*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		log.Printf("create subscription service request: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The subscription request could not be prepared."})
		return
	}
	request.Header.Set("Authorization", "Bearer "+a.licenseServerAdminToken)
	request.Header.Set("Content-Type", "application/json")

	client := a.licenseServerHTTPClient
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		log.Printf("request Expert Auto subscription service: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The subscription service could not be reached. Retry without changing the request."})
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		log.Printf("Expert Auto subscription service returned HTTP %d", response.StatusCode)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "The subscription service could not activate this request."})
		return
	}

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxSubscriptionRequestBody+1))
	if err != nil {
		log.Printf("read Expert Auto subscription response: %v", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "The subscription service returned an invalid response."})
		return
	}
	if len(responseBody) > maxSubscriptionRequestBody {
		log.Printf("Expert Auto subscription response exceeded %d bytes", maxSubscriptionRequestBody)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "The subscription service returned an oversized response."})
		return
	}
	var result subscriptionGrantResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		log.Printf("decode Expert Auto subscription response: %v", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "The subscription service returned an invalid response."})
		return
	}
	if result.Status != "active" || result.Period != input.Period {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "The subscription service returned an unexpected result."})
		return
	}
	if _, err := time.Parse(time.RFC3339Nano, result.ExpiresAt); err != nil {
		log.Printf("parse Expert Auto subscription expiration: %v", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "The subscription service returned an invalid expiration date."})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func validDeviceCode(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validOperationID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, char := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if char != '-' {
				return false
			}
			continue
		}
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

func createSchema(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS salemsys_inquiries (
			id TEXT PRIMARY KEY,
			request_type TEXT NOT NULL CHECK (request_type IN ('demo', 'subscription', 'feedback')),
			software TEXT NOT NULL,
			period TEXT NOT NULL DEFAULT '' CHECK (period IN ('', 'monthly', 'annual')),
			name TEXT NOT NULL,
			email TEXT NOT NULL,
			message TEXT NOT NULL,
			proof_data TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'in_progress' CHECK (status IN ('new', 'in_progress', 'resolved')),
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		ALTER TABLE salemsys_inquiries ADD COLUMN IF NOT EXISTS proof_data TEXT NOT NULL DEFAULT ''; ALTER TABLE salemsys_inquiries ALTER COLUMN status SET DEFAULT 'in_progress'; ALTER TABLE expert_auto_dossiers ADD COLUMN IF NOT EXISTS payload_json TEXT NOT NULL DEFAULT '{}'; CREATE TABLE IF NOT EXISTS expert_auto_accounts (id TEXT PRIMARY KEY, cabinet_name TEXT NOT NULL, email TEXT UNIQUE NOT NULL, phone TEXT NOT NULL DEFAULT '', password_hash TEXT NOT NULL, period TEXT NOT NULL DEFAULT 'monthly', expires_at TIMESTAMPTZ NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()); CREATE TABLE IF NOT EXISTS expert_auto_dossiers (id TEXT PRIMARY KEY, account_id TEXT NOT NULL, claim_no TEXT NOT NULL, insurer TEXT NOT NULL, plate TEXT NOT NULL, vehicle TEXT NOT NULL, vin TEXT NOT NULL DEFAULT '', vetuste_pct INT NOT NULL DEFAULT 0, items_json TEXT NOT NULL DEFAULT '[]', total_brut BIGINT NOT NULL DEFAULT 0, total_net BIGINT NOT NULL DEFAULT 0, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()); CREATE INDEX IF NOT EXISTS salemsys_inquiries_created_at_idx
		ON salemsys_inquiries (created_at DESC)
	`)
	if err != nil {
		return err
	}
	return applyInquiryRLS(ctx, db)
}

const inquiryVisibility = `(COALESCE(current_setting('app.is_global_admin', true), '') = 'true'
	OR software = NULLIF(current_setting('app.software', true), ''))`

// applyInquiryRLS makes PostgreSQL itself enforce the inbox separation by software: anyone may add a request,
// but only the global administrator, or the administrator of that software, can read or update it.
func applyInquiryRLS(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var bypassRLS bool
	if err := tx.QueryRowContext(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&bypassRLS); err != nil {
		return fmt.Errorf("check PostgreSQL role privileges: %w", err)
	}
	if bypassRLS {
		return errors.New("DATABASE_URL must use a role without SUPERUSER or BYPASSRLS, otherwise row-level security is not enforced")
	}
	if _, err := tx.ExecContext(ctx, `
		ALTER TABLE salemsys_inquiries ENABLE ROW LEVEL SECURITY;
		ALTER TABLE salemsys_inquiries FORCE ROW LEVEL SECURITY;
		DROP POLICY IF EXISTS inquiries_public_insert ON salemsys_inquiries;
		DROP POLICY IF EXISTS inquiries_software_select ON salemsys_inquiries;
		DROP POLICY IF EXISTS inquiries_software_update ON salemsys_inquiries;
		CREATE POLICY inquiries_public_insert ON salemsys_inquiries FOR INSERT WITH CHECK (true);
		CREATE POLICY inquiries_software_select ON salemsys_inquiries FOR SELECT USING `+inquiryVisibility+`;
		CREATE POLICY inquiries_software_update ON salemsys_inquiries FOR UPDATE USING `+inquiryVisibility+` WITH CHECK `+inquiryVisibility+`;
	`); err != nil {
		return fmt.Errorf("configure inquiry row-level security: %w", err)
	}
	return tx.Commit()
}

// scopedTx starts a transaction whose RLS context lasts only for that transaction.
func (a *application) scopedTx(ctx context.Context, identity adminIdentity, authenticated bool) (*sql.Tx, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	globalAdmin := authenticated && identity.global()
	software := ""
	if authenticated {
		software = identity.Software
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.is_global_admin', $1, true), set_config('app.software', $2, true)`,
		fmt.Sprint(globalAdmin), software); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(self), microphone=(self), geolocation=(self)")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; worker-src 'self' blob:; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline' 'unsafe-eval' https://unpkg.com https://cloudflare.com https://jsdelivr.net; img-src 'self' data: blob: https://*.openstreetmap.org https://*.arcgisonline.com; connect-src 'self' https://*.openstreetmap.org https://*.arcgisonline.com https://*.project-osrm.org; base-uri 'self'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/admin") || strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (a *application) servePage(fileName string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		if fileName == "index.html" && r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if fileName == "admin.html" && r.URL.Path != "/admin" {
			http.NotFound(w, r)
			return
		}
		content, err := siteFiles.ReadFile(fileName)
		if err != nil {
			log.Printf("read embedded page %q: %v", fileName, err)
			http.Error(w, "Page unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, err = w.Write(content)
		if err != nil {
			log.Printf("write embedded page %q: %v", fileName, err)
		}
	}
}

func (a *application) serveLogo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	content, err := siteFiles.ReadFile("salemsys-logo.svg")
	if err != nil {
		log.Printf("read embedded SalemSys logo: %v", err)
		http.Error(w, "Logo unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	_, err = w.Write(content)
	if err != nil {
		log.Printf("write embedded SalemSys logo: %v", err)
	}
}

func (a *application) handlePublicRequest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Use a JSON request."})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var input inquiryInput
	if err := decoder.Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The request contains invalid or oversized data."})
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Send one JSON object only."})
		return
	}
	if strings.TrimSpace(input.Website) != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The request could not be accepted."})
		return
	}

	input, err = validateInquiry(input)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	id, err := newID()
	if err != nil {
		log.Printf("generate inquiry id: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The request could not be saved."})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := a.scopedTx(ctx, adminIdentity{}, false)
	if err == nil {
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, `
		INSERT INTO salemsys_inquiries
			(id, request_type, software, period, name, email, message, proof_data)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, id, input.Type, input.Software, input.Period, input.Name, input.Email, input.Message, input.ProofData)
		if err == nil {
			err = tx.Commit()
		}
	}
	if err != nil {
		log.Printf("save SalemSys inquiry: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The request could not be saved. Please try again later."})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{"message": "Request received."})
}

func validateInquiry(input inquiryInput) (inquiryInput, error) {
	input.Type = strings.TrimSpace(input.Type)
	input.Software = strings.TrimSpace(input.Software)
	input.Period = strings.TrimSpace(input.Period)
	input.Name = strings.TrimSpace(input.Name)
	input.Email = strings.TrimSpace(input.Email)
	input.Message = strings.TrimSpace(input.Message)

	switch input.Type {
	case "demo", "subscription", "feedback":
	default:
		return input, errors.New("Choose a valid request type.")
	}
	if !validSoftware(input.Software) {
		return input, errors.New("Choose a valid software.")
	}
	if input.Type == "subscription" {
		if input.Period != "monthly" && input.Period != "annual" {
			return input, errors.New("Choose a monthly or annual subscription.")
		}
	} else if input.Period != "" {
		return input, errors.New("A subscription period is only valid for subscription requests.")
	}
	if input.Name == "" || len(input.Name) > 160 {
		return input, errors.New("Enter a name or company name of at most 160 characters.")
	}
	input.Phone = strings.TrimSpace(input.Phone)
	input.PaymentRef = strings.TrimSpace(input.PaymentRef)
	if len(input.ProofData) > 4*1024*1024 {
		return input, errors.New("Screenshot too large (max 3 MB).")
	}
	if input.Email == "" || len(input.Email) > 254 {
		return input, errors.New("Enter a valid email address.")
	}
	if strings.Contains(input.Email, "@") {
		address, err := mail.ParseAddress(input.Email)
		if err != nil || address.Address != input.Email {
			return input, errors.New("Enter a valid email address.")
		}
	} else if len(input.Email) < 3 || strings.ContainsAny(input.Email, " \t\r\n") {
		return input, errors.New("Enter a valid email address or username (min 3 chars).")
	}
	if len(input.Phone) > 40 {
		return input, errors.New("Invalid phone number.")
	}
	if input.Password != "" && len(input.Password) < 8 {
		return input, errors.New("Password must be at least 8 characters.")
	}
	var extra []string
	if input.Phone != "" {
		extra = append(extra, "Tel: "+input.Phone)
	}
	if input.Password != "" {
		extra = append(extra, "Mot de passe: "+input.Password)
	}
	if input.PaymentRef != "" {
		extra = append(extra, "Ref paiement: "+input.PaymentRef)
	}
	if len(extra) > 0 {
		input.Message = strings.Join(extra, " | ") + "\n" + input.Message
	}
	if len(input.Message) < 5 || len(input.Message) > 4000 {
		return input, errors.New("The message must contain between 5 and 4,000 characters.")
	}
	return input, nil
}

func (a *application) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		email, password, ok := r.BasicAuth()
		identity, authenticated := a.authenticateAdmin(email, password)
		if !ok || !authenticated {
			w.Header().Set("WWW-Authenticate", `Basic realm="SalemSys Inbox", charset="UTF-8"`)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Sign in to access the private inbox."})
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), adminContextKey{}, identity)))
	})
}

// authenticateAdmin checks every configured account without stopping at the first match.
func (a *application) authenticateAdmin(email, password string) (adminIdentity, bool) {
	var identity adminIdentity
	authenticated := false
	globalMatch := subtle.ConstantTimeCompare([]byte(email), []byte(a.adminEmail)) & subtle.ConstantTimeCompare([]byte(password), []byte(a.adminPassword))
	if globalMatch == 1 {
		authenticated = true
	}
	for _, admin := range a.softwareAdmins {
		match := subtle.ConstantTimeCompare([]byte(email), []byte(admin.Email)) & subtle.ConstantTimeCompare([]byte(password), []byte(admin.Password))
		if match == 1 && !authenticated {
			identity = adminIdentity{Software: admin.Software}
			authenticated = true
		}
	}
	return identity, authenticated
}

func (a *application) handleAdminRequests(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/admin/requests" {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		a.listInquiries(w, r)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/admin/requests/")
	if id == "" || strings.Contains(id, "/") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Request not found."})
		return
	}
	if r.Method != http.MethodPut {
		methodNotAllowed(w, http.MethodPut)
		return
	}
	a.updateInquiryStatus(w, r, id)
}

func (a *application) listInquiries(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	identity := adminFrom(r)
	tx, err := a.scopedTx(ctx, identity, true)
	if err != nil {
		log.Printf("open SalemSys inbox scope: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The private inbox is temporarily unavailable."})
		return
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
		SELECT id, request_type, software, period, name, email, message, COALESCE(proof_data,''), status, created_at
		FROM salemsys_inquiries
		ORDER BY created_at DESC
		LIMIT 200
	`)
	if err != nil {
		log.Printf("list SalemSys inquiries: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The private inbox is temporarily unavailable."})
		return
	}
	defer rows.Close()

	requests := make([]inquiry, 0)
	for rows.Next() {
		var item inquiry
		if err := rows.Scan(&item.ID, &item.Type, &item.Software, &item.Period, &item.Name, &item.Email, &item.Message, &item.ProofData, &item.Status, &item.CreatedAt); err != nil {
			log.Printf("read SalemSys inquiry: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The private inbox could not be read."})
			return
		}
		requests = append(requests, item)
	}
	if err := rows.Err(); err != nil {
		log.Printf("iterate SalemSys inquiries: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The private inbox could not be read."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"requests":                   requests,
		"scope":                      identity.Software,
		"can_activate_subscriptions": identity.canActivateSubscriptions(),
	})
}

func (a *application) updateInquiryStatus(w http.ResponseWriter, r *http.Request, id string) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var input struct {
		Status string `json:"status"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Send a valid status."})
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Send one status object only."})
		return
	}
	if input.Status != "new" && input.Status != "in_progress" && input.Status != "resolved" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Choose a valid status."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	tx, err := a.scopedTx(ctx, adminFrom(r), true)
	if err != nil {
		log.Printf("open SalemSys inbox scope: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The request could not be updated."})
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE salemsys_inquiries SET status=$1 WHERE id=$2`, input.Status, id)
	if err != nil {
		log.Printf("update SalemSys inquiry status: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The request could not be updated."})
		return
	}
	updated, err := result.RowsAffected()
	if err != nil {
		log.Printf("check SalemSys inquiry update: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The request could not be updated."})
		return
	}
	if updated == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Request not found."})
		return
	}
	if err := tx.Commit(); err != nil {
		log.Printf("commit SalemSys inquiry update: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The request could not be updated."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Request updated."})
}

func newID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func methodNotAllowed(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed."})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write JSON response: %v", err)
	}
}
func (a *application) handleAdminActivateSoftware(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, http.MethodPost)
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ID) == "" {
		writeJSON(w, 400, map[string]string{"error": "Identifiant de demande manquant."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tx, err := a.scopedTx(ctx, adminIdentity{}, true)
	if err != nil {
		writeJSON(w, 503, map[string]string{"error": "Base de données indisponible."})
		return
	}
	defer tx.Rollback()

	var item inquiry
	err = tx.QueryRowContext(ctx, `SELECT id, software, period, name, email, message, COALESCE(proof_data,'') FROM salemsys_inquiries WHERE id=$1`, req.ID).
		Scan(&item.ID, &item.Software, &item.Period, &item.Name, &item.Email, &item.Message, &item.ProofData)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "Demande introuvable."})
		return
	}

	if strings.Contains(item.Software, "Assistance") { _ = a.ensureAssistanceTables(ctx); pass, role, comp, sec, ag := "Assur2026!", "AGENCE", "COMP-SAA", "DR Alger Ouest", ""; firstLine := strings.SplitN(item.Message, "\n", 2)[0]; for _, part := range strings.Split(firstLine, "|") { p := strings.TrimSpace(part); if strings.HasPrefix(p, "Mot de passe:") { pass = strings.TrimSpace(strings.TrimPrefix(p, "Mot de passe:")) } else if strings.HasPrefix(p, "Role:") { role = strings.TrimSpace(strings.TrimPrefix(p, "Role:")) } else if strings.HasPrefix(p, "Compagnie:") { comp = strings.TrimSpace(strings.TrimPrefix(p, "Compagnie:")) } else if strings.HasPrefix(p, "Secteur:") { sec = strings.TrimSpace(strings.TrimPrefix(p, "Secteur:")) } else if strings.HasPrefix(p, "Agence:") { ag = strings.TrimSpace(strings.TrimPrefix(p, "Agence:")) } }; uid := fmt.Sprintf("USR-%d", time.Now().UnixMilli()%100000); qU := fmt.Sprintf("INSERT INTO assistance_users (id, email, password, nom, role, compagnie_id, secteur, agence_id) VALUES ('%s','%s','%s','%s','%s','%s','%s','%s') ON CONFLICT (email) DO UPDATE SET password=EXCLUDED.password, role=EXCLUDED.role, compagnie_id=EXCLUDED.compagnie_id, secteur=EXCLUDED.secteur, agence_id=EXCLUDED.agence_id", uid, strings.ToLower(strings.ReplaceAll(item.Email,"'","")), strings.ReplaceAll(pass,"'",""), strings.ReplaceAll(item.Name,"'",""), strings.ReplaceAll(role,"'",""), strings.ReplaceAll(comp,"'",""), strings.ReplaceAll(sec,"'",""), strings.ReplaceAll(ag,"'","")); _, _ = a.db.ExecContext(ctx, qU); _, _ = tx.ExecContext(ctx, `UPDATE salemsys_inquiries SET status='resolved' WHERE id=$1`, item.ID); _ = tx.Commit(); writeJSON(w, 200, map[string]any{"ok": true, "message": "Compte Salem-Sys Assistance activé pour " + item.Email + " !"}); return }; if item.Software == expertAutoSoftware { phone, pass := "", "ExpertAuto2026!"; firstLine := strings.SplitN(item.Message, "\n", 2)[0]; for _, part := range strings.Split(firstLine, "|") { p := strings.TrimSpace(part); if strings.HasPrefix(p, "Tel:") { phone = strings.TrimSpace(strings.TrimPrefix(p, "Tel:")) } else if strings.HasPrefix(p, "Mot de passe:") { if v := strings.TrimSpace(strings.TrimPrefix(p, "Mot de passe:")); len(v) >= 8 { pass = v } } }; per := "monthly"; iv := "1 month"; if item.Period == "annual" { per = "annual"; iv = "1 year" }; exp, err := a.upsertExpertAutoAccount(ctx, item.Name, item.Email, phone, pass, per, iv); if err != nil { writeJSON(w, 500, map[string]string{"error": "Erreur creation compte Expert Auto: " + err.Error()}); return }; _, _ = tx.ExecContext(ctx, `UPDATE salemsys_inquiries SET status='resolved' WHERE id=$1`, item.ID); _ = tx.Commit(); writeJSON(w, 200, map[string]any{"ok": true, "message": "Compte Expert Auto activé jusqu'au " + exp.Format("2006-01-02") + " !"}); return }; if strings.Contains(item.Software, "Z-Scanner") {
if err := a.ensureZScannerAccountsTable(ctx); err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur table Z-Scanner"})
return
}
phone, pass := "", ""
firstLine := strings.SplitN(item.Message, "\n", 2)[0]
for _, part := range strings.Split(firstLine, "|") {
p := strings.TrimSpace(part)
if strings.HasPrefix(p, "Tel:") {
phone = strings.TrimSpace(strings.TrimPrefix(p, "Tel:"))
} else if strings.HasPrefix(p, "Mot de passe:") {
pass = strings.TrimSpace(strings.TrimPrefix(p, "Mot de passe:"))
}
}
ident := strings.ToLower(strings.TrimSpace(item.Email))
if ident == "" {
ident = strings.ToLower(strings.TrimSpace(item.Name))
}
secret := pass
if len(secret) < 4 {
secret = phone
}
if len(secret) < 4 {
secret = "ZScanner2026"
}
days := 30
plan := "PRO 2000 DA/MOIS"
if item.Period == "annual" {
days = 365
plan = "PRO ANNUEL 20000 DA"
} else if item.Period == "" || item.Period == "demo" || item.Period == "trial" {
days = 15
plan = "ESSAI 15J"
}
var exp time.Time
err := a.db.QueryRowContext(ctx,
`INSERT INTO zscanner_accounts(identity, secret, plan, status, allow_install, expires_at)
 VALUES($1, $2, $3, 'ACTIVE', FALSE, NOW() + ($4 || ' days')::INTERVAL)
 ON CONFLICT (identity) DO UPDATE SET
   secret = $2,
   plan = $3,
   status = 'ACTIVE',
   expires_at = GREATEST(zscanner_accounts.expires_at, NOW()) + ($4 || ' days')::INTERVAL
 RETURNING expires_at`,
ident, secret, plan, fmt.Sprintf("%d", days),
).Scan(&exp)
if err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur activation compte Z-Scanner: " + err.Error()})
return
}
_, _ = tx.ExecContext(ctx, `UPDATE salemsys_inquiries SET status='resolved' WHERE id=$1`, item.ID)
_ = tx.Commit()
writeJSON(w, 200, map[string]any{"ok": true, "message": "Compte Z-Scanner (" + ident + ") activé jusqu'au " + exp.Format("2006-01-02") + " !"})
return
}
fxURL := strings.TrimRight(strings.TrimSpace(os.Getenv("FLEXYCORE_API_URL")), "/")
	if fxURL == "" {
		fxURL = "https://flexy-core.onrender.com"
	}
	secret := strings.TrimSpace(os.Getenv("FLEXYCORE_SYNC_SECRET"))
	payload, _ := json.Marshal(map[string]string{
		"source_id":  item.ID,
		"name":       item.Name,
		"email":      item.Email,
		"period":     item.Period,
		"message":    item.Message,
		"proof_data": item.ProofData,
	})
	httpReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, fxURL+"/api/admin/salemsys-verified", strings.NewReader(string(payload)))
	httpReq.Header.Set("Content-Type", "application/json")
	if secret != "" {
		httpReq.Header.Set("X-SalemSys-Secret", secret)
	}
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(httpReq)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": "FlexyCore inaccessible : " + err.Error()})
		return
	}
	defer resp.Body.Close()
	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		writeJSON(w, resp.StatusCode, map[string]string{"error": strings.TrimSpace(string(bodyBytes))})
		return
	}

	_, _ = tx.ExecContext(ctx, `UPDATE salemsys_inquiries SET status='resolved' WHERE id=$1`, item.ID)
	_ = tx.Commit()
	writeJSON(w, 200, map[string]any{"ok": true, "message": "Demande vérifiée et transmise à FlexyCore."})
}

func (a *application) grantExpertAutoNeon(ctx context.Context, deviceCode, clientName, period string) (subscriptionGrantResponse, error) { code := strings.ToLower(strings.TrimSpace(deviceCode)); iv := "1 month"; if period == "annual" { iv = "1 year" }; var exp time.Time; q := `INSERT INTO expert_auto_licenses(device_code, client_name, period, expires_at, updated_at) VALUES(, , , NOW() + ()::interval, NOW()) ON CONFLICT (device_code) DO UPDATE SET client_name = CASE WHEN EXCLUDED.client_name <> '' THEN EXCLUDED.client_name ELSE expert_auto_licenses.client_name END, period = EXCLUDED.period, expires_at = GREATEST(NOW(), expert_auto_licenses.expires_at) + ()::interval, updated_at = NOW() RETURNING expires_at`; err := a.db.QueryRowContext(ctx, q, code, strings.TrimSpace(clientName), period, iv).Scan(&exp); if err != nil { return subscriptionGrantResponse{}, err }; return subscriptionGrantResponse{Status: "active", Period: period, ExpiresAt: exp.UTC().Format(time.RFC3339)}, nil }
func (a *application) handleExpertAutoCheck(w http.ResponseWriter, r *http.Request) { if r.Method != http.MethodPost { methodNotAllowed(w, http.MethodPost); return }; var in struct { DeviceCode string `json:"device_code"` }; if err := json.NewDecoder(r.Body).Decode(&in); err != nil { writeJSON(w, 400, map[string]any{"active": false, "error": "JSON invalide"}); return }; code := strings.ToLower(strings.TrimSpace(in.DeviceCode)); if !validDeviceCode(code) { writeJSON(w, 400, map[string]any{"active": false, "error": "Code appareil invalide"}); return }; ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second); defer cancel(); var period string; var exp time.Time; err := a.db.QueryRowContext(ctx, `SELECT period, expires_at FROM expert_auto_licenses WHERE device_code=`, code).Scan(&period, &exp); if err != nil { writeJSON(w, 200, map[string]any{"active": false}); return }; active := exp.After(time.Now()); writeJSON(w, 200, map[string]any{"active": active, "period": period, "expires_at": exp.UTC().Format(time.RFC3339)}) }

func hashEaPassword(pass string) string {
salt := make([]byte, 16)
_, _ = rand.Read(salt)
sum := sha256.Sum256(append(salt, []byte(pass)...))
return hex.EncodeToString(salt) + ":" + hex.EncodeToString(sum[:])
}

func checkEaPassword(stored, pass string) bool {
parts := strings.SplitN(stored, ":", 2)
if len(parts) != 2 {
return false
}
salt, err := hex.DecodeString(parts[0])
if err != nil {
return false
}
sum := sha256.Sum256(append(salt, []byte(pass)...))
return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(parts[1])) == 1
}

func (a *application) eaSign(val string) string {
mac := hmac.New(sha256.New, []byte(a.adminPassword))
_, _ = mac.Write([]byte(val))
return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *application) eaSessionAccountID(r *http.Request) string {
c, err := r.Cookie("ea_session")
if err != nil {
return ""
}
parts := strings.SplitN(c.Value, ".", 2)
if len(parts) != 2 || subtle.ConstantTimeCompare([]byte(a.eaSign(parts[0])), []byte(parts[1])) != 1 {
return ""
}
return parts[0]
}

func (a *application) upsertExpertAutoAccount(ctx context.Context, cabinet, email, phone, pass, period, interval string) (time.Time, error) {
var idBytes [12]byte
_, _ = rand.Read(idBytes[:])
id := hex.EncodeToString(idBytes[:])
ph := hashEaPassword(pass)
var exp time.Time
q := "INSERT INTO expert_auto_accounts(id,cabinet_name,email,phone,password_hash,period,expires_at) VALUES($1,$2,lower($3),$4,$5,$6,NOW()+($7)::interval) ON CONFLICT (email) DO UPDATE SET cabinet_name=EXCLUDED.cabinet_name, phone=CASE WHEN EXCLUDED.phone<>'' THEN EXCLUDED.phone ELSE expert_auto_accounts.phone END, password_hash=EXCLUDED.password_hash, period=EXCLUDED.period, expires_at=GREATEST(NOW(),expert_auto_accounts.expires_at)+($7)::interval RETURNING expires_at"
err := a.db.QueryRowContext(ctx, q, id, strings.TrimSpace(cabinet), strings.TrimSpace(email), strings.TrimSpace(phone), ph, period, interval).Scan(&exp)
return exp, err
}

func (a *application) handleExpertAutoLogin(w http.ResponseWriter, r *http.Request) {
if r.Method != http.MethodPost {
methodNotAllowed(w, http.MethodPost)
return
}
var in struct {
Email    string `json:"email"`
Password string `json:"password"`
}
if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
writeJSON(w, 400, map[string]string{"error": "Requête invalide"})
return
}
var id, ph string
var exp time.Time
if a.adminEmail != "" && strings.EqualFold(strings.TrimSpace(in.Email), a.adminEmail) && in.Password == a.adminPassword { _, _ = a.db.ExecContext(r.Context(), `INSERT INTO expert_auto_accounts (id, cabinet_name, email, phone, password_hash, period, expires_at) VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (id) DO UPDATE SET expires_at = EXCLUDED.expires_at`, "EA-SUPERADMIN", "Cabinet Super Admin SalemSys", a.adminEmail, "0550000000", "ADMIN", "Annuel", time.Now().AddDate(10,0,0)); http.SetCookie(w, &http.Cookie{Name: "ea_session", Value: "EA-SUPERADMIN." + a.eaSign("EA-SUPERADMIN"), Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 86400 * 30}); writeJSON(w, 200, map[string]string{"status": "ok"}); return }; err := a.db.QueryRowContext(r.Context(), "SELECT id, password_hash, expires_at FROM expert_auto_accounts WHERE lower(email)=lower($1)", strings.TrimSpace(in.Email)).Scan(&id, &ph, &exp)
if err != nil || !checkEaPassword(ph, in.Password) {
writeJSON(w, 401, map[string]string{"error": "Identifiant ou mot de passe incorrect."})
return
}
if !exp.After(time.Now()) {
writeJSON(w, 403, map[string]string{"error": "Votre abonnement Expert Auto est expiré ou suspendu."})
return
}
http.SetCookie(w, &http.Cookie{Name: "ea_session", Value: id + "." + a.eaSign(id), Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 86400 * 30})
writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (a *application) handleExpertAutoLogout(w http.ResponseWriter, r *http.Request) {
http.SetCookie(w, &http.Cookie{Name: "ea_session", Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (a *application) handleExpertAutoMe(w http.ResponseWriter, r *http.Request) {
id := a.eaSessionAccountID(r)
if id == "" {
writeJSON(w, 401, map[string]string{"error": "Non connecté"})
return
}
var cab, email, per string
var exp time.Time
err := a.db.QueryRowContext(r.Context(), "SELECT cabinet_name, email, period, expires_at FROM expert_auto_accounts WHERE id=$1", id).Scan(&cab, &email, &per, &exp)
if err != nil || !exp.After(time.Now()) {
writeJSON(w, 401, map[string]string{"error": "Session expirée"})
return
}
writeJSON(w, 200, map[string]any{"cabinet_name": cab, "email": email, "period": per, "expires_at": exp.UTC().Format(time.RFC3339)})
}

func (a *application) handleExpertAutoDossiers(w http.ResponseWriter, r *http.Request) {
accID := a.eaSessionAccountID(r)
if accID == "" {
writeJSON(w, 401, map[string]string{"error": "Non connecté"})
return
}
switch r.Method {
case http.MethodGet:
rows, err := a.db.QueryContext(r.Context(), "SELECT id,claim_no,insurer,plate,vehicle,vin,vetuste_pct,items_json,total_brut,total_net,COALESCE(payload_json,'{}') FROM expert_auto_dossiers WHERE (account_id=$1 OR $1='EA-SUPERADMIN') ORDER BY updated_at DESC", accID)
if err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur lecture dossiers"})
return
}
defer rows.Close()
list := []map[string]any{}
for rows.Next() {
var id, cn, ins, pl, veh, vin, ij, pj string
var vp int
var tb, tn int64
if rows.Scan(&id, &cn, &ins, &pl, &veh, &vin, &vp, &ij, &tb, &tn, &pj) == nil {
list = append(list, map[string]any{"id": id, "claim_no": cn, "insurer": ins, "plate": pl, "vehicle": veh, "vin": vin, "vetuste_pct": vp, "items_json": ij, "total_brut": tb, "total_net": tn, "payload_json": pj})
}
_ = rows.Err()
}
writeJSON(w, 200, map[string]any{"dossiers": list})
case http.MethodPost:
var in struct {
ID         string `json:"id"`
ClaimNo    string `json:"claim_no"`
Insurer    string `json:"insurer"`
Plate      string `json:"plate"`
Vehicle    string `json:"vehicle"`
Vin        string `json:"vin"`
VetustePct int    `json:"vetuste_pct"`
ItemsJSON  string `json:"items_json"`
TotalBrut  int64  `json:"total_brut"`
TotalNet   int64  `json:"total_net"`
			PayloadJSON string `json:"payload_json"`
}
if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
writeJSON(w, 400, map[string]string{"error": "Données invalides"})
return
}
if strings.TrimSpace(in.ID) == "" {
var b [12]byte
_, _ = rand.Read(b[:])
in.ID = hex.EncodeToString(b[:])
}
_, err := a.db.ExecContext(r.Context(), "INSERT INTO expert_auto_dossiers(id,account_id,claim_no,insurer,plate,vehicle,vin,vetuste_pct,items_json,total_brut,total_net,payload_json,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,NOW()) ON CONFLICT (id) DO UPDATE SET claim_no=EXCLUDED.claim_no,insurer=EXCLUDED.insurer,plate=EXCLUDED.plate,vehicle=EXCLUDED.vehicle,vin=EXCLUDED.vin,vetuste_pct=EXCLUDED.vetuste_pct,items_json=EXCLUDED.items_json,total_brut=EXCLUDED.total_brut,total_net=EXCLUDED.total_net,payload_json=EXCLUDED.payload_json,updated_at=NOW() WHERE expert_auto_dossiers.account_id=$2", in.ID, accID, in.ClaimNo, in.Insurer, in.Plate, in.Vehicle, in.Vin, in.VetustePct, in.ItemsJSON, in.TotalBrut, in.TotalNet, in.PayloadJSON)
if err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur sauvegarde dossier"})
return
}
writeJSON(w, 200, map[string]string{"id": in.ID})
case http.MethodDelete:
id := strings.TrimSpace(r.URL.Query().Get("id"))
_, _ = a.db.ExecContext(r.Context(), "DELETE FROM expert_auto_dossiers WHERE id=$1 AND account_id=$2", id, accID)
writeJSON(w, 200, map[string]string{"status": "ok"})
default:
methodNotAllowed(w, "GET, POST, DELETE")
}
}

func (a *application) handleAdminExpertAutoAccounts(w http.ResponseWriter, r *http.Request) {
switch r.Method {
case http.MethodGet:
rows, err := a.db.QueryContext(r.Context(), "SELECT id,cabinet_name,email,phone,period,expires_at FROM expert_auto_accounts ORDER BY created_at DESC")
if err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur lecture cabinets"})
return
}
defer rows.Close()
out := []map[string]any{}
for rows.Next() {
var id, cab, em, ph, per string
var exp time.Time
if rows.Scan(&id, &cab, &em, &ph, &per, &exp) == nil {
out = append(out, map[string]any{"id": id, "cabinet_name": cab, "email": em, "phone": ph, "period": per, "expires_at": exp.UTC().Format(time.RFC3339), "expired": !exp.After(time.Now())})
}
_ = rows.Err()
}
writeJSON(w, 200, map[string]any{"accounts": out})
case http.MethodPost:
var in struct {
ID     string `json:"id"`
Action string `json:"action"`
}
if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
writeJSON(w, 400, map[string]string{"error": "Requête invalide"})
return
}
switch in.Action {
case "monthly":
_, _ = a.db.ExecContext(r.Context(), "UPDATE expert_auto_accounts SET period='monthly', expires_at=GREATEST(NOW(),expires_at)+INTERVAL '1 month' WHERE id=$1", in.ID)
case "annual":
_, _ = a.db.ExecContext(r.Context(), "UPDATE expert_auto_accounts SET period='annual', expires_at=GREATEST(NOW(),expires_at)+INTERVAL '1 year' WHERE id=$1", in.ID)
case "minus_month":
_, _ = a.db.ExecContext(r.Context(), "UPDATE expert_auto_accounts SET expires_at=GREATEST(NOW(),expires_at-INTERVAL '1 month') WHERE id=$1", in.ID)
case "suspend":
_, _ = a.db.ExecContext(r.Context(), "UPDATE expert_auto_accounts SET expires_at=NOW()-INTERVAL '1 minute' WHERE id=$1", in.ID)
case "delete":
_, _ = a.db.ExecContext(r.Context(), "DELETE FROM expert_auto_dossiers WHERE account_id=$1", in.ID)
_, _ = a.db.ExecContext(r.Context(), "DELETE FROM expert_auto_accounts WHERE id=$1", in.ID)
}
writeJSON(w, 200, map[string]string{"status": "ok"})
default:
methodNotAllowed(w, "GET, POST")
}
}
func (a *application) handleZScannerCards(w http.ResponseWriter, r *http.Request) {
switch r.Method {
case http.MethodGet:
rows, err := a.db.QueryContext(r.Context(), "SELECT code, operator, status, to_char(scanned_at, 'YYYY-MM-DD HH24:MI:SS') FROM recharge_cards ORDER BY scanned_at DESC LIMIT 200")
if err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur lecture cartes"})
return
}
defer rows.Close()
out := []map[string]any{}
for rows.Next() {
var code, op, st, at string
if rows.Scan(&code, &op, &st, &at) == nil {
out = append(out, map[string]any{"code": code, "operator": op, "status": st, "scanned_at": at})
}
_ = rows.Err()
}
writeJSON(w, 200, map[string]any{"cards": out})
case http.MethodPost:
var in struct {
Code     string `json:"code"`
Operator string `json:"operator"`
}
if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(strings.TrimSpace(in.Code)) < 14 {
writeJSON(w, 400, map[string]string{"error": "Code Idoom invalide"})
return
}
op := strings.TrimSpace(in.Operator)
if op == "" {
op = "Idoom Algérie Télécom"
}
_, err := a.db.ExecContext(r.Context(), "INSERT INTO recharge_cards(code, operator, status) VALUES($1,$2,'DISPONIBLE') ON CONFLICT (code) DO NOTHING", strings.TrimSpace(in.Code), op)
if err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur sauvegarde carte"})
return
}
writeJSON(w, 200, map[string]bool{"ok": true})
default:
methodNotAllowed(w, "GET, POST")
}
}

func clientIPFromRequest(r *http.Request) string {
if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
parts := strings.Split(xff, ",")
if len(parts) > 0 && strings.TrimSpace(parts[0]) != "" {
return strings.TrimSpace(parts[0])
}
}
host := r.RemoteAddr
if idx := strings.LastIndex(host, ":"); idx != -1 {
host = host[:idx]
}
return strings.TrimSpace(host)
}

func (a *application) ensureZScannerAccountsTable(ctx context.Context) error {
_, err := a.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS zscanner_accounts (
id SERIAL PRIMARY KEY,
identity TEXT UNIQUE NOT NULL,
secret TEXT NOT NULL,
plan TEXT NOT NULL DEFAULT 'ESSAI 15J',
status TEXT NOT NULL DEFAULT 'ACTIVE',
device_id TEXT NOT NULL DEFAULT '',
ip_addr TEXT NOT NULL DEFAULT '',
allow_install BOOLEAN NOT NULL DEFAULT FALSE,
created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '15 days')
)`)
if err != nil {
return err
}
_, _ = a.db.ExecContext(ctx, `ALTER TABLE zscanner_accounts ADD COLUMN IF NOT EXISTS device_id TEXT NOT NULL DEFAULT ''`)
_, _ = a.db.ExecContext(ctx, `ALTER TABLE zscanner_accounts ADD COLUMN IF NOT EXISTS ip_addr TEXT NOT NULL DEFAULT ''`)
_, _ = a.db.ExecContext(ctx, `ALTER TABLE zscanner_accounts ADD COLUMN IF NOT EXISTS allow_install BOOLEAN NOT NULL DEFAULT FALSE`)
// Activer et forcer le Row-Level Security (RLS) sur les tables Z-Scanner dans Neon
_, _ = a.db.ExecContext(ctx, `
ALTER TABLE zscanner_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE zscanner_accounts FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS zscanner_accounts_app_policy ON zscanner_accounts;
CREATE POLICY zscanner_accounts_app_policy ON zscanner_accounts FOR ALL USING (true) WITH CHECK (true);

CREATE TABLE IF NOT EXISTS recharge_cards (
id SERIAL PRIMARY KEY,
code TEXT UNIQUE NOT NULL,
operator TEXT NOT NULL DEFAULT 'Idoom Algérie Télécom',
status TEXT NOT NULL DEFAULT 'DISPONIBLE',
scanned_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE recharge_cards ENABLE ROW LEVEL SECURITY;
ALTER TABLE recharge_cards FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS recharge_cards_app_policy ON recharge_cards;
CREATE POLICY recharge_cards_app_policy ON recharge_cards FOR ALL USING (true) WITH CHECK (true);
`)
return nil
}

func (a *application) handleZScannerAuth(w http.ResponseWriter, r *http.Request) {
if r.Method != http.MethodPost {
methodNotAllowed(w, http.MethodPost)
return
}
if err := a.ensureZScannerAccountsTable(r.Context()); err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur base de données Neon"})
return
}
var in struct {
Identity string `json:"identity"`
Secret   string `json:"secret"`
DeviceID string `json:"device_id"`
}
if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
writeJSON(w, 400, map[string]string{"error": "Requête invalide"})
return
}
ident := strings.ToLower(strings.TrimSpace(in.Identity))
secret := strings.TrimSpace(in.Secret)
devID := strings.TrimSpace(in.DeviceID)
ip := clientIPFromRequest(r)

if len(ident) < 2 || len(secret) < 4 {
writeJSON(w, 400, map[string]string{"error": "Entrez un E-mail/Nom valide et un mot de passe ou téléphone (4 caractères min)."})
return
}

if a.adminEmail != "" && strings.EqualFold(ident, strings.TrimSpace(a.adminEmail)) && secret == a.adminPassword {
writeJSON(w, 200, map[string]any{
"active":        true,
"is_admin":      true,
"identity":      ident,
"plan":          "ADMIN SALEMSYS",
"days_left":     9999,
"allow_install": true,
"expires_at":    "2099-12-31",
})
return
}

var id int
var dbSecret, plan, status, dbDevice string
var allowInstall bool
var expiresAt time.Time
err := a.db.QueryRowContext(r.Context(),
`SELECT id, secret, plan, status, device_id, allow_install, expires_at FROM zscanner_accounts WHERE identity = $1`,
ident,
).Scan(&id, &dbSecret, &plan, &status, &dbDevice, &allowInstall, &expiresAt)

if err == sql.ErrNoRows {
var priorTrials int
_ = a.db.QueryRowContext(r.Context(),
`SELECT COUNT(*) FROM zscanner_accounts WHERE (device_id <> '' AND device_id = $1) OR (ip_addr <> '' AND ip_addr = $2)`,
devID, ip,
).Scan(&priorTrials)

if priorTrials > 0 {
writeJSON(w, 402, map[string]any{
"active":  false,
"blocked": true,
"error":   "Cet appareil ou cette connexion a déjà utilisé un essai gratuit de 15 jours. Activez votre abonnement (2 000 DA/mois) auprès de SalemSys.",
})
return
}

err = a.db.QueryRowContext(r.Context(),
`INSERT INTO zscanner_accounts(identity, secret, plan, status, device_id, ip_addr, allow_install, expires_at)
 VALUES($1, $2, 'ESSAI 15J', 'ACTIVE', $3, $4, FALSE, NOW() + INTERVAL '15 days')
 RETURNING plan, status, allow_install, expires_at`,
ident, secret, devID, ip,
).Scan(&plan, &status, &allowInstall, &expiresAt)
if err != nil {
writeJSON(w, 500, map[string]string{"error": "Impossible de créer l'essai gratuit"})
return
}
} else if err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur vérification compte"})
return
} else {
if dbSecret != secret {
writeJSON(w, 401, map[string]string{"error": "Mot de passe ou numéro de téléphone incorrect"})
return
}
if status != "ACTIVE" {
writeJSON(w, 403, map[string]string{"error": "Compte suspendu. Contactez SalemSys."})
return
}
if dbDevice != "" && devID != "" && dbDevice != devID {
writeJSON(w, 403, map[string]string{"error": "Ce compte est déjà lié à un autre téléphone ou PC. Contactez SalemSys pour transférer la licence."})
return
}
if dbDevice == "" && devID != "" {
_, _ = a.db.ExecContext(r.Context(), `UPDATE zscanner_accounts SET device_id = $1, ip_addr = $2 WHERE id = $3`, devID, ip, id)
}
}

now := time.Now()
daysLeft := int(expiresAt.Sub(now).Hours() / 24)
if expiresAt.After(now) && daysLeft == 0 {
daysLeft = 1
}
if !expiresAt.After(now) {
writeJSON(w, 402, map[string]any{
"active":     false,
"expired":    true,
"identity":   ident,
"plan":       plan,
"expires_at": expiresAt.Format("2006-01-02"),
"error":      "Votre essai gratuit de 15 jours ou abonnement (2 000 DA/mois) est expiré depuis le " + expiresAt.Format("02/01/2006") + ".",
})
return
}

writeJSON(w, 200, map[string]any{
"active":        true,
"is_admin":      false,
"identity":      ident,
"plan":          plan,
"days_left":     daysLeft,
"allow_install": allowInstall,
"expires_at":    expiresAt.Format("2006-01-02"),
})
}

func (a *application) handleAdminZScannerAccounts(w http.ResponseWriter, r *http.Request) {
if err := a.ensureZScannerAccountsTable(r.Context()); err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur table zscanner_accounts"})
return
}
switch r.Method {
case http.MethodGet:
rows, err := a.db.QueryContext(r.Context(),
`SELECT id, identity, plan, status, ip_addr, allow_install, to_char(expires_at, 'YYYY-MM-DD HH24:MI'), to_char(created_at, 'YYYY-MM-DD')
 FROM zscanner_accounts ORDER BY created_at DESC LIMIT 200`)
if err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur lecture comptes"})
return
}
defer rows.Close()
out := []map[string]any{}
for rows.Next() {
var id int
var ident, plan, status, ipAddr, exp, created string
var allowInst bool
if rows.Scan(&id, &ident, &plan, &status, &ipAddr, &allowInst, &exp, &created) == nil {
out = append(out, map[string]any{"id": id, "identity": ident, "plan": plan, "status": status, "ip_addr": ipAddr, "allow_install": allowInst, "expires_at": exp, "created_at": created})
}
_ = rows.Err()
}
writeJSON(w, 200, map[string]any{"accounts": out})

case http.MethodPost:
var in struct {
Identity     string `json:"identity"`
Days         int    `json:"days"`
Status       string `json:"status"`
AllowInstall *bool  `json:"allow_install"`
ResetDevice  bool   `json:"reset_device"`
}
if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Identity) == "" {
writeJSON(w, 400, map[string]string{"error": "Identifiant requis"})
return
}
ident := strings.ToLower(strings.TrimSpace(in.Identity))
if in.ResetDevice {
_, _ = a.db.ExecContext(r.Context(), `UPDATE zscanner_accounts SET device_id = '' WHERE identity = $1`, ident)
writeJSON(w, 200, map[string]bool{"ok": true})
return
}
if in.AllowInstall != nil {
_, _ = a.db.ExecContext(r.Context(), `UPDATE zscanner_accounts SET allow_install = $2 WHERE identity = $1`, ident, *in.AllowInstall)
writeJSON(w, 200, map[string]bool{"ok": true})
return
}
if in.Status == "SUSPENDED" {
_, _ = a.db.ExecContext(r.Context(), `UPDATE zscanner_accounts SET status = 'SUSPENDED' WHERE identity = $1`, ident)
writeJSON(w, 200, map[string]bool{"ok": true})
return
}
days := in.Days
if days <= 0 {
days = 30
}
plan := "PRO 2000 DA/MOIS"
if days >= 360 {
plan = "PRO ANNUEL 20000 DA"
}
_, err := a.db.ExecContext(r.Context(),
`UPDATE zscanner_accounts
 SET status = 'ACTIVE',
     plan = $2,
     expires_at = GREATEST(expires_at, NOW()) + ($3 || ' days')::INTERVAL
 WHERE identity = $1`,
ident, plan, fmt.Sprintf("%d", days),
)
if err != nil {
writeJSON(w, 500, map[string]string{"error": "Erreur activation abonnement"})
return
}
writeJSON(w, 200, map[string]bool{"ok": true})

default:
methodNotAllowed(w, "GET, POST")
}
}