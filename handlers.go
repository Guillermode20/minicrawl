package main

import (
	"context"
	"encoding/json"
	"net/http"
)

// --- Request / Response types ---

type ScrapeRequest struct {
	URL              string   `json:"url"`
	Formats          []string `json:"formats"` // "markdown", "html", "metadata", "json"
	OnlyMainContent  bool     `json:"onlyMainContent"`
	Timeout          int      `json:"timeout"`
	SkipTLSVerify    bool     `json:"skipTlsVerification"`
}

type ScrapeResponse struct {
	Success bool        `json:"success"`
	Data    ScrapeData  `json:"data,omitempty"`
	Error   string      `json:"error,omitempty"`
}

type ScrapeData struct {
	Markdown      string             `json:"markdown,omitempty"`
	HTML          string             `json:"html,omitempty"`
	Metadata      *PageMetadata      `json:"metadata,omitempty"`
	JSON          interface{}        `json:"json,omitempty"`
	URL           string             `json:"url"`
	PageType      string             `json:"type,omitempty"`
	WordCount     int                `json:"word_count,omitempty"`
	Sections      []PageSection      `json:"sections,omitempty"`
	ContentChunks []ContentChunk     `json:"content_chunks,omitempty"`
	Truncation    *TruncationInfo    `json:"truncation,omitempty"`
}

type PageSection struct {
	Heading   string `json:"heading"`
	LineStart int    `json:"line_start"`
	Summary   string `json:"summary"`
}

