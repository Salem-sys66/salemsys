# SalemSys

SalemSys is the public portal for the SalemSys software suite. The Go web service serves the embedded portal and provides a private inbox for demo requests, subscription enquiries, and customer feedback.

## Local development

Requirements: Go 1.27.3 and a PostgreSQL database, such as Neon.

Set these variables in PowerShell (use a dedicated database or role for SalemSys):

```powershell
$env:DATABASE_URL = "postgres://USER:PASSWORD@HOST/DATABASE?sslmode=require"
$env:ADMIN_EMAIL = "your-admin@example.com"
$env:ADMIN_PASSWORD = "use-a-unique-password-of-at-least-16-characters"
go run .
```

Open `http://localhost:8080` for the portal and `http://localhost:8080/admin` for the private inbox. The service creates the `salemsys_inquiries` table and its index at startup. Set `PORT` only if you need a port other than `8080`.

The admin inbox uses HTTP Basic authentication over HTTPS in production. Credentials are checked by the server and are not saved to browser storage. Keep the database URL and admin credentials in environment variables or the hosting provider's secret manager; never commit them.

To issue Expert Auto subscriptions from `/admin`, also configure
`LICENSE_SERVER_URL` with the base URL of the Expert Auto license service and
`LICENSE_SERVER_ADMIN_TOKEN` with the same private token configured there as
`SUBSCRIPTION_ADMIN_TOKEN`. The token stays on the SalemSys server and is never
sent to the browser. If these variables are missing, the inbox still works but
subscription activation reports that the service is not configured.

## Separating software with PostgreSQL row-level security

Every request is stored with its `software`, and PostgreSQL row-level security (RLS) on
`salemsys_inquiries` enforces who can see it, even if the application code had a bug:

- Anyone can submit a request through the public form; nobody can read it without an authenticated scope.
- The global administrator (`ADMIN_EMAIL` / `ADMIN_PASSWORD`) sees and updates every software.
- Optional per-software administrators only see and update the requests of their own software.
  Configure them with the secret `SOFTWARE_ADMINS`, a JSON array (passwords of at least 16 characters,
  software names exactly as listed in the portal form):

  ```json
  [{"email":"auto@example.com","password":"a-unique-password-123","software":"Expert Automobile Algérie"}]
  ```

  Only the Expert Auto scope (and the global administrator) can activate Expert Auto subscriptions.

The service refuses to start if `DATABASE_URL` uses a role with `SUPERUSER` or `BYPASSRLS`, because RLS would
then not apply. On Neon, roles created in the console have `BYPASSRLS`: create a dedicated role with SQL instead and
use it in `DATABASE_URL`:

```sql
CREATE ROLE salemsys_app LOGIN PASSWORD 'use-a-long-unique-password' NOSUPERUSER NOBYPASSRLS;
GRANT ALL ON SCHEMA public TO salemsys_app;
```

The role creates and owns the `salemsys_inquiries` table at first start. To run the RLS integration test, set
`TEST_DATABASE_URL` to a PostgreSQL URL for such a role; the test is skipped otherwise.

## Deploying on Render

Deploy this repository as a **Go Web Service**, not as a static site:

- Build command: `go build -o salemsys .`
- Start command: `./salemsys`
- Add `DATABASE_URL`, `ADMIN_EMAIL`, and `ADMIN_PASSWORD` as secret environment variables. Render provides `PORT`.
- For Expert Auto activation, also add `LICENSE_SERVER_URL` and the secret
  `LICENSE_SERVER_ADMIN_TOKEN`.
- Use a dedicated PostgreSQL database/role for the inbox. Keep backups enabled and restrict database access.
- Confirm `/healthz` returns `ok`, then test a request and sign in at `/admin` before sharing the portal URL.

For now, keep using the Render URL and Neon database. A custom domain is optional; when you are ready to buy one, add it in Render and configure the DNS records Render provides. Until then, the Render URL remains the public address.

The HTML pages and SalemSys brand logo are embedded in the Go executable during build, so rebuild and redeploy after changing `index.html`, `admin.html`, or `salemsys-logo.svg`. Keep the existing site available until the new service and database have been tested.

## Adding a new software to the portal

All software shown by the portal is declared in [catalog.json](catalog.json). To add one, append an entry and
redeploy; no Go or HTML change is needed. The portal tabs, product cards, request form list, inbox validation and
`SOFTWARE_ADMINS` all read this file, and the row-level security policies use the same `name`.

```json
{
  "id": "my-app",
  "name": "My App (Métier)",
  "option_label": "My App",
  "option_label_ar": "My App",
  "tab_label": "🧩 My App",
  "icon": "🧩",
  "card_title": "My App",
  "card_summary": "One sentence shown on the card.",
  "live": false,
  "badge": "SHORT BADGE",
  "title": "My App — Headline",
  "description": "Paragraph shown under the headline.",
  "features": ["First feature", "Second feature"],
  "specs": [["Plateformes", "Application web"], ["Abonnement", "Mensuel ou annuel, tarif sur demande"]],
  "trial_days": 0,
  "demo": { "type": "request", "text": "Demander une démonstration My App" },
  "subscription_text": "Choisir un abonnement My App"
}
```

- `demo.type` is `link` (open a live demo; requires an `https` `url`), `request` (the visitor asks for a demo), or
  `pending` (disabled button, software not available yet).
- `trial_days` above 0 shows "free trial of N days, then monthly or annual subscription" for that software.
- `id` must be unique lowercase letters, digits and hyphens. `name` is stored with each request and must stay stable
  once customers use it, because it identifies the software in the inbox and in the RLS policies.
- A mistake in the file (duplicate name, unknown field, insecure demo link) stops the service at start-up and is caught
  by `go test`.
- Add a matching entry to `SOFTWARE_ADMINS` if that software needs its own inbox administrator.

## Product access and deployment boundaries

All SalemSys products are subscription-only (monthly or annual); do not offer a
one-time purchase or a public/private Expert Auto executable download. The
Expert Auto portal entry describes a browser version in preparation, not a
currently available web app.

The existing Expert Auto source is still a Windows desktop application built
with PySide6 (with a PySide2 fallback), local SQLite storage, and local photo
folders. Tkinter is not the toolkit used by the inspected source. Neither
Tkinter nor PySide can run as a native browser interface: the web version needs
a browser UI and server-side APIs. Its calculation and report-generation logic
can be assessed for reuse, while data, photo storage, user authentication, and
subscription checks need a deliberate web migration. Do not distribute the
desktop executable as part of the portal.

For the planned web version, offline work is allowed only until the paid
monthly or annual term expires. At expiry, the app must stop working offline
until the subscription is renewed and verified online; there is no offline
grace after expiry. A browser relies on the device clock for this offline
expiry check, so a PWA cannot make clock rollback impossible. Stronger
enforcement requires periodic server checks or a trusted client environment.

RLS protects tenant data rows when PostgreSQL policies and trusted tenant
identity are correctly enforced; it does not isolate application releases.
Deploy each product as an independent service with its own release/configuration
boundary, and apply RLS to that product's tenant data. Updating one service
should not redeploy the others.

## Subscriptions and customer data

The portal collects contact details and request messages for follow-up. It does not collect card numbers or activate recurring card payments. Subscription and payment requests are reviewed manually. The existing Windows desktop build has a PC-bound license flow with up to 7 days of signed offline authorization; this describes the current legacy client, not the planned browser version. Never ask customers to submit payment-card details through this form. Configure appropriate database access, backups, and a retention/deletion process before accepting real customer data.

## Checks

```powershell
go test ./...
go vet ./...
go build ./...
```
