// Package cloudflare implements port.DNSProvider on the Cloudflare API v4.
//
// It calls the API directly with net/http, without an SDK. Each Client manages a single zone.
// Authentication uses an API Token (Bearer), which needs the "DNS:Edit" permission on the zone.
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"kube-dynamic-dns/internal/domain"
	"kube-dynamic-dns/internal/port"
)

// DefaultBaseURL is the default Cloudflare API v4 endpoint.
const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

// perPage is the page size for list requests.
const perPage = 100

// Config holds the Client settings.
type Config struct {
	APIToken string // API Token with the "DNS:Edit" permission
	ZoneID   string // ID of the zone to manage
	BaseURL  string // Defaults to DefaultBaseURL when empty
	// Proxied, when true, creates proxiable types (A/AAAA/CNAME) as Cloudflare-proxied records (orange cloud).
	// Proxied records always use automatic TTL (1).
	Proxied bool
	// HTTPClient defaults to a client with a 30-second timeout when nil.
	HTTPClient *http.Client
}

// Client is a Cloudflare DNS records API client.
type Client struct {
	token   string
	baseURL string
	proxied bool
	http    *http.Client
}

var _ port.DNSProvider = (*Client)(nil)

// New creates a Client.
func New(cfg Config) *Client {
	c := &Client{
		token:   cfg.APIToken,
		baseURL: strings.TrimRight(cfg.BaseURL, "/"),
		proxied: cfg.Proxied,
		http:    cfg.HTTPClient,
	}
	if c.baseURL == "" {
		c.baseURL = DefaultBaseURL
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 30 * time.Second}
	}
	c.baseURL += "/zones/" + url.PathEscape(cfg.ZoneID) + "/dns_records"
	return c
}

func (c *Client) ListRecords(ctx context.Context, filter port.DNSRecordFilter) ([]domain.ProviderRecord, error) {
	var out []domain.ProviderRecord
	for page := 1; ; page++ {
		q := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
		if filter.Name != "" {
			q.Set("name.exact", filter.Name)
		}
		if filter.Type != "" {
			q.Set("type", string(filter.Type))
		}

		var records []apiRecord
		info, err := c.do(ctx, http.MethodGet, "", q, nil, &records)
		if err != nil {
			return nil, err
		}
		for _, r := range records {
			out = append(out, r.toDomain())
		}
		if info == nil || page >= info.TotalPages {
			return out, nil
		}
	}
}

func (c *Client) GetRecord(ctx context.Context, id string) (domain.ProviderRecord, error) {
	var r apiRecord
	_, err := c.do(ctx, http.MethodGet, "/"+url.PathEscape(id), nil, nil, &r)
	return r.toDomain(), err
}

func (c *Client) CreateRecord(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	var r apiRecord
	_, err := c.do(ctx, http.MethodPost, "", nil, c.toAPI(record), &r)
	return r.toDomain(), err
}

func (c *Client) UpdateRecord(ctx context.Context, record domain.ProviderRecord) (domain.ProviderRecord, error) {
	var r apiRecord
	_, err := c.do(ctx, http.MethodPut, "/"+url.PathEscape(record.ID), nil, c.toAPI(record), &r)
	return r.toDomain(), err
}

func (c *Client) DeleteRecord(ctx context.Context, id string) error {
	_, err := c.do(ctx, http.MethodDelete, "/"+url.PathEscape(id), nil, nil, nil)
	return err
}

// apiRecord is the JSON representation of a Cloudflare DNS record.
type apiRecord struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied *bool  `json:"proxied,omitempty"`
	Comment string `json:"comment,omitempty"`
}

func (r apiRecord) toDomain() domain.ProviderRecord {
	return domain.ProviderRecord{
		ID: r.ID, Name: r.Name, Type: domain.RecordType(r.Type), Content: r.Content, TTL: r.TTL, Comment: r.Comment,
	}
}

func (c *Client) toAPI(r domain.ProviderRecord) apiRecord {
	out := apiRecord{Name: r.Name, Type: string(r.Type), Content: r.Content, TTL: r.TTL, Comment: r.Comment}
	// Only A/AAAA/CNAME can be proxied; the API rejects proxied for other types.
	if c.proxied && (r.Type.UsesTargets() || r.Type == domain.RecordTypeCNAME) {
		proxied := true
		out.Proxied = &proxied
		out.TTL = domain.AutoTTL // Proxied records use automatic TTL
	}
	return out
}

// envelope is the common Cloudflare API response format.
type envelope struct {
	Success    bool            `json:"success"`
	Errors     []apiMessage    `json:"errors"`
	Result     json.RawMessage `json:"result"`
	ResultInfo *resultInfo     `json:"result_info"`
}

type apiMessage struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type resultInfo struct {
	Page       int `json:"page"`
	TotalPages int `json:"total_pages"`
}

func (e envelope) errorText() string {
	parts := make([]string, len(e.Errors))
	for i, m := range e.Errors {
		parts[i] = fmt.Sprintf("%d: %s", m.Code, m.Message)
	}
	return strings.Join(parts, "; ")
}

// do calls the API and decodes the response's result into out.
// HTTP 404 becomes port.ErrNotFound, and success=false becomes an error carrying the Cloudflare error code and message.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) (*resultInfo, error) {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	op := method + " dns_records" + path

	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body) // Cannot fail: only fields of basic types
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return nil, fmt.Errorf("cloudflare %s: build request: %w", op, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("cloudflare %s: %w", op, err)
	}
	defer resp.Body.Close()

	var env envelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil, fmt.Errorf("cloudflare %s: status %d: decode response: %w", op, resp.StatusCode, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("cloudflare %s: %s: %w", op, env.errorText(), port.ErrNotFound)
	}
	if !env.Success || resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("cloudflare %s: status %d: %s", op, resp.StatusCode, env.errorText())
	}
	if out != nil {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return nil, fmt.Errorf("cloudflare %s: decode result: %w", op, err)
		}
	}
	return env.ResultInfo, nil
}
