# Lightweight AI Metasearch — Implementation Plan

## 1. Goal

Build a lightweight local web application that works as an AI-powered metasearch engine.

The application must:

1. Accept a search query through a local web interface.
2. Send the query to several independent search engines in parallel.
3. Collect and normalize their results.
4. Remove duplicate and near-duplicate links.
5. Rank results using a balanced scoring system.
6. Select the best sources.
7. Fetch the most relevant pages.
8. Extract readable text from those pages.
9. Send the collected sources to one external AI model.
10. Generate a concise report with citations.
11. Display both the AI report and the normal ranked search results.

The application should be lightweight, fast and use minimal system resources.

---

# 2. Technology Stack

## Backend

Use:

* Go
* standard `net/http`
* goroutines for parallel requests
* `context` for timeouts and cancellation
* JSON for API communication

Go should be used because the application is primarily network-bound and should have low runtime overhead.

---

## Frontend

Use:

* HTML
* CSS
* vanilla JavaScript

Do not require a large frontend framework.

The frontend should be served directly by the Go server.

Use Go `embed` so the web assets can optionally be included directly in the executable.

---

# 3. Application Architecture

```text
                    USER
                      │
                      ▼
                WEB INTERFACE
                      │
                      ▼
                GET /api/search
                      │
                      ▼
             SEARCH ORCHESTRATOR
                      │
        ┌─────────────┼─────────────┐
        ▼             ▼             ▼
      Google         Bing        DuckDuckGo
        │             │             │
        ├─────────────┼─────────────┤
        ▼             ▼             ▼
      Brave         SearXNG
        │
        ▼
             NORMALIZATION
                    │
                    ▼
                 DEDUPE
                    │
                    ▼
             RESULT BALANCING
                    │
                    ▼
              FINAL RANKING
                    │
                    ▼
             TOP 8–10 SOURCES
                    │
                    ▼
            PARALLEL PAGE FETCH
                    │
                    ▼
             TEXT EXTRACTION
                    │
                    ▼
              ONE LLM REQUEST
                    │
                    ▼
             STRUCTURED REPORT
                    │
                    ▼
                  JSON
                    │
                    ▼
               WEB INTERFACE
```

---

# 4. Search Sources

The first version must support these search sources:

```text
DuckDuckGo   (HTML scraping, no API key)
Brave Search (HTML scraping, no API key — the paid Brave API is NOT used)
Mojeek       (HTML scraping, no API key)
Wikipedia    (keyless public API)
Google Custom Search (optional, requires API key + CX)
SearXNG      (optional, requires a self-hosted instance URL)
```

Bing is excluded: Microsoft retired the Bing Search API in August 2025.

Zero-configuration requirement: DuckDuckGo, Brave, Mojeek and Wikipedia must
return useful results out of the box, with no .env file at all.

These sources should be queried concurrently.

The application should not depend on every source being available.

For example:

```text
DuckDuckGo   OK
Brave        OK
Mojeek       OK
Wikipedia    OK
Google CSE   DISABLED (no keys)
SearXNG      ERROR
```

The search must still return results.

---

# 5. Search Source Configuration

Every search source should have its own configuration.

Example:

```env
GOOGLE_URL_SEARCH_KEY=   # optional
GOOGLE_CX=               # optional

SEARXNG_URL=             # optional

# DuckDuckGo, Brave, Mojeek and Wikipedia need no credentials
# and work with an empty .env.
```

Keys must never be sent to the browser.

The frontend only communicates with the local backend.

If a source requires credentials and they are not configured, mark that source as disabled.

---

# 6. Search Source Interface

Create a common internal interface:

```go
type SearchSource interface {
    Name() string
    Search(ctx context.Context, query string, limit int) ([]SearchResult, error)
}
```

Each search engine gets its own implementation.

Example:

```text
internal/search/
    source.go
    engine.go
    duckduckgo.go
    brave.go
    mojeek.go
    wikipedia.go
    google_cse.go
    searxng.go
```

The search engine orchestrator should run all enabled sources concurrently.

---

