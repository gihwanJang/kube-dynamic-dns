// Package azure implements port.DNSProvider on Azure DNS (the Azure Resource Manager REST API).
//
// The API works on RRSets, so this package builds on rrset.Provider (see the rrset package docs for per-value IDs and Comments).
// Each Provider manages a single DNS zone. The REST API is called with net/http, without an SDK.
//
// Authentication uses a Microsoft Entra ID service principal:
//   - Client secret: AZURE_TENANT_ID, AZURE_CLIENT_ID, AZURE_CLIENT_SECRET
//   - AKS Workload Identity: AZURE_TENANT_ID, AZURE_CLIENT_ID, AZURE_FEDERATED_TOKEN_FILE (injected by the webhook)
//
// Required permission: the "DNS Zone Contributor" role on the DNS zone.
//
// Note: Azure DNS PUTs/DELETEs RRSets one at a time, so changes are not atomic.
// Rewriting an RRSet does not preserve the record set's metadata (tags).
package azure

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
	"os"
	"strconv"
	"strings"
	"time"

	"kube-dynamic-dns/internal/adapter/dns/rrset"
	"kube-dynamic-dns/internal/domain"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

const (
	// DefaultBaseURL is the default Azure Resource Manager endpoint (public cloud).
	DefaultBaseURL = "https://management.azure.com"
	// DefaultAuthorityHost is the default Microsoft Entra ID endpoint (public cloud).
	DefaultAuthorityHost = "https://login.microsoftonline.com"
	// apiVersion is the Azure DNS REST API version.
	apiVersion = "2018-05-01"
	// jwtBearer is the assertion type used to send a Workload Identity token as client_assertion.
	jwtBearer = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
)

// Config holds the Azure DNS settings.
type Config struct {
	TenantID           string
	ClientID           string
	ClientSecret       string // One of ClientSecret or FederatedTokenFile
	FederatedTokenFile string // Workload Identity token file (re-read on every request)
	AuthorityHost      string // Defaults to DefaultAuthorityHost when empty

	SubscriptionID string
	ResourceGroup  string
	Zone           string // DNS zone name, i.e. the domain (e.g. "example.com")
	BaseURL        string // Defaults to DefaultBaseURL when empty
}

// Backend is the Azure DNS RRSet API.
type Backend struct {
	zone    string // Lowercase domain
	baseURL string // .../dnsZones/{zone}
	http    *http.Client
}

var _ rrset.Backend = (*Backend)(nil)

// New creates an Azure DNS Provider. Token acquisition and API calls happen on the first request.
func New(ctx context.Context, cfg Config) (*rrset.Provider, error) {
	if cfg.ClientSecret == "" && cfg.FederatedTokenFile == "" {
		return nil, errors.New("azure dns: client secret or federated token file is required")
	}
	base := strings.TrimRight(cmp.Or(cfg.BaseURL, DefaultBaseURL), "/")
	cc := clientcredentials.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		TokenURL:     strings.TrimRight(cmp.Or(cfg.AuthorityHost, DefaultAuthorityHost), "/") + "/" + url.PathEscape(cfg.TenantID) + "/oauth2/v2.0/token",
		Scopes:       []string{base + "/.default"},
		AuthStyle:    oauth2.AuthStyleInParams,
	}
	var src oauth2.TokenSource = &assertionSource{ctx: ctx, cfg: cc, file: cfg.FederatedTokenFile}
	if cfg.ClientSecret != "" {
		src = cc.TokenSource(ctx)
	}
	zone := rrset.NormalizeName(cfg.Zone)
	return rrset.New(&Backend{
		zone: zone,
		baseURL: base + "/subscriptions/" + url.PathEscape(cfg.SubscriptionID) +
			"/resourceGroups/" + url.PathEscape(cfg.ResourceGroup) +
			"/providers/Microsoft.Network/dnsZones/" + url.PathEscape(zone),
		http: &http.Client{
			Timeout:   30 * time.Second,
			Transport: &oauth2.Transport{Source: oauth2.ReuseTokenSource(nil, src), Base: http.DefaultTransport},
		},
	}), nil
}

// assertionSource obtains access tokens by sending the Workload Identity token file as client_assertion.
// The file is rotated periodically, so it is re-read every time a token is requested.
type assertionSource struct {
	ctx  context.Context
	cfg  clientcredentials.Config
	file string
}

