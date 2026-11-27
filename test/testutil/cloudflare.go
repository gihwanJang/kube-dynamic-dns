package testutil

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// FakeCloudflare는 Cloudflare API v4의 DNS 레코드 엔드포인트를 흉내 내는 테스트 서버이다.
//
//	GET    /zones/{zone}/dns_records?name.exact=&type=&page=&per_page=
//	GET    /zones/{zone}/dns_records/{id}
//	POST   /zones/{zone}/dns_records
//	PUT    /zones/{zone}/dns_records/{id}
//	DELETE /zones/{zone}/dns_records/{id}
//
// 응답은 실제 API와 같은 {success, errors, result, result_info} 형식이다.
type FakeCloudflare struct {
	URL    string
	Token  string
	ZoneID string

	mu       sync.Mutex
	failing  map[string]bool // 실패시킬 HTTP 메서드
	nextID   int
	records  []FakeRecord
	Requests []FakeRequest // 받은 요청 기록 (검증용)
}

// FakeRecord는 가짜 서버에 저장된 레코드이다.
type FakeRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied bool   `json:"proxied"`
	Comment string `json:"comment,omitempty"`
}

// FakeRequest는 가짜 서버가 받은 요청이다.
type FakeRequest struct {
	Method string
	Path   string
	Query  string
	Body   map[string]any
}

// NewFakeCloudflare는 가짜 Cloudflare 서버를 띄운다. 테스트 종료 시 닫힌다.
func NewFakeCloudflare(t *testing.T) *FakeCloudflare {
	t.Helper()
	f := &FakeCloudflare{Token: "test-token", ZoneID: "zone-1"}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

// Records는 현재 저장된 레코드 사본을 반환한다.
func (f *FakeCloudflare) Records() []FakeRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.records)
}

// RequestCount는 지금까지 받은 요청 수이다.
func (f *FakeCloudflare) RequestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.Requests)
}

// SetToken은 서버가 허용하는 토큰을 바꾼다 (토큰 교체·인증 실패 시나리오용).
func (f *FakeCloudflare) SetToken(token string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Token = token
}

// FailMethod는 이후 해당 HTTP 메서드 요청을 500으로 실패시킨다 (부분 실패 시나리오용).
func (f *FakeCloudflare) FailMethod(method string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failing == nil {
		f.failing = map[string]bool{}
	}
	f.failing[method] = true
}

// Seed는 레코드를 직접 넣는다.
func (f *FakeCloudflare) Seed(r FakeRecord) FakeRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	r.ID = fmt.Sprintf("rec-%d", f.nextID)
	f.records = append(f.records, r)
	return r
}

func (f *FakeCloudflare) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.Requests = append(f.Requests, FakeRequest{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body})

	if r.Header.Get("Authorization") != "Bearer "+f.Token {
		fail(w, http.StatusForbidden, 10000, "Authentication error")
		return
	}
	if f.failing[r.Method] {
		fail(w, http.StatusInternalServerError, 10001, "injected failure")
		return
	}
	prefix := "/zones/" + f.ZoneID + "/dns_records"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		fail(w, http.StatusNotFound, 7003, "Could not route to "+r.URL.Path)
		return
	}
	id := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, prefix), "/")

	switch {
	case r.Method == http.MethodGet && id == "":
		f.list(w, r)
	case r.Method == http.MethodPost && id == "":
		f.create(w, body)
	case r.Method == http.MethodGet:
		f.withRecord(w, id, func(i int) { ok(w, f.records[i], nil) })
	case r.Method == http.MethodPut:
		f.withRecord(w, id, func(i int) {
			f.records[i] = toFake(id, body)
			ok(w, f.records[i], nil)
		})
	case r.Method == http.MethodDelete:
		f.withRecord(w, id, func(i int) {
			f.records = slices.Delete(f.records, i, i+1)
			ok(w, map[string]string{"id": id}, nil)
		})
	default:
		fail(w, http.StatusMethodNotAllowed, 10405, "method not allowed")
	}
}

func (f *FakeCloudflare) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var matched []FakeRecord
	for _, rec := range f.records {
		if n := q.Get("name.exact"); n != "" && rec.Name != n {
			continue
		}
		if t := q.Get("type"); t != "" && rec.Type != t {
			continue
		}
		matched = append(matched, rec)
	}

	page, _ := strconv.Atoi(q.Get("page"))
	perPage, _ := strconv.Atoi(q.Get("per_page"))
	page, perPage = max(page, 1), max(perPage, 1)
	totalPages := max((len(matched)+perPage-1)/perPage, 1)
	start := min((page-1)*perPage, len(matched))
	end := min(start+perPage, len(matched))

	result := matched[start:end]
	if result == nil {
		result = []FakeRecord{}
	}
	ok(w, result, map[string]int{"page": page, "per_page": perPage, "total_pages": totalPages, "total_count": len(matched)})
}

func (f *FakeCloudflare) create(w http.ResponseWriter, body map[string]any) {
	rec := toFake("", body)
	for _, existing := range f.records {
		if existing.Name == rec.Name && existing.Type == rec.Type && existing.Content == rec.Content {
			fail(w, http.StatusBadRequest, 81058, "An identical record already exists.")
			return
		}
	}
	f.nextID++
	rec.ID = fmt.Sprintf("rec-%d", f.nextID)
	f.records = append(f.records, rec)
	ok(w, rec, nil)
}

func (f *FakeCloudflare) withRecord(w http.ResponseWriter, id string, fn func(i int)) {
	i := slices.IndexFunc(f.records, func(r FakeRecord) bool { return r.ID == id })
	if i < 0 {
		fail(w, http.StatusNotFound, 81044, "Record does not exist.")
		return
	}
	fn(i)
}

func toFake(id string, body map[string]any) FakeRecord {
	str := func(k string) string { s, _ := body[k].(string); return s }
	ttl, _ := body["ttl"].(float64)
	proxied, _ := body["proxied"].(bool)
	return FakeRecord{ID: id, Name: str("name"), Type: str("type"), Content: str("content"), TTL: int(ttl), Proxied: proxied, Comment: str("comment")}
}

func ok(w http.ResponseWriter, result any, info any) {
	resp := map[string]any{"success": true, "errors": []any{}, "messages": []any{}, "result": result}
	if info != nil {
		resp["result_info"] = info
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func fail(w http.ResponseWriter, status, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"success": false, "errors": []any{map[string]any{"code": code, "message": msg}}, "messages": []any{}, "result": nil,
	})
}
