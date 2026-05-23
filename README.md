# MiniCrawl 🔥

A **self-hosted Firecrawl-compatible API** written in Go. Scrape, search, crawl, and map websites — turn any web page into clean, LLM-ready markdown with structured metadata.

## Features

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/v1/scrape` | POST | Convert any URL to markdown, HTML, metadata, or JSON |
| `/v1/search` | POST | Search the web with **built-in web search** (SearXNG sidecar) and optional full-page scraping |
| `/v1/crawl` | POST | Crawl a website up to a configurable depth and page limit |
| `/v1/map` | POST | Discover all URLs on a website (HTML links + sitemap.xml) |
| `/v1/batch-scrape` | POST | Scrape multiple URLs concurrently |

### ✨ Enhanced Output (v2)

MiniCrawl now returns **LLM-friendly structured JSON** with:

1. **TL;DR-first mode** — Every scrape returns `type`, `word_count`, and `sections[]` with heading summaries before the full content
2. **Token-budget-aware truncation** — When content exceeds ~4000 tokens, you get a clear truncation warning with remaining section names and sizes
3. **Search with citations** — Search results include `published_date`, `source`, `relevance_score`, plus `total_results` and `backend_used` at the top level
4. **Content chunks** — Long pages are split into ~4K-token chunks aligned to section boundaries

## Quick Start (Recommended)

Docker Compose is the recommended way to run MiniCrawl with built-in web search:

```bash
# Start MiniCrawl + SearXNG sidecar
docker compose up --build -d

# Check health
curl localhost:3000/health

# Search the web (built-in, no API keys needed)
curl -X POST localhost:3000/v1/search \
  -H "Content-Type: application/json" \
  -d '{"query":"golang web scraping","limit":3}'

# Scrape a URL
curl -X POST localhost:3000/v1/scrape \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com","formats":["markdown","metadata"]}'
```

Search works out of the box — MiniCrawl bundles **SearXNG** as an internal sidecar for zero-key meta-search across multiple engines (DuckDuckGo, Google, Startpage, Qwant, Mojeek, Brave, and more).

## Quick Start (without Docker)

For local development without Docker, MiniCrawl runs as a standalone binary with DuckDuckGo fallback:

```bash
# Build and run
go build -o minicrawl .
./minicrawl
```

```bash
# Search (uses DuckDuckGo by default)
curl -X POST localhost:3000/v1/search \
  -H "Content-Type: application/json" \
  -d '{"query":"golang web scraping","limit":3}'
```

To use the full search aggregation (SearXNG) without Docker, run SearXNG separately and point MiniCrawl to it:

```bash
# Point to an external SearXNG instance
SEARXNG_URL=http://localhost:8080 ./minicrawl

