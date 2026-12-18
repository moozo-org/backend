package api

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"moozo/internal/api/openapi/generated"
	"moozo/moozo/moozotest"
)

func newRateLimitedServer(t *testing.T, repo *moozotest.Repository, limits map[string]Limit, clientIP func(*http.Request) string) http.Handler {
	t.Helper()
	logger, _ := observed()
	return RateLimit(newTestServer(t, repo), repo, limits, clientIP, logger, false)
}

func TestRateLimit(t *testing.T) {
	repo := withUser(t, "jane@example.com", "correct horse")
	srv := newRateLimitedServer(t, repo, map[string]Limit{"login": {Requests: 2, Window: time.Hour}}, ClientIP(0))
	post := func(remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(janeLogin))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	for range 2 {
		if rec := post("192.0.2.1:1234"); rec.Code != http.StatusOK {
			t.Fatalf("within the limit: status = %d; body = %s", rec.Code, rec.Body)
		}
	}

	rec := post("192.0.2.1:5678")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("over the limit: status = %d, want 429", rec.Code)
	}
	var body generated.Error
	if err := body.UnmarshalJSON(rec.Body.Bytes()); err != nil || body.Code != generated.ErrorCodeRateLimited {
		t.Errorf("body = %s, want code rate_limited", rec.Body)
	}
	if secs, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || secs < 1 || secs > 3600 {
		t.Errorf("Retry-After = %q, want 1 to 3600 seconds", rec.Header().Get("Retry-After"))
	}

	// Another client is not affected.
	if rec := post("192.0.2.2:1234"); rec.Code != http.StatusOK {
		t.Errorf("other client: status = %d, want 200", rec.Code)
	}
}

func TestRateLimitIgnoresOtherRoutes(t *testing.T) {
	repo := &moozotest.Repository{}
	srv := newRateLimitedServer(t, repo, map[string]Limit{"login": {Requests: 1, Window: time.Hour}}, ClientIP(0))

	for range 3 {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/auth/logout", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unlimited route: status = %d, want 401", rec.Code)
		}
	}
}

func TestRateLimitStoreFailure(t *testing.T) {
	repo := &moozotest.Repository{Err: errBoomAPI}
	srv := newRateLimitedServer(t, repo, map[string]Limit{"login": {Requests: 1, Window: time.Hour}}, ClientIP(0))

	rec := serve(t, srv, "/auth/login", janeLogin, "")
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

func TestClientIP(t *testing.T) {
	cases := map[string]struct {
		proxies int
		remote  string
		xff     []string
		want    string
	}{
		"direct":                 {remote: "192.0.2.1:1234", want: "192.0.2.1"},
		"header ignored direct":  {remote: "192.0.2.1:1234", xff: []string{"203.0.113.9"}, want: "192.0.2.1"},
		"one proxy":              {proxies: 1, remote: "10.0.0.2:80", xff: []string{"203.0.113.9"}, want: "203.0.113.9"},
		"one proxy, spoofed hop": {proxies: 1, remote: "10.0.0.2:80", xff: []string{"6.6.6.6, 203.0.113.9"}, want: "203.0.113.9"},
		"two proxies":            {proxies: 2, remote: "10.0.0.3:80", xff: []string{"6.6.6.6, 203.0.113.9", "10.0.0.2"}, want: "203.0.113.9"},
		"missing header":         {proxies: 1, remote: "10.0.0.2:80", want: "10.0.0.2"},
		"ipv6 grouped by /64":    {remote: "[2001:db8:1:2:3:4:5:6]:443", want: "2001:db8:1:2::/64"},
		"ipv4-mapped ipv6":       {remote: "[::ffff:192.0.2.1]:443", want: "192.0.2.1"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remote
			for _, v := range tc.xff {
				req.Header.Add("X-Forwarded-For", v)
			}
			if got := ClientIP(tc.proxies)(req); got != tc.want {
				t.Errorf("ClientIP = %q, want %q", got, tc.want)
			}
		})
	}
}

// Every operation whose spec documents a 429 must be rate limited, and only
// those.
func TestRateLimitsMatchSpec(t *testing.T) {
	raw, err := os.ReadFile("openapi/bundled/server.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// A path item also holds parameters, so only its methods are decoded.
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}

	var documented []string
	for _, item := range spec.Paths {
		for method, node := range item {
			if !slices.Contains([]string{"get", "put", "post", "patch", "delete"}, method) {
				continue
			}
			var op struct {
				OperationID string         `yaml:"operationId"`
				Responses   map[string]any `yaml:"responses"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatal(err)
			}
			if _, ok := op.Responses["429"]; ok {
				documented = append(documented, op.OperationID)
			}
		}
	}
	slices.Sort(documented)
	if limited := slices.Sorted(maps.Keys(RateLimits)); !slices.Equal(documented, limited) {
		t.Errorf("operations with a 429 = %v, RateLimits = %v", documented, limited)
	}
}

var errBoomAPI = errors.New("boom")
