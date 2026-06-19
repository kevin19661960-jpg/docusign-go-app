package handlers

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	docusignAuthBase  = "https://account-d.docusign.com" // use account.docusign.com for production
	docusignAPIBase   = "https://demo.docusign.net/restapi"
	sessionCookieName = "ds_session"
)

type Session struct {
	AccessToken  string    `json:"access_token"`
	AccountID    string    `json:"account_id"`
	UserName     string    `json:"user_name"`
	BaseURI      string    `json:"base_uri"`
	ExpiresAt    time.Time `json:"expires_at"`
}

var sessions = map[string]*Session{}

func getClientID() string     { return os.Getenv("DOCUSIGN_CLIENT_ID") }
func getClientSecret() string { return os.Getenv("DOCUSIGN_CLIENT_SECRET") }
func getRedirectURI() string {
	if v := os.Getenv("DOCUSIGN_REDIRECT_URI"); v != "" {
		return v
	}
	return "http://localhost:8080/auth/callback"
}

func Login(w http.ResponseWriter, r *http.Request) {
	state, _ := randomString(16)
	http.SetCookie(w, &http.Cookie{
		Name:     "oauth_state",
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		MaxAge:   300,
	})

	params := url.Values{}
	params.Set("response_type", "code")
	params.Set("scope", "signature")
	params.Set("client_id", getClientID())
	params.Set("redirect_uri", getRedirectURI())
	params.Set("state", state)

	http.Redirect(w, r, docusignAuthBase+"/oauth/auth?"+params.Encode(), http.StatusFound)
}

func OAuthCallback(w http.ResponseWriter, r *http.Request) {
	stateCookie, err := r.Cookie("oauth_state")
	if err != nil || stateCookie.Value != r.URL.Query().Get("state") {
		http.Error(w, "Invalid state parameter", http.StatusBadRequest)
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "Missing authorization code", http.StatusBadRequest)
		return
	}

	token, err := exchangeCode(code)
	if err != nil {
		http.Error(w, "Failed to exchange code: "+err.Error(), http.StatusInternalServerError)
		return
	}

	userInfo, err := fetchUserInfo(token.AccessToken)
	if err != nil {
		http.Error(w, "Failed to fetch user info: "+err.Error(), http.StatusInternalServerError)
		return
	}

	sessionID, _ := randomString(32)
	sessions[sessionID] = &Session{
		AccessToken: token.AccessToken,
		AccountID:   userInfo.AccountID,
		UserName:    userInfo.Name,
		BaseURI:     userInfo.BaseURI,
		ExpiresAt:   time.Now().Add(time.Duration(token.ExpiresIn) * time.Second),
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		MaxAge:   3600,
	})

	http.Redirect(w, r, "/envelopes", http.StatusFound)
}

func Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil {
		delete(sessions, c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, MaxAge: -1, Path: "/"})
	http.Redirect(w, r, "/", http.StatusFound)
}

func GetSession(r *http.Request) *Session {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return nil
	}
	s := sessions[c.Value]
	if s == nil || time.Now().After(s.ExpiresAt) {
		return nil
	}
	return s
}

// ---- OAuth token exchange ----

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int    `json:"expires_in"`
}

func exchangeCode(code string) (*tokenResponse, error) {
	data := url.Values{}
	data.Set("grant_type", "authorization_code")
	data.Set("code", code)
	data.Set("redirect_uri", getRedirectURI())

	req, _ := http.NewRequest("POST", docusignAuthBase+"/oauth/token", strings.NewReader(data.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(getClientID(), getClientSecret())

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("token endpoint returned %d: %s", resp.StatusCode, body)
	}

	var tok tokenResponse
	return &tok, json.Unmarshal(body, &tok)
}

// ---- UserInfo ----

type userInfoResponse struct {
	Name      string `json:"name"`
	AccountID string `json:"-"`
	BaseURI   string `json:"-"`
}

func fetchUserInfo(accessToken string) (*userInfoResponse, error) {
	req, _ := http.NewRequest("GET", docusignAuthBase+"/oauth/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("userinfo returned %d: %s", resp.StatusCode, body)
	}

	var raw struct {
		Name     string `json:"name"`
		Accounts []struct {
			AccountID   string `json:"account_id"`
			IsDefault   bool   `json:"is_default"`
			BaseURI     string `json:"base_uri"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}

	info := &userInfoResponse{Name: raw.Name}
	for _, a := range raw.Accounts {
		if a.IsDefault || info.AccountID == "" {
			info.AccountID = a.AccountID
			info.BaseURI = a.BaseURI
		}
	}
	return info, nil
}

func randomString(n int) (string, error) {
	b := make([]byte, n)
	_, err := rand.Read(b)
	return base64.URLEncoding.EncodeToString(b)[:n], err
}