func (s *assertionSource) Token() (*oauth2.Token, error) {
	assertion, err := os.ReadFile(s.file)
	if err != nil {
		return nil, fmt.Errorf("azure dns: read federated token: %w", err)
	}
	cfg := s.cfg
	cfg.EndpointParams = url.Values{
		"client_assertion_type": {jwtBearer},
		"client_assertion":      {strings.TrimSpace(string(assertion))},
	}
	return cfg.Token(s.ctx)
}

// --- API representation ---

type apiRecordSet struct {
	Name       string   `json:"name,omitempty"`
	Type       string   `json:"type,omitempty"`
	Properties apiProps `json:"properties"`
}

type apiProps struct {
	FQDN  string    `json:"fqdn,omitempty"`
	TTL   int       `json:"TTL"`
	A     []apiA    `json:"ARecords,omitempty"`
	AAAA  []apiAAAA `json:"AAAARecords,omitempty"`
	CNAME *apiCNAME `json:"CNAMERecord,omitempty"`
	MX    []apiMX   `json:"MXRecords,omitempty"`
	NS    []apiNS   `json:"NSRecords,omitempty"`
	PTR   []apiPTR  `json:"PTRRecords,omitempty"`
	SRV   []apiSRV  `json:"SRVRecords,omitempty"`
	TXT   []apiTXT  `json:"TXTRecords,omitempty"`
}

type apiA struct {
	IPv4 string `json:"ipv4Address"`
}
type apiAAAA struct {
	IPv6 string `json:"ipv6Address"`
}
type apiCNAME struct {
	CNAME string `json:"cname"`
}
type apiMX struct {
	Preference int    `json:"preference"`
	Exchange   string `json:"exchange"`
}
type apiNS struct {
	NSDName string `json:"nsdname"`
}
type apiPTR struct {
	PTRDName string `json:"ptrdname"`
}
type apiSRV struct {
	Priority int    `json:"priority"`
	Weight   int    `json:"weight"`
	Port     int    `json:"port"`
	Target   string `json:"target"`
}
type apiTXT struct {
	Value []string `json:"value"`
}

func (b *Backend) List(ctx context.Context) ([]rrset.RRSet, error) {
	var out []rrset.RRSet
	next := b.baseURL + "/recordsets?" + url.Values{"api-version": {apiVersion}, "$top": {"1000"}}.Encode()
	for next != "" {
		var page struct {
			Value    []apiRecordSet `json:"value"`
			NextLink string         `json:"nextLink"`
		}
		if err := b.do(ctx, http.MethodGet, next, nil, &page); err != nil {
			return nil, err
		}
		for _, rs := range page.Value {
			typ := domain.RecordType(rs.Type[strings.LastIndex(rs.Type, "/")+1:])
			if !typ.IsValid() {
				continue // SOA, CAA, etc.
			}
			name := rrset.NormalizeName(rs.Properties.FQDN)
			out = append(out, rrset.RRSet{Name: name, Type: typ, TTL: rs.Properties.TTL, Values: fromAPI(typ, rs.Properties)})
		}
		next = page.NextLink
	}
	return out, nil
}

// Apply applies changes one at a time (PUT for create/replace, DELETE for delete). It stops at the first failure.
func (b *Backend) Apply(ctx context.Context, changes []rrset.Change) error {
	for _, c := range changes {
		s := c.New
		if s == nil {
			s = c.Old
		}
		u := b.baseURL + "/" + string(s.Type) + "/" + url.PathEscape(b.relativeName(s.Name)) + "?api-version=" + apiVersion
		if c.New == nil {
			if err := b.do(ctx, http.MethodDelete, u, nil, nil); err != nil {
				return err
			}
			continue
		}
		props, err := toAPI(*c.New)
		if err != nil {
			return fmt.Errorf("azure dns %s %s: %w", s.Type, s.Name, err)
		}
		if err := b.do(ctx, http.MethodPut, u, apiRecordSet{Properties: props}, nil); err != nil {
			return err
		}
	}
	return nil
}

// relativeName converts an FQDN to a name relative to the zone ("@" for the zone apex).
func (b *Backend) relativeName(name string) string {
	if name == b.zone {
		return "@"
	}
	return strings.TrimSuffix(name, "."+b.zone)
}

