package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/oliverames/ames-unifi-mcp/internal/config"
)

const maxResponseBodyBytes int64 = 10 << 20

const authCooldown = 30 * time.Second

type Client struct {
	cfg               *config.Config
	httpClient        *http.Client
	mu                sync.RWMutex // protects csrfToken, loginGen and lastAuthSuccess
	csrfToken         string
	loginGen          uint64
	loginMu           sync.Mutex
	lastAuthSuccess   time.Time
	reloginAfter      time.Time // protected by loginMu
	siteMu            sync.Mutex
	integrationSiteID string
}

type LegacyResponse struct {
	Meta struct {
		RC  string `json:"rc"`
		Msg string `json:"msg,omitempty"`
	} `json:"meta"`
	Data json.RawMessage `json:"data"`
}

// splitTransport keeps certificate checks on for the Cloud API when they are turned off for a
// self-signed controller, because both receive the API key.
type splitTransport struct {
	cloudHost         string
	cloud, controller http.RoundTripper
}

func (t *splitTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.EqualFold(r.URL.Hostname(), t.cloudHost) {
		return t.cloud.RoundTrip(r)
	}
	return t.controller.RoundTrip(r)
}

func New(cfg *config.Config) (*Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, fmt.Errorf("creating cookie jar: %w", err)
	}

	var transport http.RoundTripper = &http.Transport{TLSClientConfig: &tls.Config{}}
	if !cfg.VerifySSL {
		cloudURL, err := url.Parse(cfg.CloudBaseURL())
		if err != nil {
			return nil, fmt.Errorf("parsing cloud API URL: %w", err)
		}
		transport = &splitTransport{
			cloudHost:  cloudURL.Hostname(),
			cloud:      transport,
			controller: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		}
	}

	httpClient := &http.Client{
		Jar:       jar,
		Transport: transport,
		Timeout:   30 * time.Second,
	}

	c := &Client{
		cfg:        cfg,
		httpClient: httpClient,
	}
	// net/http forwards X-API-Key and X-Csrf-Token to redirect targets, so every hop gets the host check.
	httpClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return c.validateRequestURL(req.URL)
	}

	if cfg.NeedsAuth {
		return c, nil
	}

	if cfg.AuthMethod() == config.AuthUserPass {
		if err := c.login(context.Background()); err != nil {
			return nil, fmt.Errorf("login failed: %w", err)
		}
	}

	return c, nil
}

func (c *Client) login(ctx context.Context) error {
	loginURL := strings.TrimRight(c.cfg.Host, "/") + "/api/auth/login"

	body, _ := json.Marshal(map[string]string{
		"username": c.cfg.Username,
		"password": c.cfg.Password,
	})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, loginURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	if err := c.validateRequestURL(req.URL); err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("login request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _, _ := readLimitedBody(resp.Body)
		return fmt.Errorf("login returned %d: %s", resp.StatusCode, string(respBody))
	}

	c.mu.Lock()
	if token := resp.Header.Get("X-Csrf-Token"); token != "" {
		c.csrfToken = token
	}
	c.lastAuthSuccess = time.Now()
	c.loginGen++
	c.mu.Unlock()

	return nil
}

func (c *Client) Do(ctx context.Context, method, path string, payload interface{}) (json.RawMessage, error) {
	url := c.cfg.BaseURL() + "/" + strings.TrimLeft(path, "/")

	var bodyBytes []byte
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshaling payload: %w", err)
		}
		bodyBytes = data
	}

	newReq := func() (*http.Request, error) {
		var body io.Reader
		if bodyBytes != nil {
			body = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, url, body)
		if err != nil {
			return nil, err
		}
		c.setHeaders(req)
		return req, nil
	}

	c.mu.RLock()
	genBefore := c.loginGen
	c.mu.RUnlock()

	resp, err := c.doWithRetry(newReq, 3)
	if err != nil {
		return nil, err
	}

	respBody, truncated, err := readLimitedBody(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	if truncated {
		return nil, fmt.Errorf("response body exceeded %d byte limit", maxResponseBodyBytes)
	}

	if resp.StatusCode == http.StatusUnauthorized && c.cfg.AuthMethod() == config.AuthUserPass {
		if err := c.reloginIfNeeded(ctx, genBefore); err != nil {
			return nil, fmt.Errorf("re-login failed: %w", err)
		}
		req2, err := newReq()
		if err != nil {
			return nil, fmt.Errorf("creating retry request: %w", err)
		}
		if err := c.validateRequestURL(req2.URL); err != nil {
			return nil, err
		}
		resp2, err := c.httpClient.Do(req2)
		if err != nil {
			return nil, err
		}
		respBody, truncated, err = readLimitedBody(resp2.Body)
		resp2.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("reading response after re-login: %w", err)
		}
		if truncated {
			return nil, fmt.Errorf("response body exceeded %d byte limit after re-login", maxResponseBodyBytes)
		}
		if resp2.StatusCode >= 400 {
			return nil, fmt.Errorf("request failed after re-login (%d): %s", resp2.StatusCode, string(respBody))
		}
	} else if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("request failed (%d): %s", resp.StatusCode, string(respBody))
	}

	var envelope LegacyResponse
	if err := json.Unmarshal(respBody, &envelope); err != nil {
		return respBody, nil
	}
	if envelope.Meta.RC == "" {
		return respBody, nil
	}
	if envelope.Meta.RC == "error" {
		if len(envelope.Data) > 0 && string(envelope.Data) != "[]" {
			return nil, fmt.Errorf("controller error: %s — %s", envelope.Meta.Msg, string(envelope.Data))
		}
		return nil, fmt.Errorf("controller error: %s", envelope.Meta.Msg)
	}

	return envelope.Data, nil
}

