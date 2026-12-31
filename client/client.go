package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	revision        int64
	endpoint, token string
	http            *http.Client
}

var ErrAbsent = errors.New("resource not found")

func New(endpoint, token string) (*Client, error) {
	u, e := url.Parse(endpoint)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" || !(u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		return nil, errors.New("use HTTPS or loopback HTTP")
	}
	return &Client{0, strings.TrimRight(endpoint, "/") + "/api/v1", token, &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c Client) WithRevision(v int64) *Client { c.revision = v; return &c }
func (c *Client) call(ctx context.Context, method, path string, in, out any) error {
	data, e := json.Marshal(in)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, method, c.endpoint+path, bytes.NewReader(data))
	if e != nil {
		return e
	}
	if method == "DELETE" {
		req.Header.Set("If-Match", fmt.Sprintf(`"%d"`, c.revision))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-RM-Owner", "terraform")
	resp, e := c.http.Do(req)
	if e != nil {
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return ErrAbsent
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("controller refused request (%d)", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
