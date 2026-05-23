# MiniCrawl 🔍

**A self-hosted web scraping, search, crawling, and URL discovery API — powered by Go.**

MiniCrawl takes any web page and turns it into clean, LLM-ready markdown with structured metadata. It bundles optional built-in web search via SearXNG so you can search the web, scrape results, crawl sites, and map URLs — all from one API, with zero API keys required.

## At a Glance

```bash
# Start with built-in web search (recommended)
docker compose up --build -d

# Scrape a URL → clean markdown + metadata
curl -X POST localhost:3000/v1/scrape \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com"}'

# Search the web → structured results
curl -X POST localhost:3000/v1/search \
  -H "Content-Type: application/json" \
  -d '{"query":"golang web scraping","limit":5}'

# Crawl a website → array of pages with markdown
curl -X POST localhost:3000/v1/crawl \
  -H "Content-Type: application/json" \
  -d '{"url":"https://docs.example.com","limit":20,"maxDepth":3}'

# Discover all URLs on a site
curl -X POST localhost:3000/v1/map \
  -H "Content-Type: application/json" \
  -d '{"url":"https://docs.example.com"}'

# Scrape multiple URLs at once
curl -X POST localhost:3000/v1/batch-scrape \
  -H "Content-Type: application/json" \
  -d '{"urls":["https://example.com","https://example.org"]}'
```

## Features

| Endpoint | Method | What It Does |
|----------|--------|--------------|
| `/v1/scrape` | POST | Convert a URL to markdown, HTML, metadata, or JSON |
| `/v1/search` | POST | Search the web via SearXNG or DuckDuckGo, optionally scrape full pages |
| `/v1/crawl` | POST | Crawl a site with configurable depth, page limit, and concurrent workers |
| `/v1/map` | POST | Discover all URLs on a site (parses HTML + sitemap.xml) |
| `/v1/batch-scrape` | POST | Scrape up to 10 URLs concurrently in one call |
| `/health` | GET | Health check |

### LLM-Ready Output

Every scrape response includes **structured metadata** designed for LLM consumption:

- **`word_count`** — total word count of the markdown content
- **`type`** — automatic page classification (`documentation`, `blog`, `api-ref`, `forum`, `landing`, `web`)
- **`sections[]`** — extracted headings with line numbers and brief summaries
- **`content_chunks[]`** — content split into ~4K-token chunks aligned to section boundaries
- **`truncation`** — present when content exceeds ~4000 tokens; lists remaining sections with sizes
- **`metadata`** — title, description, language, published date, author, site name, status code

### Built-in Web Search (Docker Compose)

When run with Docker Compose, MiniCrawl bundles **SearXNG** as an internal sidecar — a meta-search engine that queries **multiple zero-key search engines** simultaneously and aggregates results.

- No API keys needed
- SearXNG runs on an internal network (not exposed publicly)
- MiniCrawl falls back to DuckDuckGo if SearXNG is unavailable
- Search results include `relevance_score`, `source` domain, `published_date`, and `total_results`
- Optionally scrape each result into full markdown (`"scrape": true`)

**Engines available out of the box:** DuckDuckGo, Google, Startpage, Qwant, Mojeek, Marginalia, Brave, Wikipedia.

### Standalone Binary (No Docker)

Without Docker, MiniCrawl runs as a single Go binary and uses DuckDuckGo as the search backend:

```bash
go build -o minicrawl .
./minicrawl
```

No dependencies to install. No databases to set up.

## Quick Start

### 1. Docker Compose (with built-in web search)

```bash
git clone https://github.com/your-org/minicrawl
cd minicrawl
docker compose up --build -d
curl localhost:3000/health
```

### 2. Standalone Binary

```bash
go build -o minicrawl .
./minicrawl

# In another terminal:
curl -X POST localhost:3000/v1/scrape \
  -H "Content-Type: application/json" \
  -d '{"url":"https://go.dev"}'
```

### 3. Pointing to an External SearXNG Instance

```bash
SEARXNG_URL=http://my-searxng:8080 ./minicrawl
```

Without `SEARXNG_URL`, search falls back to DuckDuckGo automatically.

## API Reference

### POST /v1/scrape

**Request:**
```json
{
  "url": "https://example.com",
  "formats": ["markdown", "html", "metadata", "json"],
  "onlyMainContent": true,
  "timeout": 30000,
  "skipTlsVerification": false
}
```

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `url` | string | required | The URL to scrape |
| `formats` | string[] | `["markdown"]` | Output formats: `markdown`, `html`, `metadata`, `json` |
| `onlyMainContent` | bool | `false` | Extract main article content only (uses readability) |
| `timeout` | int | `30000` | Timeout in milliseconds (max 60000) |
| `skipTlsVerification` | bool | `false` | Skip TLS certificate verification |

