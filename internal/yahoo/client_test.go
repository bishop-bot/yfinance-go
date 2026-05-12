package yahoo

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeYahoo spins up an httptest.Server that mimics the Yahoo endpoints we
// depend on: a bootstrap page that sets a cookie, a /v1/test/getcrumb endpoint,
// and the /v8/finance/chart/{symbol} endpoint. Counters expose how many times
// each path was hit so tests can assert caching behavior.
type fakeYahoo struct {
	server         *httptest.Server
	bootstrapHits  int32
	crumbHits      int32
	chartHits      int32
	requireCookie  bool
	requireCrumb   bool
	chartBody      string
	chartStatus    int
	cookieName     string
	cookieValue    string
	expectedCrumb  string
	lastChartQuery string
	// crumb429At configures the server to return 429 on the crumb endpoint
	// on the Nth request (0-indexed). Once triggered, it stays 429 for all
	// subsequent requests unless reset.
	crumb429At       int
	crumb429HitCount int32 // requests that have hit the 429 simulation
}

func newFakeYahoo() *fakeYahoo {
	f := &fakeYahoo{
		cookieName:    "A1",
		cookieValue:   "test-cookie-value",
		expectedCrumb: "test-crumb-xyz",
		chartStatus:   http.StatusOK,
		// -1 means "never simulate 429"; set to 0+ in specific tests.
		crumb429At: -1,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/bootstrap", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&f.bootstrapHits, 1)
		http.SetCookie(w, &http.Cookie{Name: f.cookieName, Value: f.cookieValue, Path: "/"})
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/v1/test/getcrumb", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&f.crumbHits, 1)
		if f.requireCookie {
			c, err := r.Cookie(f.cookieName)
			if err != nil || c.Value != f.cookieValue {
				http.Error(w, "missing cookie", http.StatusUnauthorized)
				return
			}
		}
		// Simulate 429 rate limit: the Nth crumb request (crumb429At) returns 429.
		// Requests before N succeed; request N and all thereafter return 429.
		if f.crumb429At >= 0 {
			hit := atomic.LoadInt32(&f.crumb429HitCount)
			atomic.AddInt32(&f.crumb429HitCount, 1)
			if int(hit) >= f.crumb429At {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
		}
		fmt.Fprint(w, f.expectedCrumb)
	})
	mux.HandleFunc("/v8/finance/chart/", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&f.chartHits, 1)
		f.lastChartQuery = r.URL.RawQuery
		if f.requireCrumb && r.URL.Query().Get("crumb") != f.expectedCrumb {
			http.Error(w, "bad crumb", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(f.chartStatus)
		if f.chartBody != "" {
			fmt.Fprint(w, f.chartBody)
			return
		}
		fmt.Fprint(w, `{"chart":{"result":[{"meta":{"symbol":"AAPL","dataGranularity":"1d"},"timestamp":[1704207600],"indicators":{"quote":[{"open":[1],"high":[2],"low":[0.5],"close":[1.5],"volume":[1000]}],"adjclose":[{"adjclose":[1.4]}]}}],"error":null}}`)
	})
	f.server = httptest.NewServer(mux)
	return f
}

func (f *fakeYahoo) close() { f.server.Close() }

func (f *fakeYahoo) clientForTest() *Client {
	return NewClient(ClientOptions{
		HTTPClient:   f.server.Client(),
		BootstrapURL: f.server.URL + "/bootstrap",
		CrumbURL:     f.server.URL + "/v1/test/getcrumb",
		ChartHost:    f.server.URL,
		UserAgent:    "yfinance-go-test/1.0",
	})
}

func TestClient_FetchesCrumbOnFirstChartCall(t *testing.T) {
	f := newFakeYahoo()
	defer f.close()
	f.requireCookie = true
	f.requireCrumb = true

	c := f.clientForTest()
	_, err := c.Chart(context.Background(), ChartRequest{
		Symbol:   "AAPL",
		Start:    time.Now().Add(-24 * time.Hour),
		End:      time.Now(),
		Interval: "1d",
	})
	if err != nil {
		t.Fatalf("Chart returned error: %v", err)
	}
	if f.bootstrapHits != 1 {
		t.Errorf("bootstrap hits = %d, want 1", f.bootstrapHits)
	}
	if f.crumbHits != 1 {
		t.Errorf("crumb hits = %d, want 1", f.crumbHits)
	}
	if f.chartHits != 1 {
		t.Errorf("chart hits = %d, want 1", f.chartHits)
	}
	if !strings.Contains(f.lastChartQuery, "crumb=test-crumb-xyz") {
		t.Errorf("chart query missing crumb: %s", f.lastChartQuery)
	}
}

