package tavily_test

import (
	json "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/solarhell/go-tavily"
)

// searchParams 返回只填了 query 的完整参数，用例再按需改字段。
func searchParams(query string) *tavily.SearchParams {
	return &tavily.SearchParams{
		Query:             query,
		SearchDepth:       "",
		Topic:             "",
		TimeRange:         "",
		StartDate:         "",
		EndDate:           "",
		MaxResults:        0,
		ChunksPerSource:   0,
		IncludeDomains:    nil,
		ExcludeDomains:    nil,
		IncludeAnswer:     nil,
		IncludeRawContent: nil,
		IncludeFavicon:    nil,
		Country:           "",
		AutoParameters:    nil,
		ExactMatch:        nil,
		IncludeUsage:      nil,
	}
}

// extractParams 返回只填了 urls 的完整参数，用例再按需改字段。
func extractParams(urls ...string) *tavily.ExtractParams {
	return &tavily.ExtractParams{
		URLs:            urls,
		Query:           "",
		ChunksPerSource: 0,
		ExtractDepth:    "",
		IncludeImages:   nil,
		IncludeFavicon:  nil,
		Format:          "",
		Timeout:         0,
		IncludeUsage:    nil,
	}
}

// newClient 起一个内存网络上的假 Tavily 服务，返回指向它的客户端。
func newClient(tb testing.TB, apiKey string, handler http.HandlerFunc) *tavily.Client {
	tb.Helper()
	server := httptest.NewTestServer(tb, handler)
	httpClient := server.Client() // 第一次调用 Client 才会填上 server.URL
	return tavily.New(apiKey, tavily.WithBaseURL(server.URL+"/"), tavily.WithHTTPClient(httpClient))
}

func writeJSON(t *testing.T, w http.ResponseWriter, body string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if _, err := io.WriteString(w, body); err != nil {
		t.Errorf("write response: %v", err)
	}
}

func TestSearchSendsAuthenticatedJSONRequest(t *testing.T) {
	t.Parallel()

	client := newClient(t, "tvly-test-key", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		// WithBaseURL 去掉末尾斜杠，路径不能出现 //search。
		if r.URL.Path != "/search" {
			t.Errorf("path = %q, want /search", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tvly-test-key" {
			t.Errorf("Authorization = %q, want Bearer tvly-test-key", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		writeJSON(t, w, `{
			"query": "test query",
			"response_time": 0.5,
			"images": [],
			"results": [
				{"title": "Test Result", "url": "https://example.com", "content": "Test content", "score": 0.95}
			]
		}`)
	})

	result, err := client.Search(t.Context(), searchParams("test query"))
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if result.Query != "test query" {
		t.Errorf("query = %v, want test query", result.Query)
	}
	if len(result.Results) != 1 {
		t.Fatalf("results count = %v, want 1", len(result.Results))
	}
	if result.Results[0].Title != "Test Result" {
		t.Errorf("result title = %v, want Test Result", result.Results[0].Title)
	}
}

func TestSearchReturnsAnswer(t *testing.T) {
	t.Parallel()

	client := newClient(t, "tvly-test-key", func(w http.ResponseWriter, r *http.Request) {
		var req tavily.SearchParams
		if err := json.UnmarshalRead(r.Body, &req); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if req.SearchDepth != tavily.SearchDepthAdvanced || req.Topic != tavily.TopicNews || req.MaxResults != 10 {
			t.Errorf("request = %+v, want advanced/news/10", req)
		}
		writeJSON(t, w, `{"query": "test query", "answer": "Test answer", "response_time": 0.5, "results": []}`)
	})

	params := searchParams("test query")
	params.SearchDepth = tavily.SearchDepthAdvanced
	params.Topic = tavily.TopicNews
	params.MaxResults = 10
	params.IncludeAnswer = new(tavily.IncludeAnswerBasic)

	result, err := client.Search(t.Context(), params)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if result.Answer != "Test answer" {
		t.Errorf("answer = %v, want Test answer", result.Answer)
	}
}

func TestSearchCountryCodeMappedToCountryName(t *testing.T) {
	t.Parallel()

	client := newClient(t, "tvly-test-key", func(w http.ResponseWriter, r *http.Request) {
		var req tavily.SearchParams
		if err := json.UnmarshalRead(r.Body, &req); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if req.Country != "united states" {
			t.Errorf("country = %q, want %q", req.Country, "united states")
		}
		writeJSON(t, w, `{"query": "test query", "response_time": 0.5, "results": []}`)
	})

	params := searchParams("test query")
	params.Topic = tavily.TopicGeneral
	params.Country = "US"

	if _, err := client.Search(t.Context(), params); err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if params.Country != "US" {
		t.Fatalf("params.Country mutated = %q, want %q", params.Country, "US")
	}
	if _, err := client.Search(t.Context(), params); err != nil {
		t.Fatalf("second Search() error = %v", err)
	}
}

func TestExtract(t *testing.T) {
	t.Parallel()

	client := newClient(t, "tvly-test-key", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/extract" {
			t.Errorf("path = %q, want /extract", r.URL.Path)
		}
		var req tavily.ExtractParams
		if err := json.UnmarshalRead(r.Body, &req); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if len(req.URLs) != 1 || req.URLs[0] != "https://example.com" {
			t.Errorf("urls = %v, want [https://example.com]", req.URLs)
		}
		writeJSON(t, w, `{
			"response_time": 0.5,
			"results": [
				{"url": "https://example.com", "raw_content": "Test content", "images": ["https://example.com/image.jpg"]}
			],
			"failed_results": []
		}`)
	})

	result, err := client.Extract(t.Context(), extractParams("https://example.com"))
	if err != nil {
		t.Fatalf("Extract() error = %v", err)
	}
	if len(result.Results) != 1 {
		t.Fatalf("results count = %v, want 1", len(result.Results))
	}
	if result.Results[0].URL != "https://example.com" {
		t.Errorf("result URL = %v, want https://example.com", result.Results[0].URL)
	}
}

func TestAPIErrorStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		check  func(*tavily.APIError) bool
	}{
		{name: "bad request", status: http.StatusBadRequest, check: (*tavily.APIError).IsBadRequest},
		{name: "unauthorized", status: http.StatusUnauthorized, check: (*tavily.APIError).IsUnauthorized},
		{name: "rate limit", status: http.StatusTooManyRequests, check: (*tavily.APIError).IsRateLimit},
		{name: "plan limit", status: 432, check: (*tavily.APIError).IsPlanLimitExceeded},
		{name: "pay-go limit", status: 433, check: (*tavily.APIError).IsPayGoLimitExceeded},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := newClient(t, "tvly-test-key", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				if _, err := io.WriteString(w, `{"detail": {"error": "upstream says no"}}`); err != nil {
					t.Errorf("write response: %v", err)
				}
			})

			_, err := client.Search(t.Context(), searchParams("test"))
			apiErr, ok := errors.AsType[*tavily.APIError](err)
			if !ok {
				t.Fatalf("error = %v (%T), want *tavily.APIError", err, err)
			}
			if apiErr.StatusCode != tt.status || !tt.check(apiErr) {
				t.Errorf("status = %d, want %d with matching predicate", apiErr.StatusCode, tt.status)
			}
			if apiErr.Error() != "upstream says no" {
				t.Errorf("message = %q, want upstream detail", apiErr.Error())
			}
		})
	}
}

func TestAPIKeyFromEnvironment(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "tvly-env-key")

	client := newClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer tvly-env-key" {
			t.Errorf("Authorization = %q, want Bearer tvly-env-key", got)
		}
		writeJSON(t, w, `{"query": "test", "response_time": 0, "results": []}`)
	})

	if _, err := client.Search(t.Context(), searchParams("test")); err != nil {
		t.Fatalf("Search() error = %v", err)
	}
}

func TestMissingAPIKeyIsRejectedBeforeRequest(t *testing.T) {
	t.Setenv("TAVILY_API_KEY", "")

	client := newClient(t, "", func(http.ResponseWriter, *http.Request) {
		t.Error("request must not be sent without an API key")
	})

	_, err := client.Search(t.Context(), searchParams("test"))
	apiErr, ok := errors.AsType[*tavily.APIError](err)
	if !ok {
		t.Fatalf("error = %v (%T), want *tavily.APIError", err, err)
	}
	if !apiErr.IsUnauthorized() {
		t.Errorf("status = %d, want 401", apiErr.StatusCode)
	}
}

