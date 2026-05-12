package yahoo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultBootstrapURL = "https://fc.yahoo.com"
	defaultCrumbURL     = "https://query2.finance.yahoo.com/v1/test/getcrumb"
	defaultUserAgent    = "yfinance-go/0.1"
)

// maxRetries is the maximum number of times to retry a 429 response before
// propagating ErrRateLimited. The crumb endpoint is the most likely to hit
// this limit, so we retry it specifically after re-fetching cookies.
const maxRetries = 5

// retryAfterBase is the base delay for exponential backoff when Retry-After
// header is absent. Each subsequent retry doubles this (2s, 4s, 8s, 16s, 32s).
const retryAfterBase = 2 * time.Second

type ClientOptions struct {
	HTTPClient   *http.Client
	BootstrapURL string
	CrumbURL     string
	ChartHost    string
	UserAgent    string
}

type Client struct {
	httpClient   *http.Client
	bootstrapURL string
	crumbURL     string
	chartHost    string
	userAgent    string

	mu    sync.Mutex
	crumb string
}

func NewClient(opts ClientOptions) *Client {
	hc := opts.HTTPClient
	if hc == nil {
		jar, _ := cookiejar.New(nil)
		hc = &http.Client{Jar: jar}
	} else if hc.Jar == nil {
		jar, _ := cookiejar.New(nil)
		hc.Jar = jar
	}

	c := &Client{
		httpClient:   hc,
		bootstrapURL: opts.BootstrapURL,
		crumbURL:     opts.CrumbURL,
		chartHost:    opts.ChartHost,
		userAgent:    opts.UserAgent,
	}
	if c.bootstrapURL == "" {
		c.bootstrapURL = defaultBootstrapURL
	}
	if c.crumbURL == "" {
		c.crumbURL = defaultCrumbURL
	}
	if c.chartHost == "" {
		c.chartHost = chartHost
	}
	if c.userAgent == "" {
		c.userAgent = defaultUserAgent
	}
	return c
}

// Crumb fetches and caches Yahoo's CSRF-style crumb. The first call seeds
// session cookies via a GET to the bootstrap URL, then exchanges those cookies
// for a crumb at the getcrumb endpoint. Subsequent calls return the cached
// value.
//
// If Yahoo returns a 429 on the crumb request, the method retries up to maxRetries
// times: each retry re-fetches cookies first (to avoid the 429 on the same
// session), waits with exponential backoff, then attempts the crumb again.
func (c *Client) Crumb(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.crumb != "" {
		return c.crumb, nil
	}

	if err := c.fetchCookies(ctx); err != nil {
		return "", fmt.Errorf("yahoo: bootstrap cookies: %w", err)
	}
	crumb, err := c.fetchCrumbWithRetry(ctx)
	if err != nil {
		return "", fmt.Errorf("yahoo: fetch crumb: %w", err)
	}
	c.crumb = crumb
	return crumb, nil
}

// fetchCrumbWithRetry retries fetchCrumb up to maxRetries times on 429,
// respecting Retry-After headers when present.
func (c *Client) fetchCrumbWithRetry(ctx context.Context) (string, error) {
	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			// Re-fetch cookies before retrying to get a fresh session.
			if err := c.fetchCookies(ctx); err != nil {
				return "", fmt.Errorf("yahoo: bootstrap cookies (retry %d): %w", attempt, err)
			}
			time.Sleep(retryAfterBase << (attempt - 1))
		}
		crumb, resp, err := c.fetchCrumbResp(ctx)
		if err == nil {
			return crumb, nil
		}
		lastErr = err
		if !isRateLimited(err) {
			return "", lastErr
		}
		// If the error was a 429, clear the crumb so the next attempt fetches a new one.
		c.crumb = ""
		if resp != nil {
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				if secs, _ := strconv.Atoi(ra); secs > 0 {
					time.Sleep(time.Duration(secs) * time.Second)
				}
			}
		}
	}
	return "", fmt.Errorf("yahoo: max retries exceeded: %w", lastErr)
}

// isRateLimited returns true if err wraps a 429 response from Yahoo.
func isRateLimited(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrRateLimited) {
		return true
	}
	// Check the string representation in case the error was wrapped.
	return strings.Contains(err.Error(), "status 429") ||
		strings.Contains(err.Error(), "429")
}

func (c *Client) fetchCookies(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.bootstrapURL, nil)
	if err != nil {
		return err
	}
	c.setBrowserHeaders(req)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return nil
}

// setBrowserHeaders adds headers that make requests look like a real browser.
// Yahoo's bot protection is less aggressive with these headers present.
func (c *Client) setBrowserHeaders(req *http.Request) {
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	req.Header.Set("Connection", "keep-alive")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	req.Header.Set("Sec-Fetch-Dest", "document")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Site", "none")
	req.Header.Set("Sec-Fetch-User", "?1")
}

// fetchCrumbResp fetches the crumb and returns the crumb string, the HTTP
// response (for Retry-After header inspection), and an error.
func (c *Client) fetchCrumbResp(ctx context.Context) (string, *http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.crumbURL, nil)
	if err != nil {
		return "", nil, err
	}
	c.setBrowserHeaders(req)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", resp, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return "", resp, ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return "", resp, fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	crumb := strings.TrimSpace(string(body))
	if crumb == "" {
		return "", resp, fmt.Errorf("empty crumb body")
	}
	return crumb, resp, nil
}

func (c *Client) Chart(ctx context.Context, req ChartRequest) (*ChartResponse, error) {
	if req.Crumb == "" {
		crumb, err := c.Crumb(ctx)
		if err != nil {
			return nil, err
		}
		req.Crumb = crumb
	}

	rawURL, err := buildChartURL(c.chartHost, req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	c.setBrowserHeaders(httpReq)
	httpReq.Header.Set("Accept", "application/json,text/plain,*/*")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("yahoo chart: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var out ChartResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("yahoo chart: decode: %w", err)
	}
	return &out, nil
}