type ContentChunk struct {
	Index     int    `json:"index"`
	TokenEst  int    `json:"token_estimate"`
	Content   string `json:"content"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
}

type TruncationInfo struct {
	MaxTokens         int              `json:"max_tokens"`
	TotalTokens       int              `json:"total_tokens"`
	RemainingSections []SectionSummary `json:"remaining_sections"`
}

type SectionSummary struct {
	Heading   string `json:"heading"`
	CharCount int    `json:"char_count"`
}

type PageMetadata struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Language    string `json:"language"`
	SourceURL   string `json:"sourceURL"`
	StatusCode  int    `json:"statusCode"`
	Published   string `json:"published,omitempty"`
	Author      string `json:"author,omitempty"`
	SiteName    string `json:"siteName,omitempty"`
}

type SearchRequest struct {
	Query   string `json:"query"`
	Limit   int    `json:"limit"`
	Scrape  bool   `json:"scrape"`
	Backend string `json:"backend,omitempty"` // "minicrawl-websearch" (default), "duckduckgo" (fallback), "searxng" (alias)
}

type SearchResponse struct {
	Success      bool            `json:"success"`
	Data         []SearchResult  `json:"data,omitempty"`
	Error        string          `json:"error,omitempty"`
	TotalResults int             `json:"total_results,omitempty"`
	BackendUsed  string          `json:"backend_used,omitempty"`
	Query        string          `json:"query,omitempty"`
}

type SearchResult struct {
	URL            string  `json:"url"`
	Title          string  `json:"title"`
	Markdown       string  `json:"markdown,omitempty"`
	Content        string  `json:"content,omitempty"`
	Highlight      string  `json:"highlight,omitempty"`
	PublishedDate  string  `json:"published_date,omitempty"`
	Source         string  `json:"source,omitempty"`
	RelevanceScore float64 `json:"relevance_score,omitempty"`
}

type CrawlRequest struct {
	URL       string `json:"url"`
	Limit     int    `json:"limit"`
	MaxDepth  int    `json:"maxDepth"`
}

type CrawlResponse struct {
	Success bool          `json:"success"`
	Data    []CrawlPage   `json:"data,omitempty"`
	Error   string        `json:"error,omitempty"`
}

type CrawlPage struct {
	URL      string `json:"url"`
	Markdown string `json:"markdown"`
	Title    string `json:"title"`
	Depth    int    `json:"depth"`
}

type MapRequest struct {
	URL string `json:"url"`
}

type MapResponse struct {
	Success bool     `json:"success"`
	Data    []string `json:"data,omitempty"`
	Error   string   `json:"error,omitempty"`
}

type BatchScrapeRequest struct {
	URLs    []string `json:"urls"`
	Formats []string `json:"formats"`
}

type BatchScrapeResponse struct {
	Success bool          `json:"success"`
	Data    []ScrapeData  `json:"data,omitempty"`
	Error   string        `json:"error,omitempty"`
	Total   int           `json:"total"`
}

// --- HTTP Handlers ---

func handleScrape(w http.ResponseWriter, r *http.Request) {
	var req ScrapeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON: "+err.Error())
		return
	}
	if req.URL == "" {
		jsonError(w, http.StatusBadRequest, "url is required")
		return
	}
	if req.Timeout <= 0 || req.Timeout > 60000 {
		req.Timeout = 30000
	}
	if len(req.Formats) == 0 {
		req.Formats = []string{"markdown"}
	}

	data, err := scrapeURL(r.Context(), req)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Always compute sections, word_count, type (TL;DR enrichment)
	enrichScrapeData(data)

	writeJSON(w, http.StatusOK, ScrapeResponse{Success: true, Data: *data})
}

func handleSearch(w http.ResponseWriter, r *http.Request) {
	var req SearchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON: "+err.Error())
		return
	}
	if req.Query == "" {
		jsonError(w, http.StatusBadRequest, "query is required")
		return
	}
	if req.Limit <= 0 {
		req.Limit = 5
	}

	results, backend, total, err := searchWeb(r.Context(), req)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, SearchResponse{
		Success:      true,
		Data:         results,
		TotalResults: total,
		BackendUsed:  backend,
		Query:        req.Query,
	})
}

func handleCrawl(w http.ResponseWriter, r *http.Request) {
	var req CrawlRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON: "+err.Error())
		return
	}
	if req.URL == "" {
		jsonError(w, http.StatusBadRequest, "url is required")
		return
	}
	if req.Limit <= 0 {
		req.Limit = 10
	}
	if req.MaxDepth <= 0 {
		req.MaxDepth = 2
	}

	pages, err := crawlSite(r.Context(), req)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, CrawlResponse{Success: true, Data: pages})
}

func handleMap(w http.ResponseWriter, r *http.Request) {
	var req MapRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON: "+err.Error())
		return
	}
	if req.URL == "" {
		jsonError(w, http.StatusBadRequest, "url is required")
		return
	}

	urls, err := mapSite(r.Context(), req.URL)
	if err != nil {
		jsonError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, MapResponse{Success: true, Data: urls})
}

func handleBatchScrape(w http.ResponseWriter, r *http.Request) {
	var req BatchScrapeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, http.StatusBadRequest, "Invalid JSON: "+err.Error())
		return
	}
	if len(req.URLs) == 0 {
		jsonError(w, http.StatusBadRequest, "urls is required")
		return
	}
	if len(req.Formats) == 0 {
		req.Formats = []string{"markdown"}
	}

	// Launch concurrent scrapes with a worker limit
	type result struct {
		data *ScrapeData
		err  error
	}
	sem := make(chan struct{}, 10)
	ch := make(chan result, len(req.URLs))

	ctx := r.Context()
	for _, u := range req.URLs {
		go func(ctx context.Context, url string) {
			sem <- struct{}{}
			defer func() { <-sem }()
			data, err := scrapeURL(ctx, ScrapeRequest{URL: url, Formats: req.Formats, Timeout: 30000})
			if err == nil && data != nil {
				enrichScrapeData(data)
			}
			ch <- result{data, err}
		}(ctx, u)
	}

	results := make([]ScrapeData, 0, len(req.URLs))
	totalScraped := 0
	for i := 0; i < len(req.URLs); i++ {
		res := <-ch
		if res.err == nil && res.data != nil {
			results = append(results, *res.data)
			totalScraped++
		}
	}

	writeJSON(w, http.StatusOK, BatchScrapeResponse{Success: true, Data: results, Total: totalScraped})
}

// --- Helpers ---

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, status int, msg string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": false,
		"error":   msg,
	})
}

// --- Concurrency / Rate Limiting ---

var concurrencyLimiter = make(chan struct{}, 20)

func rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case concurrencyLimiter <- struct{}{}:
			defer func() { <-concurrencyLimiter }()
			next.ServeHTTP(w, r)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"success": false,
				"error":   "too many concurrent requests (limit: 20)",
			})
		}
	})
}
