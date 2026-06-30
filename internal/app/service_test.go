package app

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestUsersReturnsOwnModelAndCachesResponse(t *testing.T) {
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		if r.URL.Path != "/users" {
			t.Fatalf("unexpected upstream path: %s", r.URL.Path)
		}
		writeFixture(w, `[{"id":1,"name":"Leanne Graham","email":"leanne@example.com","address":{"city":"Gwenborough"},"company":{"name":"Romaguera-Crona"}}]`)
	}))
	defer upstream.Close()

	server := httptest.NewServer(testService(upstream.URL, time.Minute).Handler())
	defer server.Close()

	for i := 0; i < 2; i++ {
		resp, body := get(t, server.URL+"/users")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
		}

		var users []User
		if err := json.Unmarshal(body, &users); err != nil {
			t.Fatal(err)
		}
		if len(users) != 1 || users[0].FullName != "Leanne Graham" || users[0].Company != "Romaguera-Crona" {
			t.Fatalf("unexpected users response: %+v", users)
		}
	}

	if got := upstreamHits.Load(); got != 1 {
		t.Fatalf("upstream hits = %d, want 1", got)
	}
}

func TestUserByIDReturnsOwnModelAndCachesResponse(t *testing.T) {
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		if r.URL.Path != "/users/7" {
			t.Fatalf("unexpected upstream path: %s", r.URL.Path)
		}
		writeFixture(w, `{"id":7,"name":"Kurtis Weissnat","email":"kurtis@example.com","address":{"city":"Howemouth"},"company":{"name":"Johns Group"}}`)
	}))
	defer upstream.Close()

	server := httptest.NewServer(testService(upstream.URL, time.Minute).Handler())
	defer server.Close()

	for i := 0; i < 2; i++ {
		resp, body := get(t, server.URL+"/users/7")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
		}

		var user User
		if err := json.Unmarshal(body, &user); err != nil {
			t.Fatal(err)
		}
		if user.ID != 7 || user.FullName != "Kurtis Weissnat" || user.City != "Howemouth" {
			t.Fatalf("unexpected user response: %+v", user)
		}
	}

	if got := upstreamHits.Load(); got != 1 {
		t.Fatalf("upstream hits = %d, want 1", got)
	}
}

func TestCacheExpires(t *testing.T) {
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		writeFixture(w, `{"id":1,"name":"Leanne Graham","email":"leanne@example.com"}`)
	}))
	defer upstream.Close()

	server := httptest.NewServer(testService(upstream.URL, 20*time.Millisecond).Handler())
	defer server.Close()

	get(t, server.URL+"/users/1")
	time.Sleep(40 * time.Millisecond)
	get(t, server.URL+"/users/1")

	if got := upstreamHits.Load(); got != 2 {
		t.Fatalf("upstream hits = %d, want 2", got)
	}
}

func TestConcurrentIdenticalRequestsAreDeduplicated(t *testing.T) {
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		time.Sleep(30 * time.Millisecond)
		writeFixture(w, `{"id":3,"name":"Clementine Bauch","email":"clementine@example.com"}`)
	}))
	defer upstream.Close()

	server := httptest.NewServer(testService(upstream.URL, time.Minute).Handler())
	defer server.Close()

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, body := get(t, server.URL+"/users/3")
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status = %d, body = %s", resp.StatusCode, body)
			}
		}()
	}
	wg.Wait()

	if got := upstreamHits.Load(); got != 1 {
		t.Fatalf("upstream hits = %d, want 1", got)
	}
}

func TestUpstreamNotFoundIsMapped(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer upstream.Close()

	server := httptest.NewServer(testService(upstream.URL, time.Minute).Handler())
	defer server.Close()

	resp, body := get(t, server.URL+"/users/404")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
	}
}

func TestInvalidID(t *testing.T) {
	server := httptest.NewServer(testService("http://example.invalid", time.Minute).Handler())
	defer server.Close()

	resp, body := get(t, server.URL+"/users/not-number")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, body)
	}
}

func testService(upstreamURL string, ttl time.Duration) *Service {
	return NewService(Config{
		UpstreamBaseURL:        upstreamURL,
		CacheTTL:               ttl,
		UpstreamTimeout:        time.Second,
		MaxUpstreamConcurrency: 2,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func get(t *testing.T, url string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

func writeFixture(w http.ResponseWriter, fixture string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(fixture))
}