func (c *Client) DoRaw(ctx context.Context, method, fullURL string, payload interface{}) (json.RawMessage, error) {
	if strings.HasPrefix(fullURL, c.cfg.BaseURL()+"/integration/") && c.cfg.AuthMethod() != config.AuthAPIKey {
		return nil, fmt.Errorf("integration API requires UNIFI_API_KEY; username/password sessions are not supported")
	}
	var bodyBytes []byte
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshaling payload: %w", err)
		}
		bodyBytes = data
	}

	newReq := func() (*http.Request, error) {
		var body io.Reader
		if bodyBytes != nil {
			body = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, fullURL, body)
		if err != nil {
			return nil, err
		}
		c.setHeaders(req)
		return req, nil
	}

	c.mu.RLock()
	genBefore := c.loginGen
	c.mu.RUnlock()

	resp, err := c.doWithRetry(newReq, 3)
	if err != nil {
		return nil, err
	}

	body, truncated, err := readLimitedBody(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	if truncated {
		return nil, fmt.Errorf("response body exceeded %d byte limit", maxResponseBodyBytes)
	}

	if resp.StatusCode == http.StatusUnauthorized && c.cfg.AuthMethod() == config.AuthUserPass {
		if err := c.reloginIfNeeded(ctx, genBefore); err != nil {
			return nil, fmt.Errorf("re-login failed: %w", err)
		}
		req2, err := newReq()
		if err != nil {
			return nil, fmt.Errorf("creating retry request: %w", err)
		}
		if err := c.validateRequestURL(req2.URL); err != nil {
			return nil, err
		}
		resp2, err := c.httpClient.Do(req2)
		if err != nil {
			return nil, err
		}
		body, truncated, err = readLimitedBody(resp2.Body)
		resp2.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("reading response after re-login: %w", err)
		}
		if truncated {
			return nil, fmt.Errorf("response body exceeded %d byte limit after re-login", maxResponseBodyBytes)
		}
		if resp2.StatusCode >= 400 {
			return nil, fmt.Errorf("request failed after re-login (%d): %s", resp2.StatusCode, string(body))
		}
		return body, nil
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("request failed (%d): %s", resp.StatusCode, string(body))
	}

	return body, nil
}

func (c *Client) reloginIfNeeded(ctx context.Context, genBefore uint64) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()

	c.mu.RLock()
	currentGen := c.loginGen
	lastSuccess := c.lastAuthSuccess
	c.mu.RUnlock()

	if currentGen != genBefore {
		return nil
	}

	if time.Since(lastSuccess) < authCooldown {
		return fmt.Errorf("endpoint rejected a recently authenticated session; re-login suppressed for 30 seconds")
	}
	if time.Now().Before(c.reloginAfter) {
		return fmt.Errorf("authentication retry is cooling down; wait 30 seconds before retrying")
	}
	// Latch before login so failures also suppress subsequent attempts.
	c.reloginAfter = time.Now().Add(authCooldown)
	return c.login(ctx)
}

func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	if c.cfg.AuthMethod() == config.AuthAPIKey {
		req.Header.Set("X-API-Key", c.cfg.APIKey)
	}
	c.mu.RLock()
	token := c.csrfToken
	c.mu.RUnlock()
	if token != "" {
		req.Header.Set("X-Csrf-Token", token)
	}
}

// Only GET and HEAD are replayed: a failed mutation response can follow a committed write.
func (c *Client) doWithRetry(newReq func() (*http.Request, error), maxRetries int) (*http.Response, error) {
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		req, err := newReq()
		if err != nil {
			return nil, fmt.Errorf("creating request: %w", err)
		}
		if err := c.validateRequestURL(req.URL); err != nil {
			return nil, err
		}
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
		if attempt > 0 {
			timer := time.NewTimer(time.Duration(attempt*attempt) * 500 * time.Millisecond)
			select {
			case <-req.Context().Done():
				timer.Stop()
				return nil, req.Context().Err()
			case <-timer.C:
			}
		}
		retryable := req.Method == http.MethodGet || req.Method == http.MethodHead
		resp, err := c.httpClient.Do(req)
		if err != nil {
			if !retryable {
				return nil, fmt.Errorf("request failed without retry; mutation outcome may be unknown: %w", err)
			}
			lastErr = err
			continue
		}
		if retryable && (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500) {
			resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		return resp, nil
	}
	return nil, fmt.Errorf("request failed after %d retries: %w", maxRetries, lastErr)
}

func readLimitedBody(r io.Reader) ([]byte, bool, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxResponseBodyBytes+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(body)) > maxResponseBodyBytes {
		return body[:maxResponseBodyBytes], true, nil
	}
	return body, false, nil
}

func (c *Client) validateRequestURL(u *url.URL) error {
	if u == nil || u.Host == "" {
		return fmt.Errorf("refusing request with empty URL host")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("refusing request with unsupported URL scheme %q", u.Scheme)
	}
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "." || segment == ".." {
			return fmt.Errorf("refusing request with a dot segment in path %q", u.Path)
		}
	}

	hostURL, err := url.Parse(c.cfg.Host)
	if err == nil && strings.EqualFold(u.Host, hostURL.Host) {
		return nil
	}
	cloudURL, err := url.Parse(c.cfg.CloudBaseURL())
	if err == nil && strings.EqualFold(u.Host, cloudURL.Host) {
		return nil
	}
	return fmt.Errorf("refusing request to unexpected host %q", u.Host)
}

func (c *Client) Site() string {
	return c.cfg.Site
}

func (c *Client) SitePath() string {
	return fmt.Sprintf("api/s/%s", c.cfg.Site)
}

func (c *Client) Config() *config.Config {
	return c.cfg
}
