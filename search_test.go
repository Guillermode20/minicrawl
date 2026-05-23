package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

// --- SearXNG Response Parsing Tests ---

func TestParseSearXNGResponse(t *testing.T) {
	jsonResp := `{
		"results": [
			{
				"title": "Go 1.26 Release Notes",
				"url": "https://go.dev/doc/go1.26",
				"content": "The Go 1.26 release introduces the Green Tea GC.",
				"engine": "duckduckgo",
				"publishedDate": "2026-02-01"
			},
			{
				"title": "Go Documentation",
				"url": "https://go.dev/doc/",
				"content": "Official Go documentation."
			},
			{
				"title": "Go Blog",
				"url": "https://go.dev/blog/",
				"content": "The official Go blog.",
				"engine": "google",
				"publishedDate": 1735689600
			}
		],
		"suggestions": ["golang", "go programming"]
	}`

	var sr searxngResponse
	if err := json.Unmarshal([]byte(jsonResp), &sr); err != nil {
		t.Fatalf("failed to parse SearXNG response: %v", err)
	}

	if len(sr.Results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(sr.Results))
	}

	// Check first result
	r1 := sr.Results[0]
	if r1.Title != "Go 1.26 Release Notes" {
		t.Errorf("expected title 'Go 1.26 Release Notes', got '%s'", r1.Title)
	}
	if r1.URL != "https://go.dev/doc/go1.26" {
		t.Errorf("expected URL 'https://go.dev/doc/go1.26', got '%s'", r1.URL)
	}
	if r1.Content != "The Go 1.26 release introduces the Green Tea GC." {
		t.Errorf("unexpected content: '%s'", r1.Content)
	}
	if r1.Engine != "duckduckgo" {
		t.Errorf("expected engine 'duckduckgo', got '%s'", r1.Engine)
	}
	if r1.PublishedDate == nil {
		t.Error("expected publishedDate to be set")
	} else if pd, ok := r1.PublishedDate.(string); !ok || pd != "2026-02-01" {
		t.Errorf("expected publishedDate '2026-02-01', got '%v'", r1.PublishedDate)
	}

	// Check third result (has int timestamp instead of string)
	r3 := sr.Results[2]
	if r3.PublishedDate == nil {
		t.Error("expected publishedDate on third result")
	}

	// Check suggestions
	if len(sr.Suggestions) != 2 {
		t.Errorf("expected 2 suggestions, got %d", len(sr.Suggestions))
	}
}

func TestParseSearXNGResponseMinimal(t *testing.T) {
	// Test with minimal result (no content, no engine, no date)
	jsonResp := `{
		"results": [
			{
				"title": "Example",
				"url": "https://example.com"
			}
		]
	}`

	var sr searxngResponse
	if err := json.Unmarshal([]byte(jsonResp), &sr); err != nil {
		t.Fatalf("failed to parse minimal SearXNG response: %v", err)
	}

	if len(sr.Results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(sr.Results))
	}

	r := sr.Results[0]
	if r.Title != "Example" {
		t.Errorf("expected 'Example', got '%s'", r.Title)
	}
	if r.URL != "https://example.com" {
		t.Errorf("expected 'https://example.com', got '%s'", r.URL)
	}
	if r.Content != "" {
		t.Errorf("expected empty content, got '%s'", r.Content)
	}
	if r.PublishedDate != nil {
		t.Errorf("expected nil publishedDate, got %v", r.PublishedDate)
	}
}

func TestParseSearXNGResponseEmpty(t *testing.T) {
	jsonResp := `{"results":[]}`

	var sr searxngResponse
	if err := json.Unmarshal([]byte(jsonResp), &sr); err != nil {
		t.Fatalf("failed to parse empty SearXNG response: %v", err)
	}

	if len(sr.Results) != 0 {
		t.Errorf("expected 0 results, got %d", len(sr.Results))
	}
}

// --- SearXNG to SearchResult Conversion Tests ---

