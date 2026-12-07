package http_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nexxus-io/keel/foundation/host"
	"github.com/nexxus-io/keel/platform/identity/internal/application"
	identityjwt "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/jwt"
	"github.com/nexxus-io/keel/platform/identity/internal/infrastructure/password"
	identitypg "github.com/nexxus-io/keel/platform/identity/internal/infrastructure/postgres"
	identityhttp "github.com/nexxus-io/keel/platform/identity/internal/interfaces/http"
	"github.com/nexxus-io/keel/platform/internal/testsupport/pgtest"
)

func TestIdentityHTTPPostgres(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Open(t)
	store, err := identitypg.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var idBytes [16]byte
	if _, err := rand.Read(idBytes[:]); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("%x-%x-%x-%x-%x", idBytes[:4], idBytes[4:6], idBytes[6:8], idBytes[8:10], idBytes[10:])
	verifier := password.Bcrypt{}
	hash, err := verifier.Hash("http-password-01")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO identity.accounts(id,login,password_hash) VALUES($1,$2,$3)`, id, id, hash); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM identity.sessions WHERE account_id=$1`, id); err != nil {
			t.Error(err)
		}
		if _, err := pool.Exec(context.Background(), `DELETE FROM identity.accounts WHERE id=$1`, id); err != nil {
			t.Error(err)
		}
	})
	signer, err := identityjwt.New(bytes.Repeat([]byte{'z'}, 32), "test", "test", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := application.New(store, verifier, signer, hash, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mod, err := identityhttp.New(svc, false, store.Check)
	if err != nil {
		t.Fatal(err)
	}
	h, err := host.New(mod)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	srv := httptest.NewServer(http.NewCrossOriginProtection().Handler(h.Handler()))
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}

	call := func(method, path, body, token, origin string, expected int) []byte {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if method != http.MethodGet {
			req.Header.Set("X-Keel-Request", "1")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != expected {
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, expected, data)
		}
		return data
	}
	var login struct {
		AccessToken string `json:"access_token"`
	}
	body, _ := json.Marshal(map[string]string{"login": id, "password": "http-password-01"})
	if err := json.Unmarshal(call("POST", "/api/v1/auth/login", string(body), "", "", 200), &login); err != nil || login.AccessToken == "" {
		t.Fatalf("login: %v", err)
	}
	call("GET", "/api/v1/auth/me", "", login.AccessToken, "", 200)
	// Ambiguous credentials or client headers must be rejected before they can
	// rotate/revoke a session. Proxies may forward multiple header fields.
	u, err := url.Parse(srv.URL + "/api/v1/auth/refresh")
	if err != nil {
		t.Fatal(err)
	}
	cookies := jar.Cookies(u)
	if len(cookies) != 1 {
		t.Fatalf("refresh cookie missing: %d", len(cookies))
	}
	direct := &http.Client{Timeout: 5 * time.Second}
	reject := func(req *http.Request, want int) {
		t.Helper()
		resp, err := direct.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("ambiguous %s %s: got %d, want %d", req.Method, req.URL.Path, resp.StatusCode, want)
		}
		if len(resp.Header.Values("Set-Cookie")) != 0 {
			t.Fatal("rejected request changed cookie")
		}
	}
	for _, tc := range []struct {
		path, method, body string
		want               int
	}{
		{"/api/v1/auth/login", http.MethodPost, fmt.Sprintf(`{"login":%q,"login":%q,"password":"x"}`, id, id), 400},
		{"/api/v1/auth/login", http.MethodPost, fmt.Sprintf(`{"LOGIN":%q,"password":"x"}`, id), 400},
		{"/api/v1/auth/login", http.MethodPost, fmt.Sprintf(`{"login":%q,"password":null}`, id), 400},
		{"/api/v1/auth/login", http.MethodPost, fmt.Sprintf(`{"login":%q}`, id), 400},
		{"/api/v1/auth/login", http.MethodPost, fmt.Sprintf(`{"login":%q,"password":"%s"}`, id, strings.Repeat("x", 8192)), 413},
		{"/api/v1/auth/password", http.MethodPut, `{"current_password":"http-password-01","new_password":"http-password-02","new_password":"ignored"}`, 400},
		{"/api/v1/auth/password", http.MethodPut, `{"current_password":"http-password-01","new_password":null}`, 400},
		{"/api/v1/auth/password", http.MethodPut, `{"current_password":"http-password-01"}`, 400},
	} {
		req, err := http.NewRequest(tc.method, srv.URL+tc.path, strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Keel-Request", "1")
		req.Header.Set("Authorization", "Bearer "+login.AccessToken)
		reject(req, tc.want)
	}
	reqContentType, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auth/login", strings.NewReader(`{"login":"admin","password":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	reqContentType.Header.Add("Content-Type", "application/json")
	reqContentType.Header.Add("Content-Type", "application/json")
	reqContentType.Header.Set("X-Keel-Request", "1")
	reject(reqContentType, 415)
	var failedAttempts int
	if err := pool.QueryRow(ctx, `SELECT failed_attempts FROM identity.accounts WHERE id=$1`, id).Scan(&failedAttempts); err != nil || failedAttempts != 0 {
		t.Fatalf("malformed input triggered a login attempt: count=%d error=%v", failedAttempts, err)
	}
	for _, path := range []string{"/api/v1/auth/me", "/api/v1/auth/logout", "/api/v1/auth/password"} {
		method := http.MethodGet
		if strings.HasSuffix(path, "/logout") {
			method = http.MethodPost
		}
		if strings.HasSuffix(path, "/password") {
			method = http.MethodPut
		}
		req, err := http.NewRequest(method, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Add("Authorization", "Bearer "+login.AccessToken)
		req.Header.Add("Authorization", "Bearer invalid")
		req.Header.Set("X-Keel-Request", "1")
		reject(req, 401)
	}
	for _, values := range [][]string{{"1", "1"}, {"1", "0"}, {"1, 1"}} {
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auth/refresh", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range values {
			req.Header.Add("X-Keel-Request", value)
		}
		req.AddCookie(cookies[0])
		reject(req, 403)
	}
	for _, values := range [][]string{{cookies[0].String(), cookies[0].String()}, {cookies[0].String() + "; " + cookies[0].String()}} {
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auth/refresh", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Keel-Request", "1")
		for _, value := range values {
			req.Header.Add("Cookie", value)
		}
		reject(req, 401)
	}
	call("GET", "/api/v1/auth/me", "", login.AccessToken, "", 200)
	call("POST", "/api/v1/auth/refresh", "", "", "https://untrusted.example", 403)
	var refreshed struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(call("POST", "/api/v1/auth/refresh", "", "", "", 200), &refreshed); err != nil || refreshed.AccessToken == "" {
		t.Fatalf("refresh: %v", err)
	}
	call("PUT", "/api/v1/auth/password", `{"current_password":"http-password-01","new_password":"http-password-02"}`, refreshed.AccessToken, "", 204)
	call("GET", "/api/v1/auth/me", "", login.AccessToken, "", 401)
	call("POST", "/api/v1/auth/refresh", "", "", "", 401)
	body, _ = json.Marshal(map[string]string{"login": id, "password": "http-password-02"})
	var newLogin struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(call("POST", "/api/v1/auth/login", string(body), "", "", 200), &newLogin); err != nil || newLogin.AccessToken == "" {
		t.Fatalf("login after password change: %v", err)
	}
	call("POST", "/api/v1/auth/logout", "", newLogin.AccessToken, "", 204)
	call("GET", "/api/v1/auth/me", "", newLogin.AccessToken, "", 401)
	call("POST", "/api/v1/auth/refresh", "", "", "", 401)
}