**Response:**
```json
{
  "success": true,
  "data": {
    "url": "https://go.dev/doc/go1.26",
    "markdown": "# Go 1.26 Release Notes\n\n...",
    "type": "documentation",
    "word_count": 8500,
    "sections": [
      {
        "heading": "Language changes",
        "line_start": 42,
        "summary": "new() accepts expressions, self-referencing generics"
      },
      {
        "heading": "Runtime",
        "line_start": 120,
        "summary": "Green Tea GC now default, 10-40% improvement"
      }
    ],
    "content_chunks": [
      {"index": 0, "token_estimate": 950, "content": "...", "start_line": 1, "end_line": 41},
      {"index": 1, "token_estimate": 1100, "content": "...", "start_line": 42, "end_line": 119}
    ],
    "truncation": {
      "max_tokens": 4000,
      "total_tokens": 12000,
      "remaining_sections": [
        {"heading": "Pprof", "char_count": 3400},
        {"heading": "Ports", "char_count": 2100}
      ]
    },
    "metadata": {
      "title": "Go 1.26 Release Notes",
      "description": "The Go 1.26 release introduces...",
      "language": "en",
      "sourceURL": "https://go.dev/doc/go1.26",
      "statusCode": 200,
      "published": "2026-02-01",
      "author": "The Go Team",
      "siteName": "go.dev"
    }
  }
}
```

When content exceeds ~4000 tokens:
- The `markdown` field is truncated with a note listing remaining sections
- The `truncation` object is populated with remaining section names and sizes
- The `content_chunks` array still contains all chunks (programmatic access to the full content)

### POST /v1/search

**Request:**
```json
{
  "query": "latest Go release",
  "limit": 5,
  "scrape": true,
  "backend": "minicrawl-websearch"
}
```

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `query` | string | required | Search query |
| `limit` | int | `5` | Max results (max 20) |
| `scrape` | bool | `false` | Scrape each result into full markdown |
| `backend` | string | `"minicrawl-websearch"` | Search backend to use |

**Backend options:**

| Value | Behavior |
|-------|----------|
| `"minicrawl-websearch"` | Default. Uses SearXNG if `SEARXNG_URL` is set; falls back to DuckDuckGo |
| `"searxng"` | Alias for `"minicrawl-websearch"` |
| `"duckduckgo"` | Uses DuckDuckGo directly, skips SearXNG entirely |

**Response:**
```json
{
  "success": true,
  "data": [
    {
      "title": "Go 1.26 Release Notes",
      "url": "https://go.dev/doc/go1.26",
      "content": "The Go 1.26 release notes introduce the Green Tea GC...",
      "markdown": "# Go 1.26...",
      "highlight": "The Go 1.26 release introduces...",
      "published_date": "2026-02-01",
      "source": "go.dev",
      "relevance_score": 0.95
    }
  ],
  "total_results": 42,
  "backend_used": "minicrawl-websearch",
  "query": "latest Go release"
}
```

### POST /v1/crawl

**Request:**
```json
{
  "url": "https://docs.example.com",
  "limit": 20,
  "maxDepth": 3
}
```

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `url` | string | required | Starting URL |
| `limit` | int | `10` | Max pages to crawl |
| `maxDepth` | int | `2` | Max link depth to follow |

Crawls the site BFS-style with up to 5 concurrent workers. Only follows same-domain links. Skips binary file extensions (PDF, images, video, etc.).

**Response:**
```json
{
  "success": true,
  "data": [
    {
      "url": "https://docs.example.com",
      "markdown": "# Getting Started...",
      "title": "Documentation",
      "depth": 0
    },
    {
      "url": "https://docs.example.com/guide",
      "markdown": "# Guide...",
      "title": "User Guide",
      "depth": 1
    }
  ]
}
```

### POST /v1/map

**Request:**
```json
{
  "url": "https://docs.example.com"
}
```

Discovers all URLs on a site by:
1. Parsing all `<a href>` links on the page (same-domain, HTML pages only)
2. Checking `sitemap.xml` (including gzipped sitemaps and sitemap indexes)
3. Merging and deduplicating results

**Response:**
```json
{
  "success": true,
  "data": [
    "https://docs.example.com/",
    "https://docs.example.com/guide",
    "https://docs.example.com/api"
  ]
}
```

### POST /v1/batch-scrape

**Request:**
```json
{
  "urls": ["https://example.com", "https://example.org"],
  "formats": ["markdown"]
}
```

