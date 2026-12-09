package cmd

import (
	"testing"

	searchconsole "google.golang.org/api/searchconsole/v1"
)

func TestParseFilter(t *testing.T) {
	cases := []struct {
		in   string
		dim  string
		op   string
		expr string
	}{
		{"device=MOBILE", "device", "equals", "MOBILE"},
		{"country!=usa", "country", "notEquals", "usa"},
		{"query~buy", "query", "contains", "buy"},
		{"query!~free", "query", "notContains", "free"},
		{"page~~/(blog|guides)/", "page", "includingRegex", "/(blog|guides)/"},
		{"page!~~^/tag/", "page", "excludingRegex", "^/tag/"},
		// The separator is the earliest operator, so operator characters inside
		// the value stay part of the value.
		{"query=buy~now", "query", "equals", "buy~now"},
		{"query~a~~b", "query", "contains", "a~~b"},
		{"page~~^/a=b", "page", "includingRegex", "^/a=b"},
	}
	for _, c := range cases {
		got, err := parseFilter(c.in)
		if err != nil {
			t.Errorf("parseFilter(%q): unexpected error: %v", c.in, err)
			continue
		}
		if got.Dimension != c.dim || got.Operator != c.op || got.Expression != c.expr {
			t.Errorf("parseFilter(%q) = (%q, %q, %q), want (%q, %q, %q)",
				c.in, got.Dimension, got.Operator, got.Expression, c.dim, c.op, c.expr)
		}
	}
}

func TestParseFilterRejectsMalformed(t *testing.T) {
	for _, in := range []string{"device", "=MOBILE", "~buy", ""} {
		if _, err := parseFilter(in); err == nil {
			t.Errorf("parseFilter(%q): expected error, got nil", in)
		}
	}
}

func TestSortRows(t *testing.T) {
	rows := func() []*searchconsole.ApiDataRow {
		return []*searchconsole.ApiDataRow{
			{Keys: []string{"a"}, Clicks: 5, Impressions: 10, Ctr: 0.5, Position: 3},
			{Keys: []string{"b"}, Clicks: 1, Impressions: 90, Ctr: 0.01, Position: 1},
			{Keys: []string{"c"}, Clicks: 9, Impressions: 50, Ctr: 0.18, Position: 7},
		}
	}
	cases := []struct {
		orderBy string
		asc     bool
		want    []string
	}{
		{"clicks", false, []string{"c", "a", "b"}},
		{"clicks", true, []string{"b", "a", "c"}},
		{"impressions", false, []string{"b", "c", "a"}},
		{"ctr", false, []string{"a", "c", "b"}},
		{"position", true, []string{"b", "a", "c"}},
	}
	for _, c := range cases {
		r := rows()
		sortRows(r, c.orderBy, c.asc)
		for i, want := range c.want {
			if r[i].Keys[0] != want {
				t.Errorf("sortRows(%s, asc=%v) = %s at %d, want %s",
					c.orderBy, c.asc, r[i].Keys[0], i, want)
				break
			}
		}
	}
}

func TestValidateDataState(t *testing.T) {
	for _, ok := range []string{"final", "all", "hourly_all"} {
		if err := validateDataState(ok); err != nil {
			t.Errorf("validateDataState(%q): unexpected error: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "hourly", "HOURLY_ALL", "fresh"} {
		if err := validateDataState(bad); err == nil {
			t.Errorf("validateDataState(%q): expected error, got nil", bad)
		}
	}
}

func TestNormalizeScope(t *testing.T) {
	cases := map[string]string{
		"":              "overall",
		"overall":       "overall",
		"generativeAi":  "generativeAi",
		"generativeai":  "generativeAi",
		"generative-ai": "generativeAi",
		"ai":            "generativeAi",
	}
	for in, want := range cases {
		got, err := normalizeScope(in)
		if err != nil || got != want {
			t.Errorf("normalizeScope(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := normalizeScope("aiOverviews"); err == nil {
		t.Error("normalizeScope(aiOverviews): expected error")
	}
}

func TestValidateScope(t *testing.T) {
	type tc struct {
		scope, searchType string
		dims, filterDims  []string
		orderBy           string
	}
	ok := []tc{
		{"overall", "image", []string{"query"}, []string{"query"}, "position"},
		{"generativeAi", "web", []string{"page", "country", "device", "date", "hour"}, []string{"page", "country", "device"}, "clicks"},
		{"generativeAi", "webMultimodal", []string{"page"}, nil, "ctr"},
		{"generativeAi", "discover", nil, nil, "impressions"},
	}
	for _, c := range ok {
		if err := validateScope(c.scope, c.searchType, c.dims, c.filterDims, c.orderBy); err != nil {
			t.Errorf("validateScope(%+v): unexpected error: %v", c, err)
		}
	}
	bad := []tc{
		{"generativeAi", "image", []string{"page"}, nil, "clicks"},
		{"generativeAi", "news", []string{"page"}, nil, "clicks"},
		{"generativeAi", "googleNews", nil, nil, "clicks"},
		{"generativeAi", "web", []string{"page", "query"}, nil, "clicks"},
		{"generativeAi", "web", []string{"searchAppearance"}, nil, "clicks"},
		{"generativeAi", "web", []string{"page"}, []string{"query"}, "clicks"},
		{"generativeAi", "web", []string{"page"}, []string{"searchAppearance"}, "clicks"},
		{"generativeAi", "web", []string{"page"}, nil, "position"},
	}
	for _, c := range bad {
		if err := validateScope(c.scope, c.searchType, c.dims, c.filterDims, c.orderBy); err == nil {
			t.Errorf("validateScope(%+v): expected error, got nil", c)
		}
	}
}

func TestMetricColumns(t *testing.T) {
	if got := metricColumns("generativeAi"); contains(got, "position") {
		t.Errorf("metricColumns(generativeAi) = %v, must not include position", got)
	}
	if got := metricColumns("overall"); !contains(got, "position") {
		t.Errorf("metricColumns(overall) = %v, must include position", got)
	}
}