# Without SEARXNG_URL, MiniCrawl falls back to DuckDuckGo automatically
```

## Enhanced Output Examples

### Scrape — TL;DR first with sections

```json
{
  "success": true,
  "data": {
    "url": "https://go.dev/doc/go1.26",
    "type": "documentation",
    "word_count": 8500,
    "sections": [
      {"heading": "Language changes", "line_start": 42, "summary": "new() accepts expressions, self-referencing generics"},
      {"heading": "Runtime", "line_start": 120, "summary": "Green Tea GC now default, 10-40% improvement"}
    ],
    "content_chunks": [
      {"index": 0, "token_estimate": 950, "start_line": 1, "end_line": 41},
      {"index": 1, "token_estimate": 1100, "start_line": 42, "end_line": 119}
    ],
    "truncation": {
      "max_tokens": 4000,
      "total_tokens": 12000,
      "remaining_sections": [
        {"heading": "Pprof", "char_count": 3400},
        {"heading": "Ports", "char_count": 2100}
      ]
    },
    "markdown": "# Go 1.26 Release Notes\n\n...content up to 4000 tokens...\n\n⛔ Content truncated at ~4000 tokens (page has ~12000 total tokens)\n   Remaining sections: \"Pprof\" (3400 chars), \"Ports\" (2100 chars)\n",
    "metadata": {
      "title": "Go 1.26 Release Notes",
      "description": "The Go 1.26 release introduces...",
      "language": "en",
      "sourceURL": "https://go.dev/doc/go1.26",
      "statusCode": 200,
      "published": "2026-02-01",
      "siteName": "go.dev"
    }
  }
}
```

### Search — with citations and metadata

```json
{
  "success": true,
  "data": [
    {
      "title": "Go 1.26 Release Notes",
      "url": "https://go.dev/doc/go1.26",
      "content": "The Go 1.26 release notes introduce the Green Tea GC...",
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

**Response fields:**
| Field | Description |
|-------|-------------|
| `url` | The scraped URL |
| `markdown` | Clean markdown content (truncated if over ~4K tokens) |
| `type` | Page classification: `documentation`, `blog`, `api-ref`, `forum`, `landing`, `web` |
| `word_count` | Total word count of the markdown content |
| `sections[]` | Extracted headings with line numbers and summaries |
| `content_chunks[]` | Token-budget-aligned content segments |
| `truncation` | Present only when content exceeds 4000 tokens; lists remaining sections |
| `metadata.title` | Page title |
| `metadata.description` | Meta description or OG description |
| `metadata.published` | Published date (from meta tags) |
| `metadata.author` | Author (from meta tags) |
| `metadata.siteName` | Site name (from OG meta or URL host) |
| `metadata.language` | HTML lang attribute |

### POST /v1/search

**Request:**
```json
{
  "query": "latest AI news",
  "limit": 5,
  "scrape": true,
  "backend": "minicrawl-websearch"
}
```

**Backend options:**
| Value | Behavior |
|-------|----------|
| `"minicrawl-websearch"` | Default. Uses SearXNG (bundled sidecar) if `SEARXNG_URL` is set; falls back to DuckDuckGo |
| `"searxng"` | Compatibility alias — same as `"minicrawl-websearch"` |
| `"duckduckgo"` | Explicit fallback — skips SearXNG entirely, uses DuckDuckGo directly |
| `""` (unset) | Same as `"minicrawl-websearch"` |

**Response fields:**
| Field | Description |
|-------|-------------|
| `data[].title` | Result title |
| `data[].url` | Result URL |
| `data[].content` | Search snippet |
| `data[].highlight` | Highlighted snippet (DuckDuckGo) |
| `data[].published_date` | Estimated published date |
| `data[].source` | Source domain |
| `data[].relevance_score` | Position-based score (0.0–1.0) |
| `total_results` | Total results count |
| `backend_used` | Which search backend was used |

### POST /v1/crawl

**Request:**
```json
{
  "url": "https://docs.example.com",
  "limit": 20,
  "maxDepth": 3
}
```

### POST /v1/map

**Request:**
```json
{
  "url": "https://docs.example.com"
}
```

## Built-in Web Search (SearXNG Sidecar)

MiniCrawl bundles **SearXNG** as an internal sidecar container for zero-key meta-search. This is the default when using Docker Compose.

### How it works

1. **SearXNG** runs as `minicrawl-searxng` on the internal Compose network (port 8080, not exposed externally)
2. **MiniCrawl** (`minicrawl-api`) connects to `http://searxng:8080` via the `SEARXNG_URL` env var
3. When you call `POST /v1/search`, MiniCrawl queries SearXNG, normalizes results, optionally scrapes each result into markdown, and returns LLM-ready JSON
4. If SearXNG is unavailable, MiniCrawl **automatically falls back** to DuckDuckGo

### Curated search engines (zero-key, no setup required)

| Engine | Description |
|--------|-------------|
| DuckDuckGo | Privacy-focused web search |
| Google | General web search (rate-limited without API key) |
| Startpage | Privacy-focused, Google results |
| Qwant | European privacy search |
| Mojeek | Independent search index |
| Marginalia | Text-focused, independent search |
| Brave | Brave Search free tier |
| Wikipedia | General knowledge |

All engines are free and require no API keys. To add paid or private engines, edit `searxng/settings.yml` and re-run `docker compose up -d`.

### Customizing SearXNG

```bash
# Edit the SearXNG settings
nano searxng/settings.yml

# Restart to apply changes
docker compose restart searxng
```

### Without Docker

If you're running MiniCrawl as a standalone binary, you can point it to any SearXNG instance:

```bash
# Your own SearXNG instance
SEARXNG_URL=http://my-searxng:8080 ./minicrawl

# Or use a hosted instance
SEARXNG_URL=https://my-searxng.example.com ./minicrawl
```

Without `SEARXNG_URL`, MiniCrawl falls back to DuckDuckGo directly.

## Configuration

| Environment Variable | Default | Description |
|---------------------|---------|-------------|
| `PORT` | `3000` | Server port |
| `SEARXNG_URL` | (unset) | SearXNG instance URL for search. Falls back to DuckDuckGo if not set. |
| `SEARXNG_SECRET_KEY` | `changeme_...` | SearXNG secret key (set a strong random value in production) |
| `MINICRAWL_PORT` | `3000` | Host port mapping for Docker Compose |

## Docker

```bash
# Build and run with SearXNG sidecar (recommended)
docker compose up --build -d

# Run MiniCrawl standalone (no SearXNG)
docker build -t minicrawl .
docker run -d --name minicrawl -p 3000:3000 minicrawl:latest
```

## Requirements

- Go 1.21+ (for building from source)
- Docker & Docker Compose (for the recommended experience)
- Dependencies (via `go mod tidy`):
  - `github.com/go-chi/chi/v5` — HTTP router
  - `github.com/PuerkitoBio/goquery` — HTML parsing
  - `github.com/go-shiori/go-readability` — Main content extraction
  - `github.com/JohannesKaufmann/html-to-markdown/v2` — HTML → Markdown conversion
