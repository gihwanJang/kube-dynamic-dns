package testutil

import (
	"cmp"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// FakeRRSet은 가짜 벤더 서버에 저장된 RRSet이다. 이름·값은 벤더 표기 그대로이다.
// (Route 53·Google: "api.example.com." + 존 파일 rdata, Azure: 상대 이름 + Props)
type FakeRRSet struct {
	Name   string
	Type   string
	TTL    int
	Values []string
	Props  map[string]any // Azure 레코드 속성 (ARecords 등)
	// Route 53 전용: 별칭·라우팅 정책 레코드 (어댑터가 무시해야 한다)
	Alias         bool
	SetIdentifier string
}

// fakeZone은 가짜 벤더 서버들의 공통 상태이다.
type fakeZone struct {
	mu       sync.Mutex
	sets     []FakeRRSet
	failing  map[string]bool
	requests []string // "METHOD path"
}

// Seed는 RRSet을 직접 넣는다.
func (z *fakeZone) Seed(sets ...FakeRRSet) {
	z.mu.Lock()
	defer z.mu.Unlock()
	z.sets = append(z.sets, sets...)
}

// Sets는 저장된 RRSet 사본을 이름·타입 순으로 반환한다.
func (z *fakeZone) Sets() []FakeRRSet {
	z.mu.Lock()
	defer z.mu.Unlock()
	return sortedSets(z.sets)
}

// Find는 이름·타입이 같은 RRSet을 찾는다.
func (z *fakeZone) Find(name, typ string) (FakeRRSet, bool) {
	z.mu.Lock()
	defer z.mu.Unlock()
	i := z.index(z.sets, name, typ)
	if i < 0 {
		return FakeRRSet{}, false
	}
	return z.sets[i], true
}

// FailMethod는 이후 해당 HTTP 메서드의 API 요청을 실패시킨다 (토큰 발급 제외).
func (z *fakeZone) FailMethod(method string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.failing == nil {
		z.failing = map[string]bool{}
	}
	z.failing[method] = true
}

// Requests는 받은 API 요청("METHOD path")들이다.
func (z *fakeZone) Requests() []string {
	z.mu.Lock()
	defer z.mu.Unlock()
	return slices.Clone(z.requests)
}

func (z *fakeZone) index(sets []FakeRRSet, name, typ string) int {
	return slices.IndexFunc(sets, func(s FakeRRSet) bool { return strings.EqualFold(s.Name, name) && s.Type == typ })
}

func sortedSets(sets []FakeRRSet) []FakeRRSet {
	out := slices.Clone(sets)
	slices.SortFunc(out, func(a, b FakeRRSet) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Type, b.Type)) })
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// ---------------------------------------------------------------------------
// Route 53
// ---------------------------------------------------------------------------

// FakeRoute53은 Route 53 REST(XML) API의 RRSet 엔드포인트를 흉내 내는 테스트 서버이다.
//
//	GET  /2013-04-01/hostedzone/{id}/rrset?name=&type=   (PageSize개씩, NextRecordName/Type로 이어 받기)
//	POST /2013-04-01/hostedzone/{id}/rrset               (ChangeBatch: CREATE/UPSERT/DELETE, 원자적)
//
// SigV4 서명 자체는 검증하지 않고, Authorization 헤더의 Access Key만 확인한다.
type FakeRoute53 struct {
	fakeZone
	URL       string
	ZoneID    string
	AccessKey string
	PageSize  int
}