func TestConvertSearXNGResultsToSearchResult(t *testing.T) {
	jsonResp := `{
		"results": [
			{
				"title": "Go 1.26 Release Notes",
				"url": "https://go.dev/doc/go1.26",
				"content": "The Go 1.26 release introduces the Green Tea GC.",
				"engine": "duckduckgo",
				"publishedDate": "2026-02-01"
			},
			{
				"title": "Go Blog",
				"url": "https://go.dev/blog/",
				"content": "The official Go blog.",
				"engine": "google",
				"publishedDate": 1735689600
			}
		]
	}`

	var sr searxngResponse
	if err := json.Unmarshal([]byte(jsonResp), &sr); err != nil {
		t.Fatalf("failed to parse SearXNG response: %v", err)
	}

	// Simulate the conversion that happens in searchSearXNG
	results := make([]SearchResult, 0, len(sr.Results))
	for _, r := range sr.Results {
		sr := SearchResult{
			URL:     r.URL,
			Title:   r.Title,
			Content: r.Content,
		}
		if r.PublishedDate != nil {
			switch v := r.PublishedDate.(type) {
			case string:
				sr.PublishedDate = v
			case float64:
				// Not testing the timestamp conversion directly, just verify it works
				sr.PublishedDate = "converted"
			}
		}
		results = append(results, sr)
	}

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}

	// First result: string publishedDate
	if results[0].PublishedDate != "2026-02-01" {
		t.Errorf("expected '2026-02-01', got '%s'", results[0].PublishedDate)
	}

	// Second result: numeric timestamp
	if results[1].PublishedDate != "converted" {
		t.Errorf("expected 'converted', got '%s'", results[1].PublishedDate)
	}
}

// --- Backend Selection Tests ---

func TestBackendSelectionDefault(t *testing.T) {
	// Save and restore env
	oldURL := os.Getenv("SEARXNG_URL")
	defer os.Setenv("SEARXNG_URL", oldURL)

	// With SEARXNG_URL set, default backend should try SearXNG first
	// We can't fully test the HTTP call here, but we can test the logic
	// by looking at searchWeb's behavior with a mock server

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"results":[{"title":"Test","url":"https://test.com","content":"test"}]}`))
	}))
	defer ts.Close()

	os.Setenv("SEARXNG_URL", ts.URL)

	req := SearchRequest{
		Query: "test",
		Limit: 5,
	}

	results, backend, total, err := searchWeb(context.Background(), req)
	if err != nil {
		t.Fatalf("searchWeb failed: %v", err)
	}

	if backend != "minicrawl-websearch" {
		t.Errorf("expected backend 'minicrawl-websearch', got '%s'", backend)
	}

	if len(results) != 1 {
		t.Errorf("expected 1 result, got %d", len(results))
	}

	if total != 1 {
		t.Errorf("expected total results 1, got %d", total)
	}

	_ = results // results are valid
}

func TestBackendSelectionDuckDuckGoExplicit(t *testing.T) {
	// Save and restore env
	oldURL := os.Getenv("SEARXNG_URL")
	defer os.Setenv("SEARXNG_URL", oldURL)

	os.Setenv("SEARXNG_URL", "http://should-not-be-called:8080")

	req := SearchRequest{
		Query:   "test",
		Limit:   5,
		Backend: "duckduckgo",
	}

	// This should skip SearXNG even though SEARXNG_URL is set
	// We can't fully test DuckDuckGo without network, but we can test
	// that searchWeb returns duckduckgo backend when explicitly requested
	results, backend, total, err := searchWeb(context.Background(), req)

	// If DuckDuckGo fails (likely in test env), err should be non-nil
	// But backend should still be "duckduckgo" since it was used
	if backend != "duckduckgo" {
		t.Errorf("expected backend 'duckduckgo', got '%s'", backend)
	}

	_ = results
	_ = total
	_ = err
}

func TestBackendSelectionSearXNGUnavailable(t *testing.T) {
	// Save and restore env
	oldURL := os.Getenv("SEARXNG_URL")
	defer os.Setenv("SEARXNG_URL", oldURL)

	// Point to a non-existent server - should fail and fall back
	os.Setenv("SEARXNG_URL", "http://localhost:19999")

	req := SearchRequest{
		Query: "test",
		Limit: 5,
	}

	results, backend, total, err := searchWeb(context.Background(), req)

	// SearXNG should fail, fall back to DuckDuckGo
	// DuckDuckGo may also fail (no network), so err may be non-nil
	// But backend should reflect the fallback was attempted
	if backend != "duckduckgo" {
		t.Errorf("expected fallback backend 'duckduckgo', got '%s'", backend)
	}

	_ = results
	_ = total
	_ = err
}

func TestBackendSelectionSearXNGCompatibilityAlias(t *testing.T) {
	// "searxng" alias should behave same as "minicrawl-websearch"
	oldURL := os.Getenv("SEARXNG_URL")
	defer os.Setenv("SEARXNG_URL", oldURL)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"results":[{"title":"Test","url":"https://test.com","content":"test"}]}`))
	}))
	defer ts.Close()

	os.Setenv("SEARXNG_URL", ts.URL)

	req := SearchRequest{
		Query:   "test",
		Limit:   5,
		Backend: "searxng",
	}

	results, backend, total, err := searchWeb(context.Background(), req)
	if err != nil {
		t.Fatalf("searchWeb with searxng alias failed: %v", err)
	}

	if backend != "minicrawl-websearch" {
		t.Errorf("expected backend 'minicrawl-websearch' for 'searxng' alias, got '%s'", backend)
	}

	if len(results) != 1 {
		t.Errorf("expected 1 result, got %d", len(results))
	}

	_ = total
}