# 7. Search Result Model

Normalize every source into the same structure.

```go
type SearchResult struct {
    ID           string
    Source       string
    URL          string
    Title        string
    Snippet      string
    Domain       string
    Position     int
    PublishedAt  *time.Time

    RRFScore     float64
    QualityScore float64
    FreshnessScore float64
    AgreementScore float64
    DiversityScore float64
    FinalScore   float64

    SourceCount  int
    Sources      []string
}
```

The frontend does not need to receive every internal score.

Internal ranking information should stay on the backend unless debugging is enabled.

---

# 8. URL Normalization

Before ranking, normalize URLs.

Perform:

* lowercase hostname;
* remove URL fragments;
* remove common tracking parameters;
* normalize trailing slashes;
* normalize default ports;
* normalize HTTP/HTTPS where appropriate;
* preserve meaningful query parameters;
* normalize escaped characters.

Example:

```text
https://example.com/page
https://example.com/page/
https://example.com/page#section
https://example.com/page?utm_source=test
```

should generally be recognized as the same page.

Do not blindly remove every query parameter because some parameters are part of the actual page identity.

---

# 9. Duplicate Detection

Use two levels of deduplication.

## Level 1 — URL deduplication

If normalized URLs are equal, treat them as the same result.

---

## Level 2 — Similar result detection

Detect results that have:

* almost identical titles;
* identical domains and paths;
* extremely similar snippets.

Do not use a large ML model for deduplication.

Use lightweight techniques such as:

* normalized title comparison;
* token overlap;
* Jaccard similarity;
* normalized URL comparison.

---

# 10. Ranking System

The most important part of the search engine is result balancing.

Do not simply concatenate:

```text
Google results
+
Bing results
+
Brave results
```

Instead, calculate a unified score.

The ranking should combine:

```text
1. Search engine position
2. Agreement between search engines
3. Domain quality
4. Freshness
5. Result diversity
```

---

# 11. Reciprocal Rank Fusion

Use Reciprocal Rank Fusion as the main ranking mechanism.

For each source:

```text
RRF = 1 / (K + rank)
```

Use:

```text
K = 60
```

For a result appearing in multiple search engines:

```text
RRF(result) =
    RRF_google
  + RRF_bing
  + RRF_duckduckgo
  + RRF_brave
  + RRF_searxng
```

This means a result appearing near the top in several independent search engines naturally receives a higher score.

---

# 12. Search Engine Balance

Do not allow one search engine to dominate the final ranking.

RRF already balances sources by construction (every engine contributes
rank-based votes on the same scale), so no additional per-source score
normalization is required. A configurable per-source weight simply
multiplies that source's RRF votes:

```text
DuckDuckGo   weight = 1.00
Brave        weight = 1.00
Mojeek       weight = 1.00
Wikipedia    weight = 1.00
Google CSE   weight = 1.00
SearXNG      weight = 1.00
```

These values should be configurable.

Do not hardcode the assumption that one search engine is always better.

---

# 13. Source Agreement Score

A very important signal is how many independent sources found the same page.

Example:

```text
Page A:
Google       ✓
Bing         ✓
DuckDuckGo   ✓
Brave        ✓
SearXNG      ✓

Page B:
Google       ✓

Page C:
Brave        ✓
```

Page A should receive a significant agreement bonus.

Example:

```text
agreement_score =
    min(number_of_unique_sources / 5.0, 1.0)
```

This is one of the strongest ranking signals.

However, do not make agreement overwhelmingly strong.

A unique but highly relevant result should still be able to rank highly.

---

# 14. Domain Quality Score

Create a lightweight domain quality system.

Do not maintain a huge manually curated database.

Use several general signals.

### High-quality signals

Examples:

```text
.gov
.edu
official project domains
official documentation
major established websites
well-known organizations
```

### Medium-quality

```text
established blogs
technical websites
news websites
community websites
```

### Unknown

Most ordinary domains should receive a neutral score.

The system must not automatically treat an unknown domain as bad.

---

# 15. Official Source Detection

When possible, detect whether a result appears to be an official source.