// NewFakeRoute53은 가짜 Route 53 서버를 띄운다.
func NewFakeRoute53(t *testing.T) *FakeRoute53 {
	t.Helper()
	f := &FakeRoute53{ZoneID: "ZTEST", AccessKey: "AKIDTEST", PageSize: 100}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

// UseCredentials는 AWS SDK가 이 가짜 서버의 Access Key를 쓰도록 환경 변수를 지정한다.
func (f *FakeRoute53) UseCredentials(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", f.AccessKey)
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
}

type r53Value struct {
	Value string `xml:"Value"`
}

func (s r53Set) values() []string {
	out := make([]string, len(s.Records))
	for i, r := range s.Records {
		out[i] = r.Value
	}
	return out
}

type r53Set struct {
	Name          string     `xml:"Name"`
	Type          string     `xml:"Type"`
	SetIdentifier string     `xml:"SetIdentifier,omitempty"`
	TTL           *int       `xml:"TTL,omitempty"`
	Records       []r53Value `xml:"ResourceRecords>ResourceRecord,omitempty"`
	AliasTarget   *struct {
		HostedZoneID string `xml:"HostedZoneId"`
		DNSName      string `xml:"DNSName"`
		Evaluate     bool   `xml:"EvaluateTargetHealth"`
	} `xml:"AliasTarget,omitempty"`
}

func (f *FakeRoute53) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)

	if !strings.Contains(r.Header.Get("Authorization"), "Credential="+f.AccessKey+"/") {
		r53Error(w, http.StatusForbidden, "InvalidClientTokenId", "The security token included in the request is invalid.")
		return
	}
	if f.failing[r.Method] {
		r53Error(w, http.StatusBadRequest, "InvalidInput", "injected failure")
		return
	}
	if strings.TrimSuffix(r.URL.Path, "/") != "/2013-04-01/hostedzone/"+f.ZoneID+"/rrset" {
		r53Error(w, http.StatusNotFound, "NoSuchHostedZone", "No hosted zone found: "+r.URL.Path)
		return
	}
	if r.Method == http.MethodGet {
		f.list(w, r)
		return
	}
	f.change(w, r)
}

func (f *FakeRoute53) list(w http.ResponseWriter, r *http.Request) {
	sets := sortedSets(f.sets)
	start := 0
	if name := r.URL.Query().Get("name"); name != "" {
		typ := r.URL.Query().Get("type")
		start = slices.IndexFunc(sets, func(s FakeRRSet) bool { return s.Name > name || (s.Name == name && s.Type >= typ) })
	}
	end := min(start+f.PageSize, len(sets))

	type resp struct {
		XMLName        xml.Name `xml:"https://route53.amazonaws.com/doc/2013-04-01/ ListResourceRecordSetsResponse"`
		Sets           []r53Set `xml:"ResourceRecordSets>ResourceRecordSet"`
		IsTruncated    bool     `xml:"IsTruncated"`
		NextRecordName string   `xml:"NextRecordName,omitempty"`
		NextRecordType string   `xml:"NextRecordType,omitempty"`
		MaxItems       int      `xml:"MaxItems"`
	}
	out := resp{MaxItems: f.PageSize, Sets: []r53Set{}}
	for _, s := range sets[start:end] {
		x := r53Set{Name: strings.ReplaceAll(s.Name, "*", `\052`), Type: s.Type, SetIdentifier: s.SetIdentifier}
		if s.Alias {
			x.AliasTarget = &struct {
				HostedZoneID string `xml:"HostedZoneId"`
				DNSName      string `xml:"DNSName"`
				Evaluate     bool   `xml:"EvaluateTargetHealth"`
			}{HostedZoneID: "Z2", DNSName: "lb.example.net."}
		} else {
			x.TTL = &s.TTL
			for _, v := range s.Values {
				x.Records = append(x.Records, r53Value{Value: v})
			}
		}
		out.Sets = append(out.Sets, x)
	}
	if end < len(sets) {
		out.IsTruncated, out.NextRecordName, out.NextRecordType = true, sets[end].Name, sets[end].Type
	}
	w.Header().Set("Content-Type", "text/xml")
	_ = xml.NewEncoder(w).Encode(out)
}

