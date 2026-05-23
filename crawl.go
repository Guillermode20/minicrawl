package main

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
)

// crawlSite crawls a website starting from a given URL up to a limit and depth.
func crawlSite(ctx context.Context, req CrawlRequest) ([]CrawlPage, error) {
	baseURL, err := url.Parse(req.URL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if baseURL.Scheme == "" {
		baseURL.Scheme = "https"
	}
	if baseURL.Host == "" {
		return nil, fmt.Errorf("invalid URL: no host")
	}

	visited := sync.Map{}
	var pages []CrawlPage
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 5) // concurrency limit

	var crawl func(currentURL string, depth int)
	crawl = func(currentURL string, depth int) {
		defer wg.Done()

		if depth > req.MaxDepth {
			return
		}

		// Check if already visited (deduplicate)
		if _, loaded := visited.LoadOrStore(currentURL, true); loaded {
			return
		}

		// Check limit (inside lock to avoid data race)
		mu.Lock()
		pageCount := len(pages)
		mu.Unlock()
		if pageCount >= req.Limit {
			return
		}

		// Fetch and parse the page
		client := &http.Client{Timeout: 10 * time.Second}
		httpReq, err := http.NewRequestWithContext(ctx, "GET", currentURL, nil)
		if err != nil {
			return
		}
		httpReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")
		httpReq.Header.Set("Accept", "text/html")

		resp, err := client.Do(httpReq)
		if err != nil {
			return
		}
		defer resp.Body.Close()

		bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 5*1024*1024))
		if err != nil {
			return
		}
		bodyStr := string(bodyBytes)

		doc, err := goquery.NewDocumentFromReader(strings.NewReader(bodyStr))
		if err != nil {
			return
		}

		// Extract title
		title := strings.TrimSpace(doc.Find("title").First().Text())

		// Convert to markdown
		markdown, err := htmlToMarkdown(bodyStr, currentURL, true)
		if err != nil {
			markdown = ""
		}

		// Add to results
		mu.Lock()
		if len(pages) < req.Limit {
			pages = append(pages, CrawlPage{
				URL:      currentURL,
				Markdown: markdown,
				Title:    title,
				Depth:    depth,
			})
			mu.Unlock()
		} else {
			mu.Unlock()
			return
		}

		// Discover links for next depth
		if depth < req.MaxDepth {
			links := extractLinks(doc, currentURL)
			for _, link := range links {
				// Check limit (inside lock to avoid data race)
				mu.Lock()
				limitReached := len(pages) >= req.Limit
				mu.Unlock()
				if limitReached {
					return
				}

				wg.Add(1)
				sem <- struct{}{}
				go func(l string, d int) {
					defer func() { <-sem }()
					crawl(l, d)
				}(link, depth+1)
			}
		}
	}

	// Start crawling
	wg.Add(1)
	go crawl(req.URL, 0)
	wg.Wait()

	if len(pages) == 0 {
		return pages, fmt.Errorf("no pages crawled from %s", req.URL)
	}

	return pages, nil
}

// mapSite discovers all URLs on a website.
func mapSite(ctx context.Context, siteURL string) ([]string, error) {
	base, err := url.Parse(siteURL)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if base.Scheme == "" {
		base.Scheme = "https"
	}

	client := &http.Client{Timeout: 10 * time.Second}
	httpReq, err := http.NewRequestWithContext(ctx, "GET", siteURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	httpReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch URL: %w", err)
	}
	defer resp.Body.Close()

	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to parse HTML: %w", err)
	}

	links := extractLinks(doc, siteURL)

	// Also check sitemap.xml (and sitemap.xml.gz)
	sitemapURL := fmt.Sprintf("%s://%s/sitemap.xml", base.Scheme, base.Host)
	sitemapLinks, _ := fetchSitemapURLs(ctx, sitemapURL)
	if len(sitemapLinks) == 0 {
		// Try gzipped sitemap
		sitemapGzURL := sitemapURL + ".gz"
		sitemapLinks, _ = fetchSitemapURLs(ctx, sitemapGzURL)
	}

	// Merge
	seen := map[string]bool{}
	for _, l := range links {
		seen[l] = true
	}
	for _, l := range sitemapLinks {
		if !seen[l] {
			links = append(links, l)
			seen[l] = true
		}
	}

	if len(links) == 0 {
		return nil, fmt.Errorf("no URLs discovered on %s", siteURL)
	}

	return links, nil
}

// fetchSitemapURLs attempts to parse a sitemap.xml for URLs.
func fetchSitemapURLs(ctx context.Context, sitemapURL string) ([]string, error) {
	client := &http.Client{Timeout: 5 * time.Second}
	httpReq, err := http.NewRequestWithContext(ctx, "GET", sitemapURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("sitemap returned %d", resp.StatusCode)
	}

	// Handle gzip-compressed sitemaps (both .xml.gz extension and Content-Encoding: gzip)
	var reader io.Reader = resp.Body
	if strings.HasSuffix(sitemapURL, ".gz") || resp.Header.Get("Content-Encoding") == "gzip" {
		gr, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("failed to decompress gzip sitemap: %w", err)
		}
		defer gr.Close()
		reader = gr
	}

	doc, err := goquery.NewDocumentFromReader(reader)
	if err != nil {
		return nil, err
	}

	// Check if this is a sitemap index (contains <sitemap><loc>) rather than a URL set
	if doc.Find("sitemap > loc").Length() > 0 {
		// Sitemap index: recursively fetch child sitemaps
		var urls []string
		doc.Find("sitemap > loc").Each(func(i int, s *goquery.Selection) {
			childURL := strings.TrimSpace(s.Text())
			childURLs, err := fetchSitemapURLs(ctx, childURL)
			if err == nil {
				urls = append(urls, childURLs...)
			}
		})
		return urls, nil
	}

	// Regular sitemap: extract URLs from <url><loc> elements
	var urls []string
	doc.Find("loc").Each(func(i int, s *goquery.Selection) {
		urls = append(urls, strings.TrimSpace(s.Text()))
	})

	return urls, nil
}
