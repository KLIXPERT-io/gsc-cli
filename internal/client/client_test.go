package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/KLIXPERT-io/gsc-cli/internal/errs"
	"google.golang.org/api/option"
	searchconsole "google.golang.org/api/searchconsole/v1"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	ctx := context.Background()
	svc, err := searchconsole.NewService(ctx, option.WithHTTPClient(srv.Client()), option.WithEndpoint(srv.URL+"/"))
	if err != nil {
		t.Fatal(err)
	}
	return &Client{Svc: svc, HTTP: srv.Client()}
}

func TestQueryAnalyticsSendsScope(t *testing.T) {
	cases := []struct {
		scope     string
		wantScope any // nil = field absent
	}{
		{"", nil},
		{ScopeOverall, nil},
		{ScopeGenerativeAI, "generativeAi"},
	}
	for _, c := range cases {
		var body map[string]any
		var path string
		cl := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			path = r.URL.EscapedPath()
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &body)
			_, _ = io.WriteString(w, `{"rows":[{"keys":["https://example.com/a"],"clicks":3,"impressions":90,"ctr":0.0333}],"responseAggregationType":"byPage"}`)
		})
		req := &searchconsole.SearchAnalyticsQueryRequest{StartDate: "2026-11-01", EndDate: "2026-11-30", Type: "web", Dimensions: []string{"page"}, RowLimit: 10}
		resp, err := cl.QueryAnalytics(context.Background(), "sc-domain:example.com", c.scope, req)
		if err != nil {
			t.Fatalf("scope %q: %v", c.scope, err)
		}
		if want := "/webmasters/v3/sites/sc-domain%3Aexample.com/searchAnalytics/query"; path != want {
			t.Errorf("scope %q: path = %s, want %s", c.scope, path, want)
		}
		if body["scope"] != c.wantScope {
			t.Errorf("scope %q: body scope = %v, want %v", c.scope, body["scope"], c.wantScope)
		}
		if body["type"] != "web" || body["startDate"] != "2026-11-01" || body["rowLimit"] != float64(10) {
			t.Errorf("scope %q: request fields lost: %v", c.scope, body)
		}
		if len(resp.Rows) != 1 || resp.Rows[0].Clicks != 3 || resp.ResponseAggregationType != "byPage" {
			t.Errorf("scope %q: unexpected response %+v", c.scope, resp)
		}
	}
}

func TestQueryAnalyticsErrorIsTranslatable(t *testing.T) {
	cl := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":{"code":403,"message":"User does not have sufficient permission"}}`)
	})
	_, err := cl.QueryAnalytics(context.Background(), "sc-domain:example.com", ScopeGenerativeAI, &searchconsole.SearchAnalyticsQueryRequest{})
	if err == nil {
		t.Fatal("expected error")
	}
	var e *errs.E
	if !errors.As(Translate(err), &e) || e.Code != errs.CodeAuthDenied {
		t.Errorf("Translate(403) = %v, want code %s", Translate(err), errs.CodeAuthDenied)
	}
}

func TestListSitesKeepsPlatformProperty(t *testing.T) {
	cl := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"siteEntry":[
			{"siteUrl":"sc-domain:example.com","permissionLevel":"siteOwner"},
			{"siteUrl":"sc-creator-profile:tiktok.com/user/xyz","permissionLevel":"siteFullUser","platformProperty":{"platform":"tiktok","handle":"xyz"}}
		]}`)
	})
	sites, err := cl.ListSites(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(sites) != 2 || sites[0].PlatformProperty != nil {
		t.Fatalf("unexpected sites: %+v", sites)
	}
	if p := sites[1].PlatformProperty; p == nil || p.Platform != "tiktok" || p.Handle != "xyz" {
		t.Errorf("platformProperty = %+v", p)
	}
}