func (f *FakeRoute53) change(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Changes []struct {
			Action string `xml:"Action"`
			Set    r53Set `xml:"ResourceRecordSet"`
		} `xml:"ChangeBatch>Changes>Change"`
	}
	if err := xml.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Changes) == 0 {
		r53Error(w, http.StatusBadRequest, "InvalidInput", "invalid change batch")
		return
	}
	sets := slices.Clone(f.sets)
	for _, c := range req.Changes {
		s := FakeRRSet{Name: c.Set.Name, Type: c.Set.Type, TTL: *c.Set.TTL, Values: c.Set.values()}
		i := f.index(sets, s.Name, s.Type)
		switch {
		case c.Action == "UPSERT" && i >= 0:
			sets[i] = s
		case c.Action == "UPSERT", c.Action == "CREATE" && i < 0:
			sets = append(sets, s)
		case c.Action == "DELETE" && i >= 0 && sets[i].TTL == s.TTL && slices.Equal(sets[i].Values, s.Values):
			sets = slices.Delete(sets, i, i+1)
		default:
			r53Error(w, http.StatusBadRequest, "InvalidChangeBatch",
				fmt.Sprintf("Tried to %s resource record set [name='%s', type='%s'] but it was not found or does not match", c.Action, s.Name, s.Type))
			return
		}
	}
	f.sets = sets
	w.Header().Set("Content-Type", "text/xml")
	fmt.Fprint(w, `<ChangeResourceRecordSetsResponse xmlns="https://route53.amazonaws.com/doc/2013-04-01/">`+
		`<ChangeInfo><Id>/change/C1</Id><Status>PENDING</Status><SubmittedAt>2026-01-01T00:00:00Z</SubmittedAt></ChangeInfo>`+
		`</ChangeResourceRecordSetsResponse>`)
}

func r53Error(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "text/xml")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<ErrorResponse xmlns="https://route53.amazonaws.com/doc/2013-04-01/"><Error><Type>Sender</Type>`+
		`<Code>%s</Code><Message>%s</Message></Error><RequestId>req-1</RequestId></ErrorResponse>`, code, msg)
}

// ---------------------------------------------------------------------------
// Google Cloud DNS
// ---------------------------------------------------------------------------

// FakeGoogleDNS는 Cloud DNS API v1의 RRSet·Change 엔드포인트와 OAuth 토큰 엔드포인트를 흉내 내는 테스트 서버이다.
//
//	POST /token                                                (서비스 계정 JWT → 액세스 토큰)
//	GET  /projects/{p}/managedZones/{z}/rrsets?pageToken=      (PageSize개씩)
//	POST /projects/{p}/managedZones/{z}/changes                (additions/deletions, 원자적)
type FakeGoogleDNS struct {
	fakeZone
	URL      string
	Project  string
	Zone     string
	Token    string
	PageSize int
}

// NewFakeGoogleDNS는 가짜 Cloud DNS 서버를 띄운다.
func NewFakeGoogleDNS(t *testing.T) *FakeGoogleDNS {
	t.Helper()
	f := &FakeGoogleDNS{Project: "proj-1", Zone: "example-com", Token: "google-token", PageSize: 100}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

// UseCredentials는 이 서버의 /token을 쓰는 서비스 계정 키 파일을 만들고
// GOOGLE_APPLICATION_CREDENTIALS로 지정한다. project가 ""이면 키 파일에 프로젝트를 넣지 않는다.
func (f *FakeGoogleDNS) UseCredentials(t *testing.T, project string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	NoErr(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	NoErr(t, err)
	creds, _ := json.Marshal(map[string]string{
		"type":           "service_account",
		"project_id":     project,
		"private_key_id": "key-1",
		"private_key":    string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"client_email":   "dns@proj-1.iam.gserviceaccount.com",
		"client_id":      "123",
		"token_uri":      f.URL + "/token",
	})
	path := filepath.Join(t.TempDir(), "sa.json")
	NoErr(t, os.WriteFile(path, creds, 0o600))
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", path)
}

type googleRRSet struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	TTL     int      `json:"ttl"`
	RRDatas []string `json:"rrdatas"`
}

func (f *FakeGoogleDNS) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/token" {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || r.Form.Get("assertion") == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"access_token": f.Token, "token_type": "Bearer", "expires_in": 3600})
		return
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	googleError := func(status int, msg string) {
		writeJSON(w, status, map[string]any{"error": map[string]any{"code": status, "message": msg}})
	}
	if r.Header.Get("Authorization") != "Bearer "+f.Token {
		googleError(http.StatusUnauthorized, "Request had invalid authentication credentials.")
		return
	}
	if f.failing[r.Method] {
		googleError(http.StatusInternalServerError, "injected failure")
		return
	}
	prefix := "/projects/" + f.Project + "/managedZones/" + f.Zone
	switch {
	case r.Method == http.MethodGet && r.URL.Path == prefix+"/rrsets":
		start, _ := strconv.Atoi(r.URL.Query().Get("pageToken"))
		sets := sortedSets(f.sets)
		end := min(start+f.PageSize, len(sets))
		out := map[string]any{"kind": "dns#resourceRecordSetsListResponse"}
		page := []googleRRSet{}
		for _, s := range sets[start:end] {
			page = append(page, googleRRSet{Name: s.Name, Type: s.Type, TTL: s.TTL, RRDatas: s.Values})
		}
		out["rrsets"] = page
		if end < len(sets) {
			out["nextPageToken"] = strconv.Itoa(end)
		}
		writeJSON(w, http.StatusOK, out)
	case r.Method == http.MethodPost && r.URL.Path == prefix+"/changes":
		var req struct {
			Additions []googleRRSet `json:"additions"`
			Deletions []googleRRSet `json:"deletions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		sets := slices.Clone(f.sets)
		for _, d := range req.Deletions {
			i := f.index(sets, d.Name, d.Type)
			if i < 0 || sets[i].TTL != d.TTL || !slices.Equal(sets[i].Values, d.RRDatas) {
				googleError(http.StatusPreconditionFailed, "Precondition not met for 'entity.change.deletions["+d.Name+"]'")
				return
			}
			sets = slices.Delete(sets, i, i+1)
		}
		for _, a := range req.Additions {
			if f.index(sets, a.Name, a.Type) >= 0 {
				googleError(http.StatusConflict, "The resource 'entity.change.additions["+a.Name+"]' named '"+a.Name+"' already exists")
				return
			}
			sets = append(sets, FakeRRSet{Name: a.Name, Type: a.Type, TTL: a.TTL, Values: a.RRDatas})
		}
		f.sets = sets
		writeJSON(w, http.StatusOK, map[string]any{"kind": "dns#change", "id": "1", "status": "pending"})
	default:
		googleError(http.StatusNotFound, "The requested URL "+r.URL.Path+" was not found.")
	}
}