func fromAPI(typ domain.RecordType, p apiProps) []string {
	var out []string
	switch typ {
	case domain.RecordTypeA:
		for _, r := range p.A {
			out = append(out, r.IPv4)
		}
	case domain.RecordTypeAAAA:
		for _, r := range p.AAAA {
			out = append(out, r.IPv6)
		}
	case domain.RecordTypeCNAME:
		if p.CNAME != nil {
			out = append(out, strings.TrimSuffix(p.CNAME.CNAME, "."))
		}
	case domain.RecordTypeMX:
		for _, r := range p.MX {
			out = append(out, fmt.Sprintf("%d %s", r.Preference, strings.TrimSuffix(r.Exchange, ".")))
		}
	case domain.RecordTypeNS:
		for _, r := range p.NS {
			out = append(out, strings.TrimSuffix(r.NSDName, "."))
		}
	case domain.RecordTypePTR:
		for _, r := range p.PTR {
			out = append(out, strings.TrimSuffix(r.PTRDName, "."))
		}
	case domain.RecordTypeSRV:
		for _, r := range p.SRV {
			out = append(out, fmt.Sprintf("%d %d %d %s", r.Priority, r.Weight, r.Port, strings.TrimSuffix(r.Target, ".")))
		}
	case domain.RecordTypeTXT:
		for _, r := range p.TXT {
			out = append(out, strings.Join(r.Value, ""))
		}
	}
	return out
}

// toAPI converts an RRSet to Azure record set properties.
// MX must be in "priority host" form and SRV in "priority weight port target" form.
func toAPI(s rrset.RRSet) (apiProps, error) {
	p := apiProps{TTL: s.TTL}
	if s.Type == domain.RecordTypeCNAME && len(s.Values) > 1 {
		return p, errors.New("a CNAME record set can have only one value")
	}
	for _, v := range s.Values {
		switch s.Type {
		case domain.RecordTypeA:
			p.A = append(p.A, apiA{IPv4: v})
		case domain.RecordTypeAAAA:
			p.AAAA = append(p.AAAA, apiAAAA{IPv6: v})
		case domain.RecordTypeCNAME:
			p.CNAME = &apiCNAME{CNAME: v}
		case domain.RecordTypeNS:
			p.NS = append(p.NS, apiNS{NSDName: v})
		case domain.RecordTypePTR:
			p.PTR = append(p.PTR, apiPTR{PTRDName: v})
		case domain.RecordTypeTXT:
			p.TXT = append(p.TXT, apiTXT{Value: rrset.SplitTXT(v)})
		case domain.RecordTypeMX:
			n, err := numbers(v, 1)
			if err != nil {
				return p, fmt.Errorf("MX content %q must be \"<preference> <exchange>\"", v)
			}
			p.MX = append(p.MX, apiMX{Preference: n[0], Exchange: lastField(v)})
		case domain.RecordTypeSRV:
			n, err := numbers(v, 3)
			if err != nil {
				return p, fmt.Errorf("SRV content %q must be \"<priority> <weight> <port> <target>\"", v)
			}
			p.SRV = append(p.SRV, apiSRV{Priority: n[0], Weight: n[1], Port: n[2], Target: lastField(v)})
		}
	}
	return p, nil
}

// numbers reads the first k integers from content in the form "n1 ... nk name".
func numbers(content string, k int) ([]int, error) {
	fields := strings.Fields(content)
	if len(fields) != k+1 {
		return nil, errors.New("wrong number of fields")
	}
	out := make([]int, k)
	for i := range k {
		n, err := strconv.Atoi(fields[i])
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}

func lastField(s string) string {
	fields := strings.Fields(s)
	return strings.TrimSuffix(fields[len(fields)-1], ".")
}

// do calls the API and decodes the JSON response into out. For non-2xx responses it returns an error carrying the Azure error code and message.
func (b *Backend) do(ctx context.Context, method, u string, body, out any) error {
	op := "azure dns " + method + " " + strings.SplitN(strings.TrimPrefix(u, b.baseURL), "?", 2)[0]
	var reader io.Reader
	if body != nil {
		buf, _ := json.Marshal(body) // Cannot fail: only fields of basic types
		reader = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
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
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("%s: status %d: %s: %s", op, resp.StatusCode, e.Error.Code, e.Error.Message)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("%s: decode response: %w", op, err)
		}
	}
	return nil
}