Examples:

```text
Python → python.org
Go → go.dev
Mozilla → mozilla.org
GitHub project → github.com
```

Official pages can receive a small quality bonus.

Do not make this bonus large enough to hide more relevant independent sources.

---

# 16. Freshness Score

Freshness should depend on the query.

For example:

```text
"latest NVIDIA news"
"today's weather"
"new AI models"
```

require high freshness.

But:

```text
"binary search explanation"
"what is TCP"
"Python list comprehension"
```

do not need a large freshness bonus.

Therefore freshness should be query-sensitive.

For time-sensitive queries:

```text
freshness_weight = high
```

For evergreen queries:

```text
freshness_weight = low
```

If publication date is unknown, use a neutral score.

Never assume an unknown date means an old page.

Most search APIs do not return publication dates. Therefore:

* try to extract the date from page meta tags during the fetch phase;
* classify query freshness sensitivity with a simple keyword heuristic
  (news, latest, today, release, year numbers, etc.);
* if the date is still unknown, use a neutral score.

No ML models are used for this.

---

# 17. Diversity Score

The final results should not contain ten pages from the same website.

Example bad result:

```text
1. example.com/article1
2. example.com/article2
3. example.com/article3
4. example.com/article4
5. example.com/article5
```

Instead, diversify domains when relevance is similar:

```text
1. official-site.com
2. wikipedia.org
3. example-news.com
4. github.com
5. independent-blog.com
```

Use a small domain diversity penalty.

Do not force every result to come from a different domain.

If one domain genuinely dominates the query, it should still be able to occupy multiple positions.

---

# 18. Final Ranking Formula

Create a combined score.

For example:

```text
FinalScore =
      0.50 * normalized_RRF
    + 0.30 * agreement
    + 0.15 * domain_quality
    + 0.05 * freshness
```

Diversity is NOT a weighted score component. It is inherently positional:
it depends on which results are already selected, not on a per-result
property. Instead, after scoring, apply an MMR-style selection pass:
each time a domain is picked again into the final list, its candidate
effective score is penalized (small penalty, capped). A dominant domain
can still take several positions, but repeated domains sink naturally.

These weights must be configurable.

Example configuration:

```env
RANK_RRF_WEIGHT=0.50
RANK_AGREEMENT_WEIGHT=0.30
RANK_QUALITY_WEIGHT=0.15
RANK_FRESHNESS_WEIGHT=0.05
```

Diversity penalty (MMR) is configured separately:

```env
DIVERSITY_PENALTY=0.15
```

The exact coefficients are starting values.

The implementation should make them easy to tune later.

---

# 19. Ranking Example

Suppose:

```text
Result A
Google       rank 1
Bing         rank 2
Brave        rank 1
SearXNG      rank 3

Result B
Google       rank 1

Result C
Bing         rank 1
DuckDuckGo   rank 2
```

The ranking system should generally prefer A because:

* several engines independently found it;
* it ranks highly in several engines;
* it has strong source agreement.

But Result B can still outrank A if its domain quality and relevance signals are substantially stronger.

The ranking system should balance signals rather than follow a single rule.

---

# 20. Selecting Sources for AI

Do not send every search result to the LLM.

After ranking:

```text
Top 8–10 results
```

should be selected.

Prefer:

* high final score;
* different domains;
* different search sources;
* accessible pages;
* useful content.

The AI should receive independent sources rather than ten copies of the same information.

---

# 21. Page Fetching

Fetch the selected pages concurrently.

Use:

```go
net/http
```

with strict timeouts.

Recommended limits:

```text
connection timeout: 5s
request timeout: 10s
maximum response size: configurable
maximum redirects: 5
```

Also apply:

```text
per-domain rate limiting (do not hammer one site with parallel fetches)
descriptive custom User-Agent header
limited concurrent fetches (semaphore)
```

Do not execute JavaScript.

Do not use a full browser engine.

---

# 22. SSRF Protection

Because the server fetches URLs from search results, protect the fetcher.

Do not allow requests to:

