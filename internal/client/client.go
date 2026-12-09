// Package client is a thin wrapper around the Google Search Console API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/KLIXPERT-io/gsc-cli/internal/errs"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	searchconsole "google.golang.org/api/searchconsole/v1"
)

type Client struct {
	Svc   *searchconsole.Service
	HTTP  *http.Client
	Calls int
}

func New(ctx context.Context, httpClient *http.Client) (*Client, error) {
	svc, err := searchconsole.NewService(ctx, option.WithHTTPClient(httpClient))
	if err != nil {
		return nil, err
	}
	return &Client{Svc: svc, HTTP: httpClient}, nil
}

// Search Analytics scopes. ScopeGenerativeAI restricts results to Google's
// generative AI features (AI Overviews, AI Mode, Discover AI).
const (
	ScopeOverall      = "overall"
	ScopeGenerativeAI = "generativeAi"
)

// QueryAnalytics runs searchanalytics.query. The generated client has no
// `scope` field yet (added to the API on 2026-12-09), so a non-default scope
// is sent as a hand-built request on the same authed HTTP client; the default
// scope goes through the generated client unchanged.
func (c *Client) QueryAnalytics(ctx context.Context, siteURL, scope string, req *searchconsole.SearchAnalyticsQueryRequest) (*searchconsole.SearchAnalyticsQueryResponse, error) {
	if scope == "" || scope == ScopeOverall {
		return c.Svc.Searchanalytics.Query(siteURL, req).Context(ctx).Do()
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	fields["scope"] = scope
	var resp searchconsole.SearchAnalyticsQueryResponse
	if err := c.doJSON(ctx, http.MethodPost, "webmasters/v3/sites/{siteUrl}/searchAnalytics/query", map[string]string{"siteUrl": siteURL}, fields, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Site is a sites resource entry, including fields the generated client does
// not model yet.
type Site struct {
	SiteURL          string            `json:"siteUrl"`
	PermissionLevel  string            `json:"permissionLevel"`
	PlatformProperty *PlatformProperty `json:"platformProperty,omitempty"`
}

// PlatformProperty is set only for platform properties (siteUrl prefixed
// `sc-creator-profile:`). Platform is one of youtube, instagram, tiktok, x.
type PlatformProperty struct {
	Platform string `json:"platform,omitempty"`
	Handle   string `json:"handle,omitempty"`
}

// ListSites calls sites.list, keeping platformProperty.
func (c *Client) ListSites(ctx context.Context) ([]Site, error) {
	var resp struct {
		SiteEntry []Site `json:"siteEntry"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "webmasters/v3/sites", nil, nil, &resp); err != nil {
		return nil, err
	}
	return resp.SiteEntry, nil
}

// GetSite calls sites.get, keeping platformProperty.
func (c *Client) GetSite(ctx context.Context, siteURL string) (*Site, error) {
	var site Site
	if err := c.doJSON(ctx, http.MethodGet, "webmasters/v3/sites/{siteUrl}", map[string]string{"siteUrl": siteURL}, nil, &site); err != nil {
		return nil, err
	}
	return &site, nil
}

// doJSON sends a request to the Search Console API and decodes the JSON
// response into out. Non-2xx responses come back as *googleapi.Error, so
// Translate classifies them the same way as generated-client errors.
func (c *Client) doJSON(ctx context.Context, method, path string, params map[string]string, in, out any) error {
	var body *bytes.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	u := googleapi.ResolveRelative(c.Svc.BasePath, path) + "?alt=json&prettyPrint=false"
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if params != nil {
		googleapi.Expand(req.URL, params)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if err := googleapi.CheckResponse(res); err != nil {
		return err
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// Translate converts an API error into a structured errs.E.
func Translate(err error) error {
	if err == nil {
		return nil
	}
	var ge *googleapi.Error
	if errors.As(err, &ge) {
		switch {
		case ge.Code == 401:
			return errs.New(errs.CodeAuthExpired, ge.Message).WithHint("Run `gsc auth login`.")
		case ge.Code == 403 && strings.Contains(strings.ToLower(ge.Message), "quota"):
			return errs.New(errs.CodeQuotaExceeded, ge.Message).WithRetry(3600)
		case ge.Code == 403:
			return errs.New(errs.CodeAuthDenied, ge.Message)
		case ge.Code == 404:
			return errs.New(errs.CodePropertyNotFound, ge.Message)
		case ge.Code == 429:
			return errs.New(errs.CodeRateLimited, ge.Message).WithRetry(60)
		case ge.Code >= 500:
			return errs.New(errs.CodeAPI5xx, ge.Message).WithRetry(30)
		case ge.Code >= 400:
			return errs.New(errs.CodeInvalidArgs, ge.Message)
		}
	}
	return TranslateTransport(err.Error())
}

// TranslateTransport classifies errors that never reached the API: token
// acquisition failures and network problems. Credentials that fail to mint a
// token surface here rather than as an HTTP status, so they must still map to
// an auth code — callers branch on the code, not the message.
func TranslateTransport(msg string) error {
	switch {
	case strings.Contains(msg, "oauth2: cannot fetch token"):
		return errs.New(errs.CodeAuthDenied, msg).
			WithHint("Run `gsc auth status`. For a service account, confirm the key is still active and that any --subject delegation is granted for the requested scope.")
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "dial tcp"):
		return errs.New(errs.CodeNetworkUnreachable, msg)
	}
	return errs.New(errs.CodeGeneric, msg)
}