func TestSearchValidation(t *testing.T) {
	t.Parallel()

	with := func(edit func(*tavily.SearchParams)) *tavily.SearchParams {
		p := searchParams("test")
		edit(p)
		return p
	}

	tests := []struct {
		name    string
		params  *tavily.SearchParams
		wantErr string
	}{
		{name: "nil params", params: nil, wantErr: "params must not be nil"},
		{name: "empty query", params: searchParams(""), wantErr: "query must not be empty"},
		{name: "whitespace only query", params: searchParams("   "), wantErr: "query must not be empty"},
		{
			name: "chunks_per_source without advanced",
			params: with(func(p *tavily.SearchParams) {
				p.ChunksPerSource = 2
				p.SearchDepth = tavily.SearchDepthBasic
			}),
			wantErr: "chunks_per_source is only available when search_depth is advanced",
		},
		{
			name: "chunks_per_source with advanced",
			params: with(func(p *tavily.SearchParams) {
				p.ChunksPerSource = 2
				p.SearchDepth = tavily.SearchDepthAdvanced
			}),
			wantErr: "",
		},
		{
			name:    "include_domains exceeds 300",
			params:  with(func(p *tavily.SearchParams) { p.IncludeDomains = make([]string, 301) }),
			wantErr: "include_domains exceeds maximum of 300",
		},
		{
			name:    "exclude_domains exceeds 150",
			params:  with(func(p *tavily.SearchParams) { p.ExcludeDomains = make([]string, 151) }),
			wantErr: "exclude_domains exceeds maximum of 150",
		},
		{
			name: "country with news topic",
			params: with(func(p *tavily.SearchParams) {
				p.Country = "us"
				p.Topic = tavily.TopicNews
			}),
			wantErr: "country filter is only available when topic is general",
		},
		{
			name: "country with finance topic",
			params: with(func(p *tavily.SearchParams) {
				p.Country = "US"
				p.Topic = tavily.TopicFinance
			}),
			wantErr: "country filter is only available when topic is general",
		},
		{
			name: "country with general topic",
			params: with(func(p *tavily.SearchParams) {
				p.Country = "US"
				p.Topic = tavily.TopicGeneral
			}),
			wantErr: "",
		},
		{
			name:    "country code is case-insensitive",
			params:  with(func(p *tavily.SearchParams) { p.Country = "CN" }),
			wantErr: "",
		},
		{
			name:    "invalid country",
			params:  with(func(p *tavily.SearchParams) { p.Country = "invalid" }),
			wantErr: "unsupported country",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := newClient(t, "tvly-test-key", func(w http.ResponseWriter, _ *http.Request) {
				if tt.wantErr != "" {
					t.Error("invalid params must be rejected before the request is sent")
				}
				writeJSON(t, w, `{"query":"","response_time":0,"results":[]}`)
			})

			_, err := client.Search(t.Context(), tt.params)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want substring %q", err.Error(), tt.wantErr)
			}
		})
	}
}

func TestJSONV2MarshalOmitZero(t *testing.T) {
	t.Parallel()

	explicitSearch := searchParams("go")
	explicitSearch.IncludeAnswer = new(tavily.IncludeAnswerBasic)
	explicitSearch.IncludeFavicon = new(false)

	explicitExtract := extractParams("https://example.com")
	explicitExtract.IncludeImages = new(false)

	cases := []struct {
		name  string
		value any
		want  string
	}{
		{name: "search_minimal", value: searchParams("go"), want: `{"query":"go"}`},
		{
			name:  "search_explicit_bool_ptr_preserved",
			value: explicitSearch,
			want:  `{"query":"go","include_answer":"basic","include_favicon":false}`,
		},
		{name: "extract_minimal", value: extractParams("https://example.com"), want: `{"urls":["https://example.com"]}`},
		{
			name:  "extract_explicit_bool_ptr_preserved",
			value: explicitExtract,
			want:  `{"urls":["https://example.com"],"include_images":false}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatalf("json.Marshal(%s): %v", tc.name, err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func BenchmarkSearch(b *testing.B) {
	server := httptest.NewTestServer(b, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := io.WriteString(w, `{"query": "test", "response_time": 0.5, "images": [], "results": []}`); err != nil {
			b.Error(err)
		}
	}))
	httpClient := server.Client() // 第一次调用 Client 才会填上 server.URL
	client := tavily.New("tvly-test-key", tavily.WithBaseURL(server.URL), tavily.WithHTTPClient(httpClient))
	ctx := b.Context()

	for b.Loop() {
		if _, err := client.Search(ctx, searchParams("benchmark test")); err != nil {
			b.Fatal(err)
		}
	}
}
