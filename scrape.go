package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/go-shiori/go-readability"
)

var defaultTransport = &http.Transport{
	MaxIdleConns:        100,
	IdleConnTimeout:     90 * time.Second,
	DisableCompression:  false,
}

// scrapeURL fetches a URL and extracts content in the requested formats.
func scrapeURL(ctx context.Context, req ScrapeRequest) (*ScrapeData, error) {
	// Determine timeout duration
	timeout := time.Duration(req.Timeout) * time.Millisecond
	if req.Timeout <= 0 || req.Timeout > 60000 {
		timeout = 30 * time.Second
	}

	// Build HTTP client with proper timeout
	transport := defaultTransport
	if req.SkipTLSVerify {
		transport = &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		}
	}
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}

	// Validate URL
	parsedURL, err := url.ParseRequestURI(req.URL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		// Try adding https://
		parsedURL, err = url.ParseRequestURI("https://" + req.URL)
		if err != nil {
			return nil, fmt.Errorf("invalid URL: %s", req.URL)
		}
		req.URL = parsedURL.String()
	}

	// Fetch the page
	httpReq, err := http.NewRequestWithContext(ctx, "GET", req.URL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Realistic headers to avoid blocking
	httpReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36")
	httpReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	httpReq.Header.Set("Accept-Language", "en-US,en;q=0.9")

	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch URL: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 10*1024*1024)) // 10MB limit
	if err != nil {
		return nil, fmt.Errorf("failed to read body: %w", err)
	}
	bodyStr := string(bodyBytes)

	data := &ScrapeData{
		URL: req.URL,
		Metadata: &PageMetadata{
			SourceURL:  req.URL,
			StatusCode: resp.StatusCode,
		},
	}

	// Parse with goquery for metadata / link extraction
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(bodyStr))
	if err == nil {
		// Extract title
		data.Metadata.Title = strings.TrimSpace(doc.Find("title").First().Text())

		// Extract description
		desc, _ := doc.Find("meta[name=description]").First().Attr("content")
		if desc == "" {
			desc, _ = doc.Find("meta[property=og:description]").First().Attr("content")
		}
		data.Metadata.Description = strings.TrimSpace(desc)

		// Extract language
		lang, _ := doc.Find("html").First().Attr("lang")
		data.Metadata.Language = lang

		// Extract published date
		pubDate, _ := doc.Find("meta[name=date]").First().Attr("content")
		if pubDate == "" {
			pubDate, _ = doc.Find("meta[property=article:published_time]").First().Attr("content")
		}
		if pubDate == "" {
			pubDate, _ = doc.Find("meta[name=pubdate]").First().Attr("content")
		}
		if pubDate == "" {
			pubDate, _ = doc.Find("time").First().Attr("datetime")
		}
		data.Metadata.Published = strings.TrimSpace(pubDate)

		// Extract author
		author, _ := doc.Find("meta[name=author]").First().Attr("content")
		if author == "" {
			author, _ = doc.Find("meta[property=article:author]").First().Attr("content")
		}
		if author == "" {
			author = strings.TrimSpace(doc.Find(".author, .byline, [rel=author]").First().Text())
		}
		data.Metadata.Author = author

		// Extract site name
		siteName, _ := doc.Find("meta[property=og:site_name]").First().Attr("content")
		if siteName == "" {
			// Try from URL
			if parsed, err := url.Parse(req.URL); err == nil {
				siteName = parsed.Host
			}
		}
		data.Metadata.SiteName = siteName
	}

	// Return requested formats
	for _, f := range req.Formats {
		switch f {
		case "markdown":
			md, err := htmlToMarkdown(bodyStr, req.URL, req.OnlyMainContent)
			if err == nil {
				data.Markdown = md
			}
		case "html":
			if req.OnlyMainContent {
				// Use readability to get main content HTML
				readabilityURL, _ := url.Parse(req.URL)
				article, err := readability.FromReader(strings.NewReader(bodyStr), readabilityURL)
				if err == nil {
					data.HTML = article.Content
				} else {
					data.HTML = bodyStr
				}
			} else {
				data.HTML = bodyStr
			}
		case "metadata":
			// Already filled above
		case "json":
			// Try to extract structured data from the page
			jsonData := extractStructuredData(doc, data.Metadata)
			if jsonData != nil {
				data.JSON = jsonData
			}
		}
	}

	// Always include markdown if no specific format requested
	if data.Markdown == "" && data.HTML == "" && data.JSON == nil {
		md, err := htmlToMarkdown(bodyStr, req.URL, req.OnlyMainContent)
		if err == nil {
			data.Markdown = md
		}
	}

	return data, nil
}

// htmlToMarkdown converts HTML to clean markdown.
func htmlToMarkdown(htmlContent, pageURL string, onlyMainContent bool) (string, error) {
	input := htmlContent

	if onlyMainContent {
		// Use readability to extract the main article content
		parsedURL, err := url.Parse(pageURL)
		if err != nil {
			parsedURL = &url.URL{Host: "unknown"}
		}
		article, err := readability.FromReader(strings.NewReader(htmlContent), parsedURL)
		if err == nil {
			input = article.Content
		}
		// If readability fails, fall through with full HTML
	}

	// Convert to markdown
	markdown, err := htmltomarkdown.ConvertString(input)
	if err != nil {
		return "", fmt.Errorf("html-to-markdown conversion failed: %w", err)
	}

	// Clean up excessive whitespace
	markdown = strings.TrimSpace(markdown)

	return markdown, nil
}