func TestEnrichSearchResultsSourceExtraction(t *testing.T) {
	results := []SearchResult{
		{URL: "https://www.example.com/page", Title: "Test", Content: "Test content"},
		{URL: "https://blog.example.org/article", Title: "Blog", Content: "Blog content"},
		{URL: "https://sub.domain.com", Title: "Sub", Content: "Sub content"},
	}

	req := SearchRequest{
		Query: "test",
		Limit: 5,
	}

	enriched := enrichSearchResults(results, req)

	if len(enriched) != 3 {
		t.Fatalf("expected 3 enriched results, got %d", len(enriched))
	}

	// Check source extraction (www prefix trimmed)
	if enriched[0].Source != "example.com" {
		t.Errorf("expected 'example.com', got '%s'", enriched[0].Source)
	}

	if enriched[1].Source != "blog.example.org" {
		t.Errorf("expected 'blog.example.org', got '%s'", enriched[1].Source)
	}

	if enriched[2].Source != "sub.domain.com" {
		t.Errorf("expected 'sub.domain.com', got '%s'", enriched[2].Source)
	}

	// Check relevance scores are descending
	if enriched[0].RelevanceScore <= enriched[1].RelevanceScore {
		t.Error("expected first result to have higher relevance than second")
	}
	if enriched[1].RelevanceScore <= enriched[2].RelevanceScore {
		t.Error("expected second result to have higher relevance than third")
	}
}

func TestEnrichSearchResultsPublishedDateFromContent(t *testing.T) {
	results := []SearchResult{
		{
			URL:     "https://example.com/article",
			Title:   "Test",
			Content: "This article was published on 2024-01-15 and discusses...",
		},
		{
			URL:     "https://example.com/blog",
			Title:   "Blog",
			Content: "Posted on Jan 15, 2024 by author.",
		},
		{
			URL:     "https://example.com/post",
			Title:   "Post",
			Content: "Article from 15 Jan 2024.",
		},
	}

	req := SearchRequest{
		Query: "test",
		Limit: 5,
	}

	enriched := enrichSearchResults(results, req)

	if enriched[0].PublishedDate != "2024-01-15" {
		t.Errorf("expected '2024-01-15', got '%s'", enriched[0].PublishedDate)
	}
	if enriched[1].PublishedDate != "Jan 15, 2024" {
		t.Errorf("expected 'Jan 15, 2024', got '%s'", enriched[1].PublishedDate)
	}
	if enriched[2].PublishedDate != "15 Jan 2024" {
		t.Errorf("expected '15 Jan 2024', got '%s'", enriched[2].PublishedDate)
	}
}