Scrapes all URLs concurrently (up to 10 at a time). Results are returned in the order they complete, not the order of input.

**Response:**
```json
{
  "success": true,
  "total": 2,
  "data": [
    {"url": "https://example.com", "markdown": "...", "metadata": {...}},
    {"url": "https://example.org", "markdown": "...", "metadata": {...}}
  ]
}
```

## Configuration

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `3000` | Server port |
| `SEARXNG_URL` | (unset) | SearXNG instance URL. When set, `/v1/search` uses SearXNG. When unset, falls back to DuckDuckGo. |
| `SEARXNG_SECRET_KEY` | `changeme_...` | SearXNG secret key (set a strong random value in production) |
| `MINICRAWL_PORT` | `3000` | Host port mapping in Docker Compose |

### Docker

```bash
# With SearXNG sidecar (recommended)
docker compose up --build -d

# Standalone (no SearXNG)
docker build -t minicrawl .
docker run -d --name minicrawl -p 3000:3000 minicrawl:latest
```

### Customizing SearXNG

Edit `searxng/settings.yml` to add or remove search engines, then restart:

```bash
docker compose restart searxng
```

## How It Works

```
┌─────────────┐     POST /v1/scrape     ┌──────────────────┐
│   Your App  │ ──────────────────────► │   MiniCrawl API  │
│   / CLI     │                         │   (port 3000)    │
│   / Agent   │ ◄────────────────────── │                  │
└─────────────┘     JSON response       └──────┬───────┬───┘
                                               │       │
                                    ┌──────────┘       └──────────┐
                                    ▼                           ▼
                           ┌─────────────────┐         ┌─────────────────┐
                           │  Web Pages /    │         │  SearXNG/DDG    │
                           │  Sites          │         │  (search only)  │
                           └─────────────────┘         └─────────────────┘
```

### Scraping Pipeline

1. **Fetch** — HTTP GET with realistic browser headers to avoid blocking, 10MB body limit
2. **Parse** — goquery extracts metadata (title, description, language, dates, author, OG tags, JSON-LD)
3. **Extract** — go-readability pulls the main article content (when `onlyMainContent: true`)
4. **Convert** — html-to-markdown converts HTML to clean markdown
5. **Enrich** — add sections (heading + summary), content chunks, page type classification, truncation info
6. **Format** — return requested output formats (markdown, HTML, metadata, JSON)

### Search Pipeline

1. **Route** — choose SearXNG or DuckDuckGo based on config/`backend` parameter
2. **Query** — send search request to the chosen backend
3. **Normalize** — convert results to a uniform format with source, relevance score, and published date
4. **Scrape** — (optional) scrape each result URL into full markdown
5. **Return** — structured JSON with `total_results` and `backend_used`

### Crawl Pipeline

1. **Start** — begin at the root URL, depth 0
2. **Fetch & convert** — scrape each page to markdown with title
3. **Discover** — extract all same-domain HTML links
4. **Queue** — add discovered URLs to the BFS queue with incremented depth
5. **Repeat** — up to `limit` pages and `maxDepth` depth, with 5 concurrent workers

## Concurrency & Rate Limiting

| Limit | Value | Behavior |
|-------|-------|----------|
| Max concurrent requests | 20 | Returns HTTP 429 "too many concurrent requests" when exceeded |
| Max concurrent scrapes | 10 (batch-scrape) | Workers for batch operations |
| Max concurrent crawls | 5 | Workers for crawl operations |
| Body size limit | 10 MB | Per request (scrape, crawl) |
| Request timeout | Configurable (default 30s) | Per scrape request, max 60s |

## Requirements

- **Go 1.25+** (for building from source)
- **Docker & Docker Compose** (for the full experience with SearXNG)
- No external databases or services required

### Dependencies

| Library | Purpose |
|---------|---------|
| `github.com/go-chi/chi/v5` | HTTP router |
| `github.com/PuerkitoBio/goquery` | HTML parsing and DOM traversal |
| `github.com/go-shiori/go-readability` | Main content extraction (article/mode) |
| `github.com/JohannesKaufmann/html-to-markdown/v2` | HTML → Markdown conversion |

## Roadmap

- [x] Scrape any URL → markdown with metadata
- [x] Web search via SearXNG or DuckDuckGo
- [x] Crawl websites with depth/page limits
- [x] URL discovery (HTML links + sitemaps)
- [x] Batch scraping with concurrency
- [x] LLM-ready output (sections, tokens, truncation)
- [ ] Pagination support in search results
- [ ] Custom output templates
- [ ] Webhook/callback for long-running crawls
- [ ] Content diffing and change detection

## License

MIT
