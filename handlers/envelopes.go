package handlers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strings"
)

// ---- List envelopes ----

func ListEnvelopes(w http.ResponseWriter, r *http.Request) {
	s := GetSession(r)
	if s == nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	envelopes, err := fetchEnvelopes(s)
	if err != nil {
		http.Error(w, "Error fetching envelopes: "+err.Error(), http.StatusInternalServerError)
		return
	}

	renderTemplate(w, "envelopes.html", map[string]any{
		"UserName":  s.UserName,
		"Envelopes": envelopes,
	})
}

type Envelope struct {
	EnvelopeID     string `json:"envelopeId"`
	Status         string `json:"status"`
	EmailSubject   string `json:"emailSubject"`
	CreatedDateTime string `json:"createdDateTime"`
}

func fetchEnvelopes(s *Session) ([]Envelope, error) {
	url := fmt.Sprintf("%s/v2.1/accounts/%s/envelopes?from_date=2020-01-01", s.BaseURI, s.AccountID)
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Authorization", "Bearer "+s.AccessToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("API returned %d: %s", resp.StatusCode, body)
	}

	var result struct {
		Envelopes []Envelope `json:"envelopes"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	return result.Envelopes, nil
}

// ---- Send envelope ----

func SendEnvelope(w http.ResponseWriter, r *http.Request) {
	s := GetSession(r)
	if s == nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	if r.Method == http.MethodGet {
		renderTemplate(w, "send.html", map[string]any{"UserName": s.UserName})
		return
	}

	if err := r.ParseMultipartForm(10 << 20); err != nil {
		http.Error(w, "Failed to parse form", http.StatusBadRequest)
		return
	}

	recipientName := r.FormValue("recipient_name")
	recipientEmail := r.FormValue("recipient_email")
	emailSubject := r.FormValue("email_subject")
	emailBody := r.FormValue("email_body")

	var docBase64 string
	var docName string

	file, header, err := r.FormFile("document")
	if err == nil {
		defer file.Close()
		data, _ := io.ReadAll(file)
		docBase64 = base64.StdEncoding.EncodeToString(data)
		docName = header.Filename
	} else {
		// Use a simple demo PDF if no file uploaded
		docBase64 = samplePDFBase64()
		docName = "sample.pdf"
	}

	envelopeID, err := createEnvelope(s, recipientName, recipientEmail, emailSubject, emailBody, docName, docBase64)
	if err != nil {
		http.Error(w, "Failed to create envelope: "+err.Error(), http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/envelopes/status?id="+envelopeID, http.StatusFound)
}

func createEnvelope(s *Session, recipName, recipEmail, subject, body, docName, docBase64 string) (string, error) {
	ext := "pdf"
	if i := strings.LastIndex(docName, "."); i >= 0 {
		ext = strings.TrimPrefix(docName[i:], ".")
	}

	payload := map[string]any{
		"emailSubject": subject,
		"emailBlurb":   body,
		"documents": []map[string]any{
			{
				"documentBase64": docBase64,
				"name":           docName,
				"fileExtension":  ext,
				"documentId":     "1",
			},
		},
		"recipients": map[string]any{
			"signers": []map[string]any{
				{
					"email":        recipEmail,
					"name":         recipName,
					"recipientId":  "1",
					"routingOrder": "1",
					"tabs": map[string]any{
						"signHereTabs": []map[string]any{
							{
								"anchorString":  "/sn1/",
								"anchorXOffset": "20",
								"anchorYOffset": "10",
							},
						},
					},
				},
			},
		},
		"status": "sent",
	}

	jsonData, _ := json.Marshal(payload)
	url := fmt.Sprintf("%s/v2.1/accounts/%s/envelopes", s.BaseURI, s.AccountID)
	req, _ := http.NewRequest("POST", url, bytes.NewReader(jsonData))
	req.Header.Set("Authorization", "Bearer "+s.AccessToken)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 201 {
		return "", fmt.Errorf("API returned %d: %s", resp.StatusCode, respBody)
	}

	var result struct {
		EnvelopeID string `json:"envelopeId"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", err
	}
	return result.EnvelopeID, nil
}

// ---- Envelope status ----

func EnvelopeStatus(w http.ResponseWriter, r *http.Request) {
	s := GetSession(r)
	if s == nil {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	id := r.URL.Query().Get("id")
	if id == "" {
		http.Redirect(w, r, "/envelopes", http.StatusFound)
		return
	}

	env, err := fetchEnvelopeDetail(s, id)
	if err != nil {
		http.Error(w, "Error fetching envelope: "+err.Error(), http.StatusInternalServerError)
		return
	}

	renderTemplate(w, "status.html", map[string]any{
		"UserName": s.UserName,
		"Envelope": env,
	})
}

type EnvelopeDetail struct {
	EnvelopeID      string `json:"envelopeId"`
	Status          string `json:"status"`
	EmailSubject    string `json:"emailSubject"`
	CreatedDateTime string `json:"createdDateTime"`
	SentDateTime    string `json:"sentDateTime"`
	CompletedDateTime string `json:"completedDateTime"`
}

func fetchEnvelopeDetail(s *Session, id string) (*EnvelopeDetail, error) {
	url := fmt.Sprintf("%s/v2.1/accounts/%s/envelopes/%s", s.BaseURI, s.AccountID, id)
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Authorization", "Bearer "+s.AccessToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("API returned %d: %s", resp.StatusCode, body)
	}

	var env EnvelopeDetail
	return &env, json.Unmarshal(body, &env)
}

// ---- Template helpers ----

func renderTemplate(w http.ResponseWriter, name string, data any) {
	tmpl, err := template.ParseFiles("templates/layout.html", "templates/"+name)
	if err != nil {
		http.Error(w, "Template error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, "Render error: "+err.Error(), http.StatusInternalServerError)
	}
}

// samplePDFBase64 returns a minimal valid PDF encoded in base64.
func samplePDFBase64() string {
	pdf := `%PDF-1.4
1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj
2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj
3 0 obj<</Type/Page/MediaBox[0 0 612 792]/Parent 2 0 R/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj
4 0 obj<</Length 44>>stream
BT /F1 18 Tf 72 720 Td (Please sign below.) Tj ET
endstream
endobj
5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj
xref
0 6
0000000000 65535 f
0000000009 00000 n
0000000058 00000 n
0000000115 00000 n
0000000266 00000 n
0000000360 00000 n
trailer<</Size 6/Root 1 0 R>>
startxref
441
%%EOF`
	return base64.StdEncoding.EncodeToString([]byte(pdf))
}
