// Package google은 Google Cloud DNS API v1로 port.DNSProvider를 구현한다.
//
// RRSet 단위 API이므로 rrset.Provider 위에서 동작한다 (값별 ID·Comment는 rrset 패키지 설명 참고).
// 하나의 Provider는 하나의 Managed Zone을 관리한다. REST API는 SDK 없이 net/http로 호출한다.
//
// 인증은 Application Default Credentials를 쓴다: GOOGLE_APPLICATION_CREDENTIALS(서비스 계정 키 파일),
// GKE Workload Identity·GCE 메타데이터 서버, gcloud 사용자 자격 증명.
// 필요한 권한: roles/dns.admin 또는 dns.resourceRecordSets.*, dns.changes.create (해당 Managed Zone).
package google

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kube-dynamic-dns/internal/adapter/dns/rrset"
	"kube-dynamic-dns/internal/domain"

	"golang.org/x/oauth2"
	googleauth "golang.org/x/oauth2/google"
)

// DefaultBaseURL은 Cloud DNS API v1 기본 주소이다.
const DefaultBaseURL = "https://dns.googleapis.com/dns/v1"

// Scope는 Cloud DNS 읽기·쓰기 OAuth 범위이다.
const Scope = "https://www.googleapis.com/auth/ndev.clouddns.readwrite"

// Config는 Cloud DNS 설정이다.
type Config struct {
	Project     string // 비우면 자격 증명의 프로젝트
	ManagedZone string // Managed Zone 이름 (도메인이 아니라 존 리소스 이름, 예: "example-com")
	BaseURL     string // 비우면 DefaultBaseURL
}

// Backend는 Cloud DNS RRSet API이다.
type Backend struct {
	baseURL string // .../projects/{project}/managedZones/{zone}
	http    *http.Client
}

var _ rrset.Backend = (*Backend)(nil)

// New는 Application Default Credentials로 Cloud DNS Provider를 생성한다.
// 자격 증명을 찾기만 하고, 토큰 발급과 API 호출은 첫 요청 때 한다.
func New(ctx context.Context, cfg Config) (*rrset.Provider, error) {
	creds, err := googleauth.FindDefaultCredentials(ctx, Scope)
	if err != nil {
		return nil, fmt.Errorf("google dns: find default credentials: %w", err)
	}
	project := cmp.Or(cfg.Project, creds.ProjectID)
	if project == "" {
		return nil, errors.New("google dns: project is not set and credentials have no project")
	}
	base := strings.TrimRight(cmp.Or(cfg.BaseURL, DefaultBaseURL), "/")
	return rrset.New(&Backend{
		baseURL: base + "/projects/" + url.PathEscape(project) + "/managedZones/" + url.PathEscape(cfg.ManagedZone),
		http: &http.Client{
			Timeout:   30 * time.Second,
			Transport: &oauth2.Transport{Source: creds.TokenSource, Base: http.DefaultTransport},
		},
	}), nil
}

// apiRRSet은 Cloud DNS ResourceRecordSet JSON 표현이다.
type apiRRSet struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	TTL     int      `json:"ttl"`
	RRDatas []string `json:"rrdatas"`
}

func (b *Backend) List(ctx context.Context) ([]rrset.RRSet, error) {
	var out []rrset.RRSet
	token := ""
	for {
		q := url.Values{"maxResults": {"1000"}}
		if token != "" {
			q.Set("pageToken", token)
		}
		var page struct {
			RRSets        []apiRRSet `json:"rrsets"`
			NextPageToken string     `json:"nextPageToken"`
		}
		if err := b.do(ctx, http.MethodGet, "/rrsets?"+q.Encode(), nil, &page); err != nil {
			return nil, err
		}
		for _, rs := range page.RRSets {
			typ := domain.RecordType(rs.Type)
			s := rrset.RRSet{Name: rrset.NormalizeName(rs.Name), Type: typ, TTL: rs.TTL}
			for _, d := range rs.RRDatas {
				s.Values = append(s.Values, rrset.FromRData(typ, d))
			}
			out = append(out, s)
		}
		if page.NextPageToken == "" {
			return out, nil
		}
		token = page.NextPageToken
	}
}

// Apply는 변경을 Change 하나로 원자적으로 적용한다. 교체는 기존 RRSet 삭제 + 새 RRSet 추가이다.
func (b *Backend) Apply(ctx context.Context, changes []rrset.Change) error {
	body := struct {
		Additions []apiRRSet `json:"additions,omitempty"`
		Deletions []apiRRSet `json:"deletions,omitempty"`
	}{}
	for _, c := range changes {
		if c.Old != nil {
			body.Deletions = append(body.Deletions, toAPI(*c.Old))
		}
		if c.New != nil {
			body.Additions = append(body.Additions, toAPI(*c.New))
		}
	}
	return b.do(ctx, http.MethodPost, "/changes", body, nil)
}

func toAPI(s rrset.RRSet) apiRRSet {
	out := apiRRSet{Name: rrset.FQDN(s.Name), Type: string(s.Type), TTL: s.TTL, RRDatas: []string{}}
	for _, v := range s.Values {
		out.RRDatas = append(out.RRDatas, rrset.ToRData(s.Type, v))
	}
	return out
}

// do는 API를 호출하고 응답 JSON을 out에 채운다. 2xx가 아니면 Google 오류 메시지를 담은 오류를 반환한다.
func (b *Backend) do(ctx context.Context, method, path string, body, out any) error {
	op := "google dns " + method + " " + strings.SplitN(path, "?", 2)[0]
	var reader io.Reader
	if body != nil {
		buf, _ := json.Marshal(body) // 기본 타입 필드만 있어 실패하지 않는다
		reader = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, b.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("%s: build request: %w", op, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusBadRequest {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("%s: status %d: %s", op, resp.StatusCode, e.Error.Message)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("%s: decode response: %w", op, err)
		}
	}
	return nil
}
