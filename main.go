package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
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

const maxRequestBody = 16 * 1024
const maxSubscriptionRequestBody = 1024

type application struct {
	db                      *sql.DB
	adminEmail              string
	adminPassword           string
	licenseServerURL        string
	licenseServerAdminToken string
	licenseServerHTTPClient *http.Client
}

type inquiry struct {
	ID        string    `json:"id"`
	Type      string    `json:"request_type"`
	Software  string    `json:"software"`
	Period    string    `json:"period"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	Message   string    `json:"message"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

type inquiryInput struct {
	Type     string `json:"request_type"`
	Software string `json:"software"`
	Period   string `json:"period"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Message  string `json:"message"`
	Website  string `json:"website"`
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

	db, err := sql.Open("postgres", databaseURL)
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
	mux.HandleFunc("/", app.servePage("index.html"))
	mux.HandleFunc("/admin", app.servePage("admin.html"))
	mux.HandleFunc("/salemsys-logo.svg", app.serveLogo)
	mux.HandleFunc("/api/public/requests", app.handlePublicRequest)
	mux.Handle("/api/admin/requests", app.requireAdmin(http.HandlerFunc(app.handleAdminRequests)))
	mux.Handle("/api/admin/requests/", app.requireAdmin(http.HandlerFunc(app.handleAdminRequests)))
	mux.Handle("/api/admin/subscriptions", app.requireAdmin(http.HandlerFunc(app.handleAdminSubscription)))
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
	if a.licenseServerURL == "" || a.licenseServerAdminToken == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "The subscription service is not configured."})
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
	}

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
			status TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'in_progress', 'resolved')),
			created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
		)
	`)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		CREATE INDEX IF NOT EXISTS salemsys_inquiries_created_at_idx
		ON salemsys_inquiries (created_at DESC)
	`)
	return err
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; base-uri 'self'; frame-ancestors 'none'")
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
	_, err = a.db.ExecContext(ctx, `
		INSERT INTO salemsys_inquiries
			(id, request_type, software, period, name, email, message)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, id, input.Type, input.Software, input.Period, input.Name, input.Email, input.Message)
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
	switch input.Software {
	case "FlexyCore (Télécoms & Grossistes)", "Expert Automobile Algérie", "Imo-Promotion (Immobilier)", "World-Bus (E-Commerce)":
	default:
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
	if len(input.Email) > 254 {
		return input, errors.New("Enter a valid email address.")
	}
	address, err := mail.ParseAddress(input.Email)
	if err != nil || address.Address != input.Email {
		return input, errors.New("Enter a valid email address.")
	}
	if len(input.Message) < 5 || len(input.Message) > 4000 {
		return input, errors.New("The message must contain between 5 and 4,000 characters.")
	}
	return input, nil
}

func (a *application) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		email, password, ok := r.BasicAuth()
		emailMatch := subtle.ConstantTimeCompare([]byte(email), []byte(a.adminEmail))
		passwordMatch := subtle.ConstantTimeCompare([]byte(password), []byte(a.adminPassword))
		if !ok || emailMatch != 1 || passwordMatch != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="SalemSys Inbox", charset="UTF-8"`)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Sign in to access the private inbox."})
			return
		}
		next.ServeHTTP(w, r)
	})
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
	rows, err := a.db.QueryContext(ctx, `
		SELECT id, request_type, software, period, name, email, message, status, created_at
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
		if err := rows.Scan(&item.ID, &item.Type, &item.Software, &item.Period, &item.Name, &item.Email, &item.Message, &item.Status, &item.CreatedAt); err != nil {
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
	writeJSON(w, http.StatusOK, map[string]any{"requests": requests})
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
	result, err := a.db.ExecContext(ctx, `UPDATE salemsys_inquiries SET status=$1 WHERE id=$2`, input.Status, id)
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
