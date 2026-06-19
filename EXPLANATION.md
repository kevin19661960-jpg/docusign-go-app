# DocuSign Web App — Project Explanation

> Written as an interview-style walkthrough covering architecture, design decisions, and implementation details.

---

## 1. What does this project do?

This is a full-stack web application written in Go that integrates with the **DocuSign eSignature REST API**. It lets a user:

- Log in via their DocuSign account using **OAuth 2.0**
- **Upload a document** (PDF or Word) and send it to a recipient for e-signature
- **List all envelopes** (DocuSign's term for a signing package) associated with their account
- **View the status** of any individual envelope — whether it is pending, completed, or declined

The app targets DocuSign's **sandbox (demo) environment**, which means no real legal documents are signed during development. Switching to production requires changing two base URLs.

---

## 2. Tech Stack

| Layer       | Choice          | Why                                                                 |
|-------------|-----------------|---------------------------------------------------------------------|
| Language    | Go 1.21         | Statically typed, fast, small binary, excellent standard library for HTTP |
| Web server  | `net/http`      | No framework needed — Go's stdlib router is sufficient for this scope |
| Templating  | `html/template` | Built-in, auto-escapes HTML (XSS-safe), no extra dependency        |
| Auth        | OAuth 2.0 Authorization Code | Industry-standard delegated auth; DocuSign mandates it |
| Frontend    | Vanilla HTML/CSS | No JavaScript framework needed; the app is server-rendered         |
| External API| DocuSign eSign REST API v2.1 | Official API for envelope management             |

No third-party Go libraries are used. The `go.mod` only declares `go 1.21` — everything is from the standard library.

---

## 3. Project Structure

```
docusign/
├── main.go                  # Entry point: registers all routes, starts HTTP server
├── go.mod                   # Module definition (no external dependencies)
├── .env.example             # Template for required credentials
├── handlers/
│   ├── auth.go              # OAuth2 flow, session management
│   ├── envelopes.go         # All envelope operations (list, send, status)
│   └── home.go              # Landing page handler
├── templates/
│   ├── layout.html          # Shared shell: navbar, footer, <head>
│   ├── home.html            # Marketing landing page
│   ├── envelopes.html       # Envelope list with status badges
│   ├── send.html            # Document upload and send form
│   └── status.html          # Single envelope detail view
└── static/
    └── style.css            # Full custom CSS — no framework, no CDN
```

---

## 4. Authentication — How OAuth 2.0 Works Here

This was the most nuanced part of the project. DocuSign uses **OAuth 2.0 Authorization Code Grant**, which involves several steps:

### Step 1 — Redirect to DocuSign
When the user clicks "Login", the `/auth/login` handler:
1. Generates a random **state** token (16 bytes from `crypto/rand`, base64-encoded) to prevent CSRF attacks
2. Stores the state in a short-lived `HttpOnly` cookie
3. Redirects the browser to DocuSign's authorization endpoint with the client ID, redirect URI, requested scope (`signature`), and state

```
https://account-d.docusign.com/oauth/auth?response_type=code&client_id=...&scope=signature&redirect_uri=...&state=...
```

### Step 2 — DocuSign Redirects Back
After the user logs in and consents, DocuSign sends them back to `/auth/callback?code=...&state=...`.

The handler:
1. Validates the state matches the cookie (CSRF check)
2. POSTs the code to DocuSign's token endpoint with **HTTP Basic Auth** (client ID + secret), exchanging it for an **access token**

### Step 3 — Fetch User Info
With the access token, we call `/oauth/userinfo` to get the user's name and — critically — their **account ID** and **base URI**. The base URI is specific to each account (e.g. `https://demo.docusign.net`) and must be used as the prefix for all subsequent API calls.

### Step 4 — Session
A random 32-byte session ID is generated, stored in an in-memory `map[string]*Session`, and sent to the browser as an `HttpOnly` cookie. Each request thereafter calls `GetSession()` which looks up the cookie value and checks expiry. This is an intentionally simple in-memory store — in production you would use Redis or a database.

---

## 5. Sending an Envelope

The `/envelopes/send` page presents a form where the user provides:
- Recipient name and email
- Email subject and optional message body
- An optional file upload (PDF/DOCX)

If no file is uploaded, the app generates a **minimal valid PDF in memory** (a hardcoded base64-encoded PDF string) so the demo works without any file at all.

The handler encodes the document as **base64** and builds a JSON payload for the DocuSign Envelopes API:

```json
{
  "emailSubject": "...",
  "documents": [{ "documentBase64": "...", "fileExtension": "pdf", "documentId": "1" }],
  "recipients": {
    "signers": [{
      "email": "...",
      "name": "...",
      "recipientId": "1",
      "tabs": {
        "signHereTabs": [{ "anchorString": "/sn1/" }]
      }
    }]
  },
  "status": "sent"
}
```

Key details:
- **`status: "sent"`** — setting this directly to `"sent"` (instead of `"created"`) causes DocuSign to immediately email the recipient. `"created"` would save a draft.
- **Anchor tabs** — instead of specifying pixel coordinates for the signature box, we use DocuSign's anchor-string feature: if the text `/sn1/` appears in the document, DocuSign places the signature field there automatically. This makes the app document-agnostic.
- The API responds with `201 Created` and an `envelopeId`, which we redirect to for status display.

---

## 6. Listing and Viewing Envelopes

**List:** A `GET` to `/v2.1/accounts/{accountId}/envelopes?from_date=2020-01-01` returns all envelopes in the account. We decode the JSON array and render them in an HTML table with color-coded status badges (sent → blue, completed → green, declined → red).

**Detail:** A `GET` to `/v2.1/accounts/{accountId}/envelopes/{envelopeId}` returns the full envelope record including timestamps for when it was created, sent, and completed.

---

## 7. Templating System

Go's `html/template` package uses a **two-template** pattern here:

- `layout.html` defines a `{{define "layout"}}` block containing the full HTML shell (nav, `<head>`, footer)
- Each page template defines a `{{define "content"}}` block with its own content
- The handler calls `template.ParseFiles("templates/layout.html", "templates/page.html")` and executes the `"layout"` template, which calls `{{template "content" .}}` to inject the page-specific HTML

This avoids repeating the navbar and footer in every file, with zero external dependencies.

---

## 8. Security Considerations

| Concern | How it's handled |
|---|---|
| CSRF on OAuth redirect | Random state token tied to a short-lived cookie; validated on callback |
| XSS | `html/template` auto-escapes all dynamic values in HTML context |
| Session fixation | New session ID generated on every login |
| Secret exposure | Credentials loaded from environment variables, never hardcoded |
| Cookie security | `HttpOnly` flag set; in production, `Secure` and `SameSite=Lax` should be added |
| Token storage | Access tokens stored server-side only; the browser only holds an opaque session ID |

---

## 9. What I Would Add for Production

1. **Persistent session store** — Replace the in-memory map with Redis to survive restarts and support horizontal scaling
2. **HTTPS / TLS** — Required by DocuSign for production redirect URIs; add `autocert` or put a reverse proxy in front
3. **Webhook / Connect** — DocuSign can POST real-time status updates to a webhook endpoint, eliminating the need to poll for status changes
4. **Download signed documents** — Add a `/envelopes/{id}/download` endpoint that fetches the completed PDF from `GET /envelopes/{id}/documents/combined`
5. **JWT Grant** — For server-to-server automation (no user login), switch to DocuSign's **JWT Bearer Grant** flow which uses RSA-signed tokens instead of a browser redirect
6. **Database** — Store envelope metadata locally so you can query/filter without hitting the API every time
7. **Rate limiting** — Wrap outbound DocuSign API calls with a rate limiter; the sandbox has strict hourly limits

---

## 10. Key Interview Takeaways

- **No external Go dependencies** — the entire backend runs on the standard library, which demonstrates confidence in `net/http`, `encoding/json`, `html/template`, and `crypto/rand`
- **DocuSign API fluency** — understands the difference between envelope statuses, the role of account ID vs. base URI, anchor tabs vs. absolute positioning, and the Authorization Code vs. JWT grant flows
- **Security-first OAuth** — implements state/CSRF protection, server-side token storage, and HttpOnly cookies correctly from scratch
- **Clean separation of concerns** — handlers, auth logic, and templates are in separate files; adding a new page means one handler function, one template file, and one route line