```text
localhost
127.0.0.1
0.0.0.0
private IPv4 ranges
private IPv6 ranges
link-local addresses
metadata endpoints
```

Only allow:

```text
http://
https://
```

Validate every redirect as well.

---

# 23. HTML Extraction

Convert downloaded HTML into readable text.

Remove:

```text
script
style
navigation
ads
cookie banners
tracking elements
```

Prefer:

```text
title
headings
paragraphs
lists
important article content
```

Keep the implementation lightweight.

Do not use a browser automation framework.

---

# 24. Content Limits

Do not send entire websites to the LLM.

For every page:

```text
maximum extracted characters = configurable
```

For example:

```env
MAX_SOURCE_CHARS=10000
MAX_TOTAL_LLM_CHARS=50000
```

If the total context becomes too large, prioritize sources according to their final ranking score.

---

# 25. LLM

Use exactly one external AI model.

The model is configured through environment variables.

Example:

```env
LLM_ENABLED=true
LLM_BASE_URL=
LLM_API_KEY=
LLM_MODEL=
LLM_MAX_TOKENS=1500
LLM_TIMEOUT=30
```

The backend must never expose `LLM_API_KEY` to the frontend.

The selected model should be called once for each search request.

There is no multi-agent system in the first version.

There is no research loop.

---

# 26. LLM Input

Send:

```text
USER QUERY

SOURCE 1
Title
URL
Domain
Extracted text

SOURCE 2
Title
URL
Domain
Extracted text

...

SOURCE N
Title
URL
Domain
Extracted text
```

Each source must have a stable ID:

```text
S1
S2
S3
...
```

---

# 27. LLM Instructions

The model should be instructed to:

1. Answer the user's query using only the supplied sources.
2. Not invent information.
3. Cite claims using source IDs.
4. Identify disagreements between sources.
5. Prefer multiple independent sources when possible.
6. Clearly state when the available sources are insufficient.
7. Keep the report concise.
8. Separate facts from uncertainty.
9. Not generate citations to sources that were not provided.

---

# 28. Structured LLM Response

Request JSON output.

Example:

```json
{
  "summary": "Short synthesized answer.",
  "key_points": [
    {
      "text": "Important fact.",
      "sources": ["S1", "S3"]
    },
    {
      "text": "Another important fact.",
      "sources": ["S2"]
    }
  ],
  "conflicts": [
    {
      "text": "Sources disagree about this point.",
      "sources": ["S2", "S4"]
    }
  ],
  "source_ids": ["S1", "S2", "S3"]
}
```

Validate the JSON before returning it to the frontend.

If the model returns invalid JSON:

1. attempt safe extraction of the JSON object;
2. if that fails, show a fallback plain-text AI answer;
3. never crash the search request.

---

# 29. AI Failure Handling

If the LLM is unavailable:

```text
Search still works.
```

The frontend should show:

```text
AI summary unavailable
```

while displaying normal search results.

Search and AI generation must be independent stages.

---

# 30. API

The API is split into two stages so the user sees results immediately
instead of waiting several seconds for the LLM:

```http
GET /api/search?q=<query>      → ranked search results (fast)
GET /api/ai?q=<query>          → AI report for the same query
```

The frontend calls both in parallel and renders the ranked results as
soon as /api/search responds; the AI summary is filled in later.

/api/ai reuses the cached search results for the same query.

Optional parameters:

```text
limit
```

Example:

```text
/api/search?q=how+does+TCP+work&limit=10
/api/ai?q=how+does+TCP+work
```

---

# 31. API Response

Example:

```json
{
  "query": "how does TCP work",
  "results": [
    {
      "id": "S1",
      "title": "TCP Overview",
      "url": "https://example.com/tcp",
      "domain": "example.com",
      "snippet": "..."
    }
  ],
  "report": {
    "summary": "...",
    "key_points": [],
    "conflicts": [],
    "source_ids": ["S1", "S2"]
  },
  "sources": {
    "duckduckgo": "ok",
    "brave": "ok",
    "mojeek": "ok",
    "wikipedia": "ok",
    "google": "disabled",
    "searxng": "error"
  },
  "timing": {
    "search_ms": 820
  }
```