// enrichScrapeData adds TL;DR-first metadata: sections, word_count, page type, content chunks, truncation info.
func enrichScrapeData(data *ScrapeData) {
	if data == nil {
		return
	}
	md := data.Markdown
	if md == "" {
		return
	}

	// Word count
	data.WordCount = len(strings.Fields(md))

	// Classify page type
	data.PageType = classifyPageType(md, data.Metadata)

	// Extract sections (headings with summaries)
	data.Sections = extractSections(md)

	// Build content chunks (~4000 tokens each ≈ 16000 chars)
	data.ContentChunks = buildContentChunks(md, 16000)

	// Truncation info (if markdown is very long)
	const maxTokens int = 4000
	estimatedTokens := len(md) / 4
	if estimatedTokens > maxTokens {
		trunc := &TruncationInfo{
			MaxTokens:   maxTokens,
			TotalTokens: estimatedTokens,
		}
		// Determine which sections are beyond the budget
		charsSoFar := 0
		charsBudget := maxTokens * 4
		sectionsRemaining := 0
		for _, sec := range data.Sections {
			// Estimate section char range from line_start to next section (or end)
			lines := strings.Split(md, "\n")
			sectionEnd := len(lines)
			for j := 1; j < len(data.Sections); j++ {
				if data.Sections[j].LineStart > sec.LineStart {
					sectionEnd = data.Sections[j].LineStart - 1
					break
				}
			}
			sectionText := strings.Join(lines[sec.LineStart-1:minInt(sectionEnd, len(lines))], "\n")
			sectionLen := len(sectionText)

			if charsSoFar+sectionLen > charsBudget && sectionsRemaining == 0 {
				sectionsRemaining = 1
			}
			if sectionsRemaining > 0 {
				trunc.RemainingSections = append(trunc.RemainingSections, SectionSummary{
					Heading:   sec.Heading,
					CharCount: sectionLen,
				})
			}
			if sectionsRemaining == 0 {
				charsSoFar += sectionLen
			}
		}
		data.Truncation = trunc

		// Truncate the markdown to the token budget
		if len(md) > charsBudget {
			data.Markdown = md[:charsBudget] + fmt.Sprintf("\n\n⛔ Content truncated at ~%d tokens (page has ~%d total tokens)\n", maxTokens, estimatedTokens)
			if len(trunc.RemainingSections) > 0 {
				data.Markdown += "   Remaining sections: "
				for i, rs := range trunc.RemainingSections {
					if i > 0 {
						data.Markdown += ", "
					}
					data.Markdown += fmt.Sprintf("\"%s\" (%d chars)", rs.Heading, rs.CharCount)
				}
				data.Markdown += "\n"
			}
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// classifyPageType determines the type of page based on content + metadata.
func classifyPageType(markdown string, meta *PageMetadata) string {
	if meta == nil {
		return "web"
	}
	title := strings.ToLower(meta.Title)
	desc := strings.ToLower(meta.Description)
	mdLower := strings.ToLower(markdown)

	// API reference patterns
	apiPatterns := []string{"api reference", "api docs", "api documentation", "endpoint", "rest api", "/api/", "swagger", "openapi"}
	for _, p := range apiPatterns {
		if strings.Contains(title, p) || strings.Contains(desc, p) || strings.Contains(mdLower, p) {
			return "api-ref"
		}
	}

	// Documentation patterns
	docPatterns := []string{"documentation", "docs", "guide", "tutorial", "how to", "getting started", "reference"}
	for _, p := range docPatterns {
		if strings.Contains(title, p) || strings.Contains(desc, p) {
			return "documentation"
		}
	}

	// Blog patterns
	blogPatterns := []string{"blog", "article", "news", "post"}
	for _, p := range blogPatterns {
		if strings.Contains(title, p) || strings.Contains(desc, p) {
			return "blog"
		}
	}

	// Forum patterns
	forumPatterns := []string{"forum", "discussion", "community", "stackoverflow", "reddit", "question"}
	for _, p := range forumPatterns {
		if strings.Contains(title, p) || strings.Contains(desc, p) {
			return "forum"
		}
	}

	// Landing page (short content, no clear type)
	if len(strings.Fields(markdown)) < 100 {
		return "landing"
	}

	return "web"
}

// extractSections parses markdown headings and creates summaries.
func extractSections(markdown string) []PageSection {
	lines := strings.Split(markdown, "\n")
	var sections []PageSection
	currentHeading := "(top)"
	currentStart := 1
	currentLines := []string{}

	flushSection := func() {
		if len(currentLines) > 0 {
			summary := generateSummary(strings.Join(currentLines, " "))
			sections = append(sections, PageSection{
				Heading:   currentHeading,
				LineStart: currentStart,
				Summary:   summary,
			})
		}
	}

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			flushSection()
			currentHeading = strings.TrimLeft(trimmed, "# ")
			currentStart = i + 1
			currentLines = []string{}
		} else {
			currentLines = append(currentLines, trimmed)
		}
	}
	flushSection()

	return sections
}

// generateSummary produces a brief summary of a section's text.
func generateSummary(text string) string {
	// Take first ~120 chars as summary
	cleaned := strings.TrimSpace(text)
	if cleaned == "" {
		return ""
	}
	runes := []rune(cleaned)
	if len(runes) > 120 {
		// Try to break at a sentence boundary
		breakAt := 0
		for i := 100; i < 120 && i < len(runes); i++ {
			if runes[i] == '.' || runes[i] == '!' || runes[i] == '?' {
				breakAt = i + 1
				break
			}
		}
		if breakAt > 0 {
			return string(runes[:breakAt])
		}
		return string(runes[:120]) + "..."
	}
	return cleaned
}

// buildContentChunks splits markdown into chunks of approximately maxChars each, aligned to section boundaries.
func buildContentChunks(markdown string, maxChars int) []ContentChunk {
	lines := strings.Split(markdown, "\n")
	var chunks []ContentChunk
	currentChunk := strings.Builder{}
	currentStart := 1
	currentSize := 0
	chunkIndex := 0

	flushChunk := func(endLine int) {
		content := currentChunk.String()
		if content == "" {
			return
		}
		chunks = append(chunks, ContentChunk{
			Index:     chunkIndex,
			TokenEst:  len(content) / 4,
			Content:   content,
			StartLine: currentStart,
			EndLine:   endLine,
		})
		chunkIndex++
		currentChunk.Reset()
		currentSize = 0
		currentStart = endLine + 1
	}

	for i, line := range lines {
		lineLen := len(line) + 1 // +1 for newline

		// If adding this line would exceed maxChars and we already have content, flush
		if currentSize+lineLen > maxChars && currentSize > 0 {
			// End chunk before this line (headings naturally start the next chunk)
			flushChunk(i)
		}

		currentChunk.WriteString(line)
		currentChunk.WriteString("\n")
		currentSize += lineLen
	}

	// Flush remaining
	if currentSize > 0 {
		flushChunk(len(lines))
	}

	return chunks
}

// extractStructuredData tries to pull JSON-LD and meta data from a page.
func extractStructuredData(doc *goquery.Document, meta *PageMetadata) interface{} {
	// Try JSON-LD first
	var jsonLD interface{}
	doc.Find("script[type='application/ld+json']").EachWithBreak(func(i int, s *goquery.Selection) bool {
		content := strings.TrimSpace(s.Text())
		if content != "" {
			var parsed interface{}
			if err := json.Unmarshal([]byte(content), &parsed); err == nil {
				jsonLD = parsed
				return false // stop at first valid JSON-LD
			}
		}
		return true // continue
	})

	if jsonLD != nil {
		return jsonLD
	}

	// Fallback: build a basic structure from meta tags
	structured := map[string]interface{}{
		"title":       meta.Title,
		"description": meta.Description,
		"url":         meta.SourceURL,
	}

	// Try Open Graph
	if doc != nil {
		og := map[string]string{}
		doc.Find("meta[property^='og:']").Each(func(i int, s *goquery.Selection) {
			prop, _ := s.Attr("property")
			content, _ := s.Attr("content")
			if prop != "" && content != "" {
				og[strings.TrimPrefix(prop, "og:")] = content
			}
		})
		if len(og) > 0 {
			structured["openGraph"] = og
		}
	}

	return structured
}

// extractLinks returns all same-domain links from a page.
func extractLinks(doc *goquery.Document, baseURL string) []string {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil
	}

	seen := map[string]bool{}
	var links []string

	doc.Find("a[href]").Each(func(i int, s *goquery.Selection) {
		href, exists := s.Attr("href")
		if !exists || href == "" || href == "#" || href == "/" {
			return
		}

		link, err := url.Parse(href)
		if err != nil {
			return
		}

		// Resolve relative URLs
		resolved := base.ResolveReference(link)

		// Only keep same-domain links (http/https)
		if resolved.Host != base.Host {
			return
		}
		if resolved.Scheme != "http" && resolved.Scheme != "https" {
			return
		}

		// Deduplicate
		normalized := resolved.String()
		// Remove fragment
		if hashIdx := strings.Index(normalized, "#"); hashIdx != -1 {
			normalized = normalized[:hashIdx]
		}
		if normalized == "" || seen[normalized] {
			return
		}

		// Skip non-HTML extensions
		skipExts := []string{".pdf", ".jpg", ".jpeg", ".png", ".gif", ".svg", ".webp",
			".mp4", ".mp3", ".zip", ".tar", ".gz", ".exe", ".dmg", ".iso"}
		lower := strings.ToLower(normalized)
		for _, ext := range skipExts {
			if strings.HasSuffix(lower, ext) {
				return
			}
		}

		seen[normalized] = true
		links = append(links, normalized)
	})

	return links
}
