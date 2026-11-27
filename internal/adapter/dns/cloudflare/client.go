// Package cloudflare는 Cloudflare API v4로 port.DNSProvider를 구현한다.
//
// SDK 없이 net/http로 직접 호출한다. 하나의 Client는 하나의 Zone을 관리한다.
// 인증은 API Token(Bearer)을 사용하며, 토큰에는 해당 Zone의 "DNS:Edit" 권한이 필요하다.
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

// DefaultBaseURL은 Cloudflare API v4 기본 주소이다.
const DefaultBaseURL = "https://api.cloudflare.com/client/v4"

// perPage는 목록 조회 시 페이지 크기이다.
const perPage = 100

// Config는 Client 설정이다.
type Config struct {
	APIToken string // "DNS:Edit" 권한이 있는 API Token
	ZoneID   string // 관리할 Zone ID
	BaseURL  string // 비우면 DefaultBaseURL
	// Proxied가 true면 프록시 가능한 타입(A/AAAA/CNAME)을 Cloudflare 프록시(주황 구름)로 만든다.
	// 프록시 레코드는 TTL이 항상 자동(1)이다.
	Proxied bool
	// HTTPClient를 비우면 제한 시간 30초인 기본 클라이언트를 쓴다.
	HTTPClient *http.Client
}

// Client는 Cloudflare DNS 레코드 API 클라이언트이다.
type Client struct {
	token   string
	baseURL string
	proxied bool
	http    *http.Client
}

var _ port.DNSProvider = (*Client)(nil)

// New는 Client를 생성한다.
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

// apiRecord는 Cloudflare DNS 레코드 JSON 표현이다.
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
	// 프록시는 A/AAAA/CNAME만 가능하며, 다른 타입에 proxied를 보내면 API가 거부한다.
	if c.proxied && (r.Type.UsesTargets() || r.Type == domain.RecordTypeCNAME) {
		proxied := true
		out.Proxied = &proxied
		out.TTL = domain.AutoTTL // 프록시 레코드는 TTL 자동
	}
	return out
}

// envelope는 Cloudflare API 공통 응답 형식이다.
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

// do는 API를 호출하고 응답의 result를 out에 채운다.
// HTTP 404는 port.ErrNotFound로, success=false는 Cloudflare 오류 코드·메시지를 담은 오류로 바꾼다.
func (c *Client) do(ctx context.Context, method, path string, query url.Values, body, out any) (*resultInfo, error) {
	u := c.baseURL + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	op := method + " dns_records" + path

	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body) // 기본 타입 필드만 있어 실패하지 않는다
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