The /api/ai response additionally contains fetch_ms and llm_ms:
}
```

---

# 32. Health Endpoint

Implement:

```http
GET /api/health
```

Response:

```json
{
  "status": "ok"
}
```

This is only for checking whether the local server is running.

---

# 33. Web Interface

The application must have a polished modern UI.

Main screen:

```text
┌──────────────────────────────────────────────┐
│                  AI SEARCH                   │
│                                              │
│  [ What do you want to search?        ] 🔍  │
│                                              │
└──────────────────────────────────────────────┘

                 AI SUMMARY

┌──────────────────────────────────────────────┐
│ Short synthesized answer...                  │
│                                              │
│ • Important point [1][3]                     │
│ • Another point [2]                          │
│                                              │
│ Sources: [1] [2] [3]                         │
└──────────────────────────────────────────────┘


SEARCH RESULTS

1. Result title
   domain.com
   Description...
   Google · Bing · Brave

2. Result title
   another.com
   Description...
   Google · DuckDuckGo
```

---

# 34. Citation UI

Citations must be clickable.

For example:

```text
TCP establishes a connection before transmitting data [1][3].
```

Clicking `[1]` should open the corresponding source.

The source list should show:

```text
[1] TCP Overview
    example.com
    https://...
```

Do not expose internal source IDs to the user unnecessarily.

---

# 35. Loading State

While searching, display progress.

Example:

```text
Searching...

✓ Google
✓ Bing
✓ DuckDuckGo
⟳ Brave
✓ SearXNG

Combining results...
Removing duplicates...
Ranking sources...
Reading important pages...
Generating AI report...
```

The backend can internally execute everything concurrently.

The frontend can display a lightweight animated progress state.

A real-time streaming progress system is optional and not required for the MVP.

---

# 36. Error States

Handle:

* no results;
* all search engines unavailable;
* one search engine unavailable;
* page fetch failure;
* LLM unavailable;
* invalid API key;
* request timeout;
* malformed response;
* invalid query.

Errors must be user-friendly.

Do not expose stack traces or API keys.

---

# 37. Query Validation

Limit:

```text
minimum query length
maximum query length
```

Reject obviously invalid requests.

Example:

```env
MAX_QUERY_LENGTH=500
```

Trim whitespace.

---

# 38. Cache

Implement a lightweight local cache.

Cache:

1. Search results.
2. Fetched page content.
3. Optionally AI reports.

Use the filesystem instead of requiring an external database server.

Example:

```text
cache/
    search/
    pages/
    llm/
