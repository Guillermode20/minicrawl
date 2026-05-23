package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// searchWeb performs search using the built-in web search (SearXNG sidecar)
// or falls back to DuckDuckGo lite. Returns results, backend name, total results
// estimate, and error.
//
// Backend selection:
//   - "minicrawl-websearch" (default, or unset) — uses SearXNG if SEARXNG_URL is set,
//     falls back to DuckDuckGo on error or if SEARXNG_URL is unset
//   - "duckduckgo" — skips SearXNG entirely, uses DuckDuckGo directly
//   - "searxng" — compatibility alias, same as "minicrawl-websearch"
func searchWeb(ctx context.Context, req SearchRequest) ([]SearchResult, string, int, error) {
	searxngURL := os.Getenv("SEARXNG_URL")

	// Resolve backend: "searxng" is a compatibility alias for "minicrawl-websearch"
	if req.Backend == "duckduckgo" {
		searxngURL = ""
	}

	// Intentionally try SearXNG for empty/unset, "minicrawl-websearch", or "searxng"
	if searxngURL != "" {
		results, total, err := searchSearXNG(ctx, searxngURL, req)
		if err == nil {
			return enrichSearchResults(results, req), "minicrawl-websearch", total, nil
		}
		// Log the failure for debugging, then fall through to DuckDuckGo
	}

	results, total, err := searchDuckDuckGo(ctx, req)
	return enrichSearchResults(results, req), "duckduckgo", total, err
}

// enrichSearchResults adds source, relevance_score, and published_date to results.
func enrichSearchResults(results []SearchResult, req SearchRequest) []SearchResult {
	for i := range results {
		r := &results[i]

		// Extract source domain from URL
		if parsed, err := url.Parse(r.URL); err == nil {
			r.Source = parsed.Host
			// Clean www prefix
			r.Source = strings.TrimPrefix(r.Source, "www.")
		}

		// Relevance score based on position (1.0 down to 0.1)
		r.RelevanceScore = 1.0 - (float64(i) * 0.9 / float64(len(results)))

		// Try to extract published date from markdown/content if scraped
		if r.Markdown != "" && r.PublishedDate == "" {
			r.PublishedDate = extractDateFromContent(r.Markdown)
		}
		if r.Content != "" && r.PublishedDate == "" {
			r.PublishedDate = extractDateFromContent(r.Content)
		}
	}
	return results
}