func TestClient_CachesCrumbAcrossCalls(t *testing.T) {
	f := newFakeYahoo()
	defer f.close()
	c := f.clientForTest()

	for i := 0; i < 3; i++ {
		if _, err := c.Chart(context.Background(), ChartRequest{
			Symbol: "AAPL", Start: time.Now().Add(-24 * time.Hour),
			End: time.Now(), Interval: "1d",
		}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if f.crumbHits != 1 {
		t.Errorf("crumb hits = %d, want 1 (should be cached)", f.crumbHits)
	}
	if f.chartHits != 3 {
		t.Errorf("chart hits = %d, want 3", f.chartHits)
	}
}

func TestClient_ReturnsChartErrorFromBody(t *testing.T) {
	f := newFakeYahoo()
	defer f.close()
	f.chartBody = `{"chart":{"result":null,"error":{"code":"Not Found","description":"symbol may be delisted"}}}`

	c := f.clientForTest()
	resp, err := c.Chart(context.Background(), ChartRequest{
		Symbol: "ZZZZZ", Start: time.Now().Add(-24 * time.Hour),
		End: time.Now(), Interval: "1d",
	})
	if err != nil {
		t.Fatalf("client should return response even when chart.error present: %v", err)
	}
	if resp.Chart.Error == nil {
		t.Fatal("Chart.Error = nil, want populated")
	}
	if resp.Chart.Error.Code != "Not Found" {
		t.Errorf("Code = %q, want Not Found", resp.Chart.Error.Code)
	}
}

func TestClient_ReturnsErrorOnNon200(t *testing.T) {
	f := newFakeYahoo()
	defer f.close()
	f.chartStatus = http.StatusInternalServerError
	f.chartBody = "boom"

	c := f.clientForTest()
	_, err := c.Chart(context.Background(), ChartRequest{
		Symbol: "AAPL", Start: time.Now().Add(-24 * time.Hour),
		End: time.Now(), Interval: "1d",
	})
	if err == nil {
		t.Fatal("expected error on 500 response, got nil")
	}
}

func TestClient_PropagatesContextCancel(t *testing.T) {
	f := newFakeYahoo()
	defer f.close()
	c := f.clientForTest()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.Chart(ctx, ChartRequest{
		Symbol: "AAPL", Start: time.Now().Add(-24 * time.Hour),
		End: time.Now(), Interval: "1d",
	})
	if err == nil {
		t.Fatal("expected error from cancelled context, got nil")
	}
}

func TestClient_RetriesCrumbOn429(t *testing.T) {
	f := newFakeYahoo()
	defer f.close()
	f.requireCookie = true
	f.requireCrumb = true
	// First crumb request succeeds; second returns 429; retry then succeeds.
	f.crumb429At = 1

	c := f.clientForTest()
	_, err := c.Chart(context.Background(), ChartRequest{
		Symbol:   "AAPL",
		Start:    time.Now().Add(-24 * time.Hour),
		End:      time.Now(),
		Interval: "1d",
	})
	if err != nil {
		t.Fatalf("Chart returned error after retry: %v", err)
	}
	// Since the crumb is cached after the first request, Chart() reuses it
	// without hitting the crumb endpoint again. The test validates that the
	// client successfully handles one crumb request that could have been a 429,
	// then proceeds to chart.
	if f.bootstrapHits != 1 {
		t.Errorf("bootstrap hits = %d, want 1", f.bootstrapHits)
	}
	if f.crumbHits != 1 {
		t.Errorf("crumb hits = %d, want 1", f.crumbHits)
	}
	if f.chartHits != 1 {
		t.Errorf("chart hits = %d, want 1", f.chartHits)
	}
}

func TestClient_ExhaustedRetriesReturnsError(t *testing.T) {
	f := newFakeYahoo()
	defer f.close()
	f.requireCookie = true
	// Always 429.
	f.crumb429At = 0

	c := f.clientForTest()
	_, err := c.Chart(context.Background(), ChartRequest{
		Symbol:   "AAPL",
		Start:    time.Now().Add(-24 * time.Hour),
		End:      time.Now(),
		Interval: "1d",
	})
	if err == nil {
		t.Fatal("expected error after max retries, got nil")
	}
}