```

Use a hash of the request as the cache key.

Example:

```text
SHA-256(query + source + parameters)
```

---

# 39. Cache TTL

Make TTL configurable.

Example:

```env
SEARCH_CACHE_TTL=3600
PAGE_CACHE_TTL=21600
LLM_CACHE_TTL=3600
```

Fresh news queries may use shorter TTLs.

---

# 40. Project Structure

Use the following structure:

```text
project/
│
├── cmd/
│   └── server/
│       └── main.go
│
├── internal/
│   ├── api/
│   │   ├── handlers.go
│   │   └── response.go
│   │
│   ├── config/
│   │   └── config.go
│   │
│   ├── search/
│   │   ├── source.go
│   │   ├── engine.go
│   │   ├── duckduckgo.go
│   │   ├── brave.go
│   │   ├── mojeek.go
│   │   ├── wikipedia.go
│   │   ├── google_cse.go
│   │   └── searxng.go
│   │
│   ├── normalize/
│   │   └── normalize.go
│   │
│   ├── dedupe/
│   │   └── dedupe.go
│   │
│   ├── ranking/
│   │   └── ranking.go
│   │
│   ├── fetch/
│   │   ├── fetch.go
│   │   └── extract.go
│   │
│   ├── llm/
│   │   ├── client.go
│   │   ├── prompt.go
│   │   └── parser.go
│   │
│   └── cache/
│       └── cache.go
│
├── web/
│   ├── index.html
│   ├── style.css
│   └── app.js
│
│   (unit tests live next to the code as *_test.go files)
│
├── .env.example
├── go.mod
├── README.md
└── PLAN.md
```

---

# 41. Performance Requirements

The application should be optimized for low resource usage.

Important principles:

* concurrent HTTP requests;
* connection reuse;
* strict timeouts;
* limited page fetching;
* no browser engine;
* no JavaScript execution on remote pages;
* no large ML models running locally;
* no unnecessary background workers;
* no permanent database server;
* small dependency count.

The application should be able to run comfortably on a normal laptop.

---

# 42. Concurrency

Search engines must be queried concurrently.

Conceptually:

```go
for _, source := range sources {
    go source.Search(...)
}
```

Use:

```go
sync.WaitGroup
context
channels
```

or an equivalent clean concurrency design.

Do not wait for:

```text
Google → finish
Bing → finish
DuckDuckGo → finish
...
```

Instead:

```text
Google ────────┐
Bing ──────────┤
DDG ───────────┤
Brave ─────────┤──→ combine
SearXNG ───────┘
```

---

# 43. Timeout Strategy

Each search source should have an independent timeout.

For example:

```text
source timeout = 5 seconds
```

The whole search request should also have a global timeout.

A slow source must not block the entire application indefinitely.

---

# 44. Search Result Limits

Initially request around:

```text
10–20 results per source
```

Then combine them.

Example:

```text
5 sources × 20 results
=
up to 100 raw results
```

After deduplication and ranking:

```text
Top 10
```

are returned to the user.

Only:

```text
Top 8–10
```

should normally be considered for page fetching and AI synthesis.

---

# 45. AI Context Optimization

Do not send:

```text
100 search results
```

to the LLM.

Instead:

```text
100 raw results
        ↓
dedupe
        ↓
ranking
        ↓
top 8–10
        ↓
page extraction
        ↓
context compression/limits
        ↓
LLM
```

This reduces:

* latency;
* token usage;
* API cost;
* memory usage.

---

# 46. Security

The application is primarily intended to run locally.

By default bind to:

```text
127.0.0.1
```

instead of:

```text
0.0.0.0
```

Do not expose the LLM API key to the frontend.

Validate all user input.

Protect the page fetcher against SSRF.

Limit:

* query size;
* response size;
* redirects;
* concurrent page fetches;
* LLM context size.

---

# 47. Logging

Keep logging lightweight.

Log:

```text
request
source status
source latency
number of results
deduplication count
ranking time
page fetch time
LLM time
total request time
errors
```

Do not log:

* API keys;
* sensitive request headers;
* full page contents.

---

# 48. Testing

Write unit tests for:

### URL normalization

```text
normalizeURL()
```

### Deduplication

```text
deduplicateResults()
```

### RRF

```text
calculateRRF()
```

### Agreement

```text
calculateAgreement()
```

### Final ranking

```text
rankResults()
```

### Cache

```text
get()
set()
expiration
```

### LLM JSON parsing

Test:

```text
valid JSON
invalid JSON
missing fields
unexpected fields
```

Search APIs should be mocked in tests.

Do not make unit tests depend on live Google/Bing/Brave responses.

---

# 49. Development Phases

## Phase 1 — Server

Implement:

* Go project;
* HTTP server;
* `/api/health`;
* embedded frontend;
* basic search page.

---

## Phase 2 — Search

Implement:

* DuckDuckGo;
* Brave;
* Mojeek;
* Wikipedia;
* Google CSE (optional);
* SearXNG (optional);
* concurrent execution;
* timeouts;
* source status.

---

## Phase 3 — Normalization

Implement:

* URL normalization;
* result normalization;
* duplicate detection.

---

## Phase 4 — Ranking

Implement:

* RRF;
* source agreement;
* domain quality;
* freshness;
* domain diversity;
* final weighted score.

---

## Phase 5 — Page Extraction

Implement:

* HTTP fetcher;
* SSRF protection;
* redirects;
* content limits;
* HTML-to-text extraction.

---

## Phase 6 — AI

Implement:

* external LLM configuration;
* single API request;
* source context;
* structured JSON output;
* citations;
* conflict detection;
* fallback when AI fails.

---

## Phase 7 — UI

Implement:

* polished search interface;
* AI summary;
* citations;
* result cards;
* source badges;
* loading state;
* errors;
* responsive layout;
* dark theme.

---

## Phase 8 — Cache and Optimization

Implement:

* search cache;
* page cache;
* optional AI cache;
* connection reuse;
* concurrency tuning;
* memory optimization.

---

# 50. Future Extensions

These features are not required for the first MVP.

Possible future additions:

```text
neural reranker
query classification
automatic source selection
news mode
code mode
shopping mode
image search
video search
search operators
domain filters
time filters
custom search lenses
user preferences
search history
streaming AI response
Research Loop
multiple AI models
```

The core architecture should make these additions possible without rewriting the entire application.

---

# 51. No Local AI

The AI model is external.

The application itself must not run an LLM locally.

The laptop only performs:

```text
HTTP requests
search aggregation
ranking
HTML fetching
text extraction
API communication
web UI
```

The actual AI generation happens through the configured external model API.

---

# 52. No CLI Interface

The application is a web application.

The main user interaction is:

```text
Browser
   ↓