// datePatterns for extracting dates from content
var datePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(\d{4}-\d{2}-\d{2})`),                         // 2024-01-15
	regexp.MustCompile(`(\d{2}/\d{2}/\d{4})`),                       // 01/15/2024
	regexp.MustCompile(`(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)[a-z]* \d{1,2},? \d{4}`), // Jan 15, 2024
	regexp.MustCompile(`(\d{1,2} (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)[a-z]* \d{4})`), // 15 Jan 2024
}

func extractDateFromContent(content string) string {
	for _, pattern := range datePatterns {
		matches := pattern.FindString(content)
		if matches != "" {
			return matches
		}
	}
	return ""
}

// --- SearXNG Backend ---

type searxngResponse struct {
	Results     []searxngResult `json:"results"`
	Suggestions []string        `json:"suggestions,omitempty"`
}

type searxngResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
	Engine  string `json:"engine,omitempty"`
	// SearXNG sometimes includes these
	PublishedDate interface{} `json:"publishedDate,omitempty"`
}

func searchSearXNG(ctx context.Context, searxngURL string, req SearchRequest) ([]SearchResult, int, error) {
	apiURL := fmt.Sprintf("%s/search", strings.TrimRight(searxngURL, "/"))

	params := url.Values{}
	params.Set("q", req.Query)
	params.Set("format", "json")
	params.Set("language", "en")
	if req.Limit > 0 {
		params.Set("pageno", "1")
		params.Set("count", fmt.Sprintf("%d", req.Limit))
	}

	fullURL := apiURL + "?" + params.Encode()

	client := &http.Client{Timeout: 15 * time.Second}
	httpReq, err := http.NewRequestWithContext(ctx, "GET", fullURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to create SearXNG request: %w", err)
	}
	httpReq.Header.Set("User-Agent", "MiniCrawl/1.0")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, 0, fmt.Errorf("SearXNG request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, 0, fmt.Errorf("SearXNG returned %d: %s", resp.StatusCode, string(body))
	}

	var sr searxngResponse
	if err := json.NewDecoder(resp.Body).Decode(&sr); err != nil {
		return nil, 0, fmt.Errorf("failed to parse SearXNG response: %w", err)
	}

	totalResults := len(sr.Results)

	// Limit results
	maxResults := req.Limit
	if maxResults > len(sr.Results) {
		maxResults = len(sr.Results)
	}
	results := sr.Results[:maxResults]

	// Convert to our format
	out := make([]SearchResult, 0, len(results))
	for _, r := range results {
		sr := SearchResult{
			URL:     r.URL,
			Title:   r.Title,
			Content: r.Content,
		}

		// Try to extract published date from SearXNG
		if r.PublishedDate != nil {
			switch v := r.PublishedDate.(type) {
			case string:
				sr.PublishedDate = v
			case float64:
				// Unix timestamp
				t := time.Unix(int64(v), 0)
				sr.PublishedDate = t.Format("2006-01-02")
			}
		}

		// Optionally scrape the full content
		if req.Scrape && r.URL != "" {
			data, err := scrapeURL(ctx, ScrapeRequest{
				URL:     r.URL,
				Formats: []string{"markdown"},
				Timeout: 15000,
			})
			if err == nil && data.Markdown != "" {
				sr.Markdown = data.Markdown
			}
		}
		out = append(out, sr)
	}

	return out, totalResults, nil
}

// --- DuckDuckGo Lite Fallback ---

type ddgResult struct {
	URL     string
	Title   string
	Snippet string
}

func searchDuckDuckGo(ctx context.Context, req SearchRequest) ([]SearchResult, int, error) {
	// Use DuckDuckGo's lite HTML endpoint (no JS, easy to parse)
	form := url.Values{}
	form.Set("q", req.Query)

	client := &http.Client{Timeout: 10 * time.Second}
	httpReq, err := http.NewRequestWithContext(ctx, "POST", "https://lite.duckduckgo.com/lite/", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, fmt.Errorf("failed to create DuckDuckGo request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpReq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; MiniCrawl/1.0)")

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, 0, fmt.Errorf("DuckDuckGo request failed: %w", err)
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to parse DuckDuckGo results: %w", err)
	}

	var results []ddgResult
	doc.Find("tr[class^='result']").EachWithBreak(func(i int, row *goquery.Selection) bool {
		if len(results) >= req.Limit {
			return false
		}
		link := row.Find("a[href^='https://']").First()
		href, exists := link.Attr("href")
		if !exists || href == "" {
			return true
		}
		title := strings.TrimSpace(link.Text())
		snippet := strings.TrimSpace(row.Find("td.result-snippet").Text())

		results = append(results, ddgResult{
			URL:     href,
			Title:   title,
			Snippet: snippet,
		})
		return true
	})

	// If the lite page didn't give structured results, try the HTML version
	if len(results) == 0 {
		return searchDuckDuckGoHTML(ctx, req)
	}

	totalResults := len(results)
	out := make([]SearchResult, 0, len(results))
	for _, r := range results {
		sr := SearchResult{
			URL:       r.URL,
			Title:     r.Title,
			Highlight: r.Snippet,
		}
		if req.Scrape && r.URL != "" {
			data, err := scrapeURL(ctx, ScrapeRequest{
				URL:     r.URL,
				Formats: []string{"markdown"},
				Timeout: 15000,
			})
			if err == nil && data.Markdown != "" {
				sr.Markdown = data.Markdown
			}
		}
		out = append(out, sr)
	}

	return out, totalResults, nil
}

func searchDuckDuckGoHTML(ctx context.Context, req SearchRequest) ([]SearchResult, int, error) {
	// Fallback: use the regular DuckDuckGo HTML search
	searchURL := fmt.Sprintf("https://html.duckduckgo.com/html/?q=%s", url.QueryEscape(req.Query))

	client := &http.Client{Timeout: 10 * time.Second}
	httpReq, err := http.NewRequestWithContext(ctx, "GET", searchURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to create DDG HTML request: %w", err)
	}
	httpReq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; MiniCrawl/1.0)")

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, 0, fmt.Errorf("DDG HTML request failed: %w", err)
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to parse DDG HTML results: %w", err)
	}

	var results []SearchResult
	doc.Find("a.result__a").EachWithBreak(func(i int, s *goquery.Selection) bool {
		if len(results) >= req.Limit {
			return false
		}
		href, exists := s.Attr("href")
		if !exists {
			return true
		}
		// DDG wraps URLs in redirect
		parsed, err := url.Parse(href)
		if err == nil {
			if q := parsed.Query().Get("uddg"); q != "" {
				href = q
			} else if q := parsed.Query().Get("url"); q != "" {
				href = q
			}
		}

		title := strings.TrimSpace(s.Text())
		snippet := strings.TrimSpace(s.Parent().Parent().Find("a.result__snippet").Text())

		sr := SearchResult{
			URL:       href,
			Title:     title,
			Highlight: snippet,
		}

		if req.Scrape && href != "" {
			data, err := scrapeURL(ctx, ScrapeRequest{
				URL:     href,
				Formats: []string{"markdown"},
				Timeout: 15000,
			})
			if err == nil && data.Markdown != "" {
				sr.Markdown = data.Markdown
			}
		}
		results = append(results, sr)
		return true
	})

	return results, len(results), nil
}
