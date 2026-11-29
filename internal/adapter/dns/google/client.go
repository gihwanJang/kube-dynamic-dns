// Package google implements port.DNSProvider on the Google Cloud DNS API v1.
//
// The API works on RRSets, so this package builds on rrset.Provider (see the rrset package docs for per-value IDs and Comments).
// Each Provider manages a single managed zone. The REST API is called with net/http, without an SDK.
//
// Authentication uses Application Default Credentials: GOOGLE_APPLICATION_CREDENTIALS (service account key file),
// GKE Workload Identity or the GCE metadata server, or gcloud user credentials.
// Required permissions: roles/dns.admin, or dns.resourceRecordSets.* and dns.changes.create (on the managed zone).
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

// DefaultBaseURL is the default Cloud DNS API v1 endpoint.
const DefaultBaseURL = "https://dns.googleapis.com/dns/v1"

// Scope is the Cloud DNS read/write OAuth scope.
const Scope = "https://www.googleapis.com/auth/ndev.clouddns.readwrite"

// Config holds the Cloud DNS settings.
type Config struct {
	Project     string // Defaults to the credentials' project when empty
	ManagedZone string // Managed zone name (the zone resource name, not the domain, e.g. "example-com")
	BaseURL     string // Defaults to DefaultBaseURL when empty
}

// Backend is the Cloud DNS RRSet API.
type Backend struct {
	baseURL string // .../projects/{project}/managedZones/{zone}
	http    *http.Client
}

var _ rrset.Backend = (*Backend)(nil)

// New creates a Cloud DNS Provider using Application Default Credentials.
// It only locates the credentials; token acquisition and API calls happen on the first request.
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

// apiRRSet is the JSON representation of a Cloud DNS ResourceRecordSet.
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

// Apply applies the changes atomically as a single Change. A replacement is a deletion of the old RRSet plus an addition of the new one.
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

// do calls the API and decodes the JSON response into out. For non-2xx responses it returns an error carrying the Google error message.
func (b *Backend) do(ctx context.Context, method, path string, body, out any) error {
	op := "google dns " + method + " " + strings.SplitN(path, "?", 2)[0]
	var reader io.Reader
	if body != nil {
		buf, _ := json.Marshal(body) // Cannot fail: only fields of basic types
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