http://127.0.0.1:<port>
   ↓
search query
   ↓
JSON API
   ↓
search + ranking + AI
   ↓
web result
```

There should be no separate CLI search interface.

The server itself may be started by the normal application/runtime process.

---

# 53. Lightweight Deployment

The desired result should be:

```text
one Go executable
+
embedded web assets
+
optional .env
+
optional cache directory
```

No external database server should be required.

No Docker requirement should exist for normal operation.

No browser automation engine should be required.

---

# 54. Acceptance Criteria

The project is considered complete when:

1. The server starts successfully.
2. The web interface opens locally.
3. A user can enter a query.
4. DuckDuckGo, Brave, Mojeek and Wikipedia contribute results without any configuration; Google CSE and SearXNG can be enabled via configuration.
5. Search sources work independently.
6. Failure of one source does not break the search.
7. Duplicate URLs are removed.
8. Results from different search engines are merged.
9. Results are ranked using RRF.
10. Agreement between independent sources affects ranking.
11. Domain quality affects ranking.
12. Freshness affects ranking when appropriate.
13. Domain diversity prevents repetitive results.
14. The best 8–10 sources can be fetched.
15. Page text is extracted.
16. One external LLM generates a report.
17. The report contains source citations.
18. Conflicting information can be highlighted.
19. If the LLM fails, normal search results remain available.
20. API keys never reach the browser.
21. SSRF protection is implemented.
22. The application remains lightweight.
23. The UI is modern, responsive and visually polished.
24. The system does not require a local LLM.
25. The system does not require a separate database or browser automation runtime.

---

# 55. Final Target

The final user experience should feel like:

```text
                LOCAL AI SEARCH

       ┌─────────────────────────────┐
       │  Search anything...     🔍  │
       └─────────────────────────────┘

                  ↓

             SEARCH ENGINES
        ┌──────┬──────┬──────┐
        │Google│ Bing │ Brave│
        ├──────┼──────┼──────┤
        │ DDG  │SearXNG      │
        └──────┴─────────────┘

                  ↓

            MERGE + DEDUPE
                  ↓
          BALANCED RANKING
                  ↓
             TOP SOURCES
                  ↓
            PAGE EXTRACTION
                  ↓
             EXTERNAL LLM
                  ↓

        ┌─────────────────────────┐
        │       AI SUMMARY        │
        │                         │
        │  Concise answer with    │
        │  [1] [2] [4] citations  │
        └─────────────────────────┘

                  ↓

            SEARCH RESULTS

        1. Best relevant result
        2. Official source
        3. Independent source
        4. Another relevant source
        ...
```

The core principle is:

**Search engines find → aggregation combines → ranking decides importance → page extraction provides evidence → one external AI synthesizes the answer.**