// ---------------------------------------------------------------------------
// Azure DNS
// ---------------------------------------------------------------------------

// FakeAzureDNS는 Azure DNS(ARM) 레코드 집합 API와 Microsoft Entra ID 토큰 엔드포인트를 흉내 내는 테스트 서버이다.
//
//	POST   /{tenant}/oauth2/v2.0/token                     (client_secret 또는 client_assertion)
//	GET    {zone}/recordsets?api-version=&$skipToken=      (PageSize개씩, nextLink)
//	PUT    {zone}/{TYPE}/{상대 이름}?api-version=
//	DELETE {zone}/{TYPE}/{상대 이름}?api-version=
//
// {zone} = /subscriptions/{s}/resourceGroups/{rg}/providers/Microsoft.Network/dnsZones/{zone}
// RRSet은 FakeRRSet.Name(상대 이름, 존 자신은 "@")·Type·TTL·Props로 저장한다.
type FakeAzureDNS struct {
	fakeZone
	URL           string
	Tenant        string
	ClientID      string
	ClientSecret  string
	Assertion     string // Workload Identity 토큰 파일 내용
	Token         string
	Subscription  string
	ResourceGroup string
	Zone          string
	PageSize      int
	TokenRequests int
}

// NewFakeAzureDNS는 가짜 Azure DNS 서버를 띄운다.
func NewFakeAzureDNS(t *testing.T) *FakeAzureDNS {
	t.Helper()
	f := &FakeAzureDNS{
		Tenant: "tenant-1", ClientID: "client-1", ClientSecret: "client-secret", Assertion: "federated-jwt",
		Token: "azure-token", Subscription: "sub-1", ResourceGroup: "rg-1", Zone: "example.com", PageSize: 100,
	}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

const azureAPIVersion = "2018-05-01"

func (f *FakeAzureDNS) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/"+f.Tenant+"/oauth2/v2.0/token" {
		f.token(w, r)
		return
	}
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	azureError := func(status int, code, msg string) {
		writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": msg}})
	}
	if r.Header.Get("Authorization") != "Bearer "+f.Token {
		azureError(http.StatusUnauthorized, "AuthenticationFailed", "Authentication failed.")
		return
	}
	if f.failing[r.Method] {
		azureError(http.StatusInternalServerError, "InternalServerError", "injected failure")
		return
	}
	if r.URL.Query().Get("api-version") != azureAPIVersion {
		azureError(http.StatusBadRequest, "InvalidApiVersionParameter", "bad api-version")
		return
	}
	prefix := "/subscriptions/" + f.Subscription + "/resourceGroups/" + f.ResourceGroup +
		"/providers/Microsoft.Network/dnsZones/" + f.Zone
	rest, ok := strings.CutPrefix(r.URL.Path, prefix+"/")
	if !ok {
		azureError(http.StatusNotFound, "ResourceNotFound", "zone not found")
		return
	}
	if rest == "recordsets" && r.Method == http.MethodGet {
		f.list(w, r, prefix)
		return
	}
	typ, name, _ := strings.Cut(rest, "/")
	i := f.index(f.sets, name, typ)
	switch r.Method {
	case http.MethodPut:
		var body struct {
			Properties map[string]any `json:"properties"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		ttl, _ := body.Properties["TTL"].(float64)
		delete(body.Properties, "TTL")
		s := FakeRRSet{Name: name, Type: typ, TTL: int(ttl), Props: body.Properties}
		if i >= 0 {
			f.sets[i] = s
		} else {
			f.sets = append(f.sets, s)
		}
		writeJSON(w, http.StatusOK, f.toJSON(s))
	case http.MethodDelete:
		if i < 0 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		f.sets = slices.Delete(f.sets, i, i+1)
		w.WriteHeader(http.StatusOK)
	default:
		azureError(http.StatusMethodNotAllowed, "MethodNotAllowed", r.Method)
	}
}

func (f *FakeAzureDNS) token(w http.ResponseWriter, r *http.Request) {
	f.TokenRequests++
	_ = r.ParseForm()
	secretOK := r.Form.Get("client_secret") == f.ClientSecret
	assertionOK := r.Form.Get("client_assertion_type") == "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" &&
		r.Form.Get("client_assertion") == f.Assertion
	if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != f.ClientID ||
		r.Form.Get("scope") != f.URL+"/.default" || (!secretOK && !assertionOK) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client", "error_description": "bad credentials"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"access_token": f.Token, "token_type": "Bearer", "expires_in": 3600})
}

func (f *FakeAzureDNS) list(w http.ResponseWriter, r *http.Request, prefix string) {
	start, _ := strconv.Atoi(r.URL.Query().Get("$skipToken"))
	sets := sortedSets(f.sets)
	end := min(start+f.PageSize, len(sets))
	page := []map[string]any{}
	for _, s := range sets[start:end] {
		page = append(page, f.toJSON(s))
	}
	out := map[string]any{"value": page}
	if end < len(sets) {
		out["nextLink"] = f.URL + prefix + "/recordsets?api-version=" + azureAPIVersion + "&$skipToken=" + strconv.Itoa(end)
	}
	writeJSON(w, http.StatusOK, out)
}

func (f *FakeAzureDNS) toJSON(s FakeRRSet) map[string]any {
	fqdn := f.Zone + "."
	if s.Name != "@" {
		fqdn = s.Name + "." + fqdn
	}
	props := map[string]any{"fqdn": fqdn, "TTL": s.TTL}
	for k, v := range s.Props {
		props[k] = v
	}
	return map[string]any{
		"id":         "/zones/" + f.Zone + "/" + s.Type + "/" + s.Name,
		"name":       s.Name,
		"type":       "Microsoft.Network/dnszones/" + s.Type,
		"properties": props,
	}
}
