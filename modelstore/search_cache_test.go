package modelstore

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeModelScope struct {
	server       *httptest.Server
	openapiHits  atomic.Int32
	legacyHits   atomic.Int32
	openapiDelay time.Duration
	legacyDelay  time.Duration
	failSearch   atomic.Bool
}

func newFakeModelScope(t *testing.T) *fakeModelScope {
	t.Helper()
	f := &fakeModelScope{}
	mux := http.NewServeMux()
	mux.HandleFunc("/openapi/v1/models", func(w http.ResponseWriter, r *http.Request) {
		f.openapiHits.Add(1)
		if f.openapiDelay > 0 {
			time.Sleep(f.openapiDelay)
		}
		w.Header().Set("Content-Type", "application/json")
		if f.failSearch.Load() {
			_, _ = w.Write([]byte(`{"success":false}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"success": true,
			"data": {
				"total_count": 42,
				"models": [
					{"id":"owner/model-a","display_name":"Model A","description":"first","downloads":10,"likes":2,"file_size":100,"tasks":["text-generation"],"tags":["library:transformers"]},
					{"id":"owner2/model-b","display_name":"","description":"second","downloads":5,"likes":1,"file_size":50,"tasks":[],"tags":[]}
				]
			}
		}`))
	})
	mux.HandleFunc("/api/v1/models", func(w http.ResponseWriter, r *http.Request) {
		f.legacyHits.Add(1)
		if f.legacyDelay > 0 {
			time.Sleep(f.legacyDelay)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"Code": 200,
			"Data": {
				"Models": [
					{
						"Path": "owner",
						"Name": "model-a",
						"Organization": {"Avatar": "https://example.test/a.png"},
						"Tasks": [{"ChineseName": "文本生成", "Name": "text-generation"}]
					}
				]
			}
		}`))
	})
	f.server = httptest.NewServer(mux)

	origEndpoint := endpoint
	endpoint = f.server.URL
	resetSearchCachesForTest()
	t.Cleanup(func() {
		endpoint = origEndpoint
		resetSearchCachesForTest()
		f.server.Close()
	})
	return f
}

func TestSearchLoadsLegacyEnrichmentAndCaches(t *testing.T) {
	f := newFakeModelScope(t)
	f.legacyDelay = 20 * time.Millisecond

	models, total, err := Search("qwen", "", 1)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if total != 42 || len(models) != 2 {
		t.Fatalf("unexpected result total=%d len=%d", total, len(models))
	}
	if models[0].Avatar != "https://example.test/a.png" {
		t.Fatalf("avatar not merged from legacy: %+v", models[0])
	}
	if len(models[0].Tasks) != 1 || models[0].Tasks[0] != "文本生成" {
		t.Fatalf("localized tasks not merged: %+v", models[0].Tasks)
	}
	if len(models[0].Libraries) != 1 || models[0].Libraries[0] != "transformers" {
		t.Fatalf("library tag not parsed: %+v", models[0].Libraries)
	}
	if models[1].Name != "model-b" {
		t.Fatalf("display name fallback wrong: %+v", models[1])
	}
	// A returned slice must be an independent copy.
	models[0].Name = "mutated"

	// Second call is served from cache: no new upstream requests.
	start := time.Now()
	again, total2, err := Search("qwen", "", 1)
	if err != nil {
		t.Fatalf("Search cached: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 150*time.Millisecond {
		t.Fatalf("cached search too slow: %v", elapsed)
	}
	if again[0].Name != "Model A" {
		t.Fatalf("cache returned mutated data: %q", again[0].Name)
	}
	if total2 != 42 || len(again) != 2 {
		t.Fatalf("cached result mismatch: total=%d len=%d", total2, len(again))
	}
	if got := f.openapiHits.Load(); got != 1 {
		t.Fatalf("openapi hits = %d, want 1", got)
	}
	if got := f.legacyHits.Load(); got != 1 {
		t.Fatalf("legacy hits = %d, want 1", got)
	}
}

func TestSearchDegradesWhenLegacyIsSlow(t *testing.T) {
	f := newFakeModelScope(t)
	f.legacyDelay = 2 * time.Second

	start := time.Now()
	models, _, err := Search("slow", "", 1)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(models) != 2 {
		t.Fatalf("expected degraded result, got %d models", len(models))
	}
	if elapsed >= 1800*time.Millisecond {
		t.Fatalf("Search waited for slow legacy endpoint: %v", elapsed)
	}
	if models[0].Avatar != "" {
		t.Fatalf("expected no avatar on timeout, got %q", models[0].Avatar)
	}
	if len(models[0].Tasks) != 1 || models[0].Tasks[0] != "text-generation" {
		t.Fatalf("expected openapi task fallback, got %+v", models[0].Tasks)
	}

	// The background legacy fetch finishes and warms the cache even though
	// Search stopped waiting; a forced refetch then includes the enrichment
	// without hitting the legacy endpoint again.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := legacyCache.Load("slow\x00"); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("legacy cache was never warmed in the background")
		}
		time.Sleep(25 * time.Millisecond)
	}
	searchCache.Delete("slow\x00\x001")

	enriched, _, err := Search("slow", "", 1)
	if err != nil {
		t.Fatalf("Search after warm: %v", err)
	}
	if enriched[0].Avatar != "https://example.test/a.png" {
		t.Fatalf("expected cached legacy enrichment, got %q", enriched[0].Avatar)
	}
	if got := f.legacyHits.Load(); got != 1 {
		t.Fatalf("legacy hits = %d, want 1 (cached enrichment must be reused)", got)
	}
}

func TestSearchCoalescesConcurrentRequests(t *testing.T) {
	f := newFakeModelScope(t)
	f.openapiDelay = 150 * time.Millisecond
	f.legacyDelay = 20 * time.Millisecond

	const callers = 8
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			models, total, err := Search("concurrent", "", 1)
			if err != nil {
				errs <- err
				return
			}
			if total != 42 || len(models) != 2 {
				errs <- errors.New("unexpected concurrent search result")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Search: %v", err)
	}
	if got := f.openapiHits.Load(); got != 1 {
		t.Fatalf("openapi hits = %d, want 1 (singleflight)", got)
	}
}

func TestSearchErrorsAreNotCached(t *testing.T) {
	f := newFakeModelScope(t)
	f.failSearch.Store(true)
	if _, _, err := Search("flaky", "", 1); err == nil {
		t.Fatal("expected error from failed upstream search")
	}
	f.failSearch.Store(false)
	models, total, err := Search("flaky", "", 1)
	if err != nil {
		t.Fatalf("Search after recovery: %v", err)
	}
	if total != 42 || len(models) != 2 {
		t.Fatalf("unexpected result: total=%d len=%d", total, len(models))
	}
}

func BenchmarkSearchCached(b *testing.B) {
	models := []Model{{ID: "owner/model-a", Name: "Model A", Tasks: []string{"文本生成"}}}
	searchCache.Store("bench\x00\x001", cachedSearch{at: time.Now(), res: searchResult{models: models, total: 1}})
	b.Cleanup(func() { searchCache.Delete("bench\x00\x001") })

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, _, err := Search("bench", "", 1); err != nil {
			b.Fatal(err)
		}
	}
}
