package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}

	r := chi.NewRouter()

	// Middleware
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.AllowContentType("application/json"))
	r.Use(jsonContentType)
	r.Use(rateLimit)

	r.Route("/v1", func(r chi.Router) {
		r.Post("/scrape", handleScrape)
		r.Post("/search", handleSearch)
		r.Post("/crawl", handleCrawl)
		r.Post("/map", handleMap)
		r.Post("/batch-scrape", handleBatchScrape)
	})

	// Health check
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	log.Printf("🔥 MiniCrawl running on :%s", port)
	log.Printf("   Scrape:  POST /v1/scrape")
	log.Printf("   Search:  POST /v1/search")
	log.Printf("   Crawl:   POST /v1/crawl")
	log.Printf("   Map:     POST /v1/map")
	log.Printf("   Batch:   POST /v1/batch-scrape")
	if searxng := os.Getenv("SEARXNG_URL"); searxng != "" {
		log.Printf("   🔍 Built-in web search backend: %s", searxng)
	} else {
		log.Println("   🔍 No SEARXNG_URL set — search will use DuckDuckGo fallback")
	}
	log.Fatal(http.ListenAndServe(fmt.Sprintf(":%s", port), r))
}

func jsonContentType(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		next.ServeHTTP(w, r)
	})
}
