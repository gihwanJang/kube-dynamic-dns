package http_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/google/uuid"

	apispec "kube-dynamic-dns/api"
)

// This file verifies that api/openapi.yaml matches the actual API.
//   - registered routes and the spec's paths/methods correspond one-to-one (TestOpenAPIRoutes)
//   - the status and body of every response to a request sent by the tests are in the spec (api.call → checkContract)

type object = map[string]any

var loadSpec = sync.OnceValues(func() (object, error) {
	var spec object
	if err := yaml.Unmarshal(apispec.Spec, &spec); err != nil {
		return nil, err
	}
	return spec, nil
})

func spec(t *testing.T) object {
	t.Helper()
	s, err := loadSpec()
	if err != nil {
		t.Fatalf("parse api/openapi.yaml: %v", err)
	}
	return s
}

var httpMethods = []string{"get", "put", "post", "delete", "patch", "head", "options"}

func TestOpenAPIRoutes(t *testing.T) {
	s := spec(t)
	if s["openapi"] != "3.1.0" {
		t.Fatalf("openapi = %v", s["openapi"])
	}

	documented := map[string]bool{}
	for path, item := range s["paths"].(object) {
		for _, m := range httpMethods {
			if _, ok := item.(object)[m]; ok {
				documented[strings.ToUpper(m)+" "+path] = true
			}
		}
	}

	registered := map[string]bool{}
	for _, r := range newAPI(t).engine.Routes() {
		segs := strings.Split(r.Path, "/")
		for i, seg := range segs {
			if name, ok := strings.CutPrefix(seg, ":"); ok {
				segs[i] = "{" + name + "}"
			}
		}
		registered[r.Method+" "+strings.Join(segs, "/")] = true
	}

	for _, k := range slices.Sorted(maps.Keys(registered)) {
		if !documented[k] {
			t.Errorf("route %s is not documented in api/openapi.yaml", k)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(documented)) {
		if !registered[k] {
			t.Errorf("api/openapi.yaml documents %s but no such route is registered", k)
		}
	}
}

// TestOpenAPIRefs verifies that every $ref points to an existing component.
func TestOpenAPIRefs(t *testing.T) {
	s := spec(t)
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case object:
			if ref, ok := v["$ref"].(string); ok {
				if _, err := resolve(s, ref); err != nil {
					t.Error(err)
				}
			}
			for _, child := range v {
				walk(child)
			}
		case []any:
			for _, child := range v {
				walk(child)
			}
		}
	}
	walk(s)
}

func TestOpenAPIServed(t *testing.T) {
	a := newAPI(t)
	a.token = "" // must be open without auth
	req := httptest.NewRequest("GET", "/openapi.yaml", nil)
	w := httptest.NewRecorder()
	a.engine.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/yaml" || w.Body.String() != string(apispec.Spec) {
		t.Fatalf("GET /openapi.yaml = %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	checkContract(t, "GET", "/openapi.yaml", w)
}

// checkContract verifies that the response status and body are defined in the spec.
func checkContract(t *testing.T, method, path string, w *httptest.ResponseRecorder) {
	t.Helper()
	s := spec(t)
	op, err := operation(s, method, path)
	if err != nil {
		t.Errorf("openapi: %v", err)
		return
	}
	resp, ok := op["responses"].(object)[strconv.Itoa(w.Code)]
	if !ok {
		t.Errorf("openapi: %s %s responded %d, which is not documented", method, path, w.Code)
		return
	}
	r, err := deref(s, resp.(object))
	if err != nil {
		t.Error(err)
		return
	}
	content, _ := r["content"].(object)
	if content == nil {
		if w.Body.Len() != 0 {
			t.Errorf("openapi: %s %s %d documents no body but got %q", method, path, w.Code, w.Body.String())
		}
		return
	}
	media, ok := content["application/json"].(object)
	if !ok {
		return // the body structure of non-JSON responses (the YAML spec) is not checked
	}
	var body any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Errorf("openapi: %s %s %d: body is not JSON: %v", method, path, w.Code, err)
		return
	}
	for _, e := range validate(s, body, media["schema"].(object), "body") {
		t.Errorf("openapi: %s %s %d: %s", method, path, w.Code, e)
	}
}

// operation finds the spec path template matching the request path and returns its operation.
// Templates with more fixed segments take precedence.
func operation(s object, method, path string) (object, error) {
	reqSegs := strings.Split(path, "/")
	var best object
	bestScore := -1
	for tmpl, item := range s["paths"].(object) {
		segs := strings.Split(tmpl, "/")
		if len(segs) != len(reqSegs) {
			continue
		}
		score := 0
		for i, seg := range segs {
			if strings.HasPrefix(seg, "{") {
				continue
			}
			if seg != reqSegs[i] {
				score = -1
				break
			}
			score++
		}
		if score > bestScore {
			op, ok := item.(object)[strings.ToLower(method)].(object)
			if ok {
				best, bestScore = op, score
			}
		}
	}
	if best == nil {
		return nil, fmt.Errorf("%s %s is not documented", method, path)
	}
	return best, nil
}

func resolve(s object, ref string) (object, error) {
	cur := any(s)
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		m, ok := cur.(object)
		if !ok {
			return nil, fmt.Errorf("openapi: unresolved $ref %s", ref)
		}
		if cur, ok = m[part]; !ok {
			return nil, fmt.Errorf("openapi: unresolved $ref %s", ref)
		}
	}
	m, ok := cur.(object)
	if !ok {
		return nil, fmt.Errorf("openapi: $ref %s is not an object", ref)
	}
	return m, nil
}

func deref(s object, node object) (object, error) {
	for {
		ref, ok := node["$ref"].(string)
		if !ok {
			return node, nil
		}
		var err error
		if node, err = resolve(s, ref); err != nil {
			return nil, err
		}
	}
}

// validate checks a value against the JSON Schema subset used by the spec (type, properties, required,
// additionalProperties: false, items, enum, const, format uuid/date-time).
func validate(s object, v any, schema object, at string) []string {
	schema, err := deref(s, schema)
	if err != nil {
		return []string{err.Error()}
	}
	var errs []string
	fail := func(format string, args ...any) { errs = append(errs, at+": "+fmt.Sprintf(format, args...)) }

	if enum, ok := schema["enum"].([]any); ok && !slices.Contains(enum, v) {
		fail("%v is not one of %v", v, enum)
	}
	if c, ok := schema["const"]; ok && v != c {
		fail("%v != const %v", v, c)
	}

	switch schema["type"] {
	case "object":
		m, ok := v.(object)
		if !ok {
			fail("want object, got %T", v)
			break
		}
		props, _ := schema["properties"].(object)
		required, _ := schema["required"].([]any)
		for _, r := range required {
			if _, ok := m[r.(string)]; !ok {
				fail("missing required %q", r)
			}
		}
		for _, k := range slices.Sorted(maps.Keys(m)) {
			p, ok := props[k]
			if !ok {
				if schema["additionalProperties"] == false {
					fail("undocumented property %q", k)
				}
				continue
			}
			errs = append(errs, validate(s, m[k], p.(object), at+"."+k)...)
		}
	case "array":
		list, ok := v.([]any)
		if !ok {
			fail("want array, got %T", v)
			break
		}
		for i, item := range list {
			errs = append(errs, validate(s, item, schema["items"].(object), fmt.Sprintf("%s[%d]", at, i))...)
		}
	case "string":
		str, ok := v.(string)
		if !ok {
			fail("want string, got %T", v)
			break
		}
		switch schema["format"] {
		case "uuid":
			if _, err := uuid.Parse(str); err != nil {
				fail("invalid uuid %q", str)
			}
		case "date-time":
			if _, err := time.Parse(time.RFC3339Nano, str); err != nil {
				fail("invalid date-time %q", str)
			}
		}
	case "integer":
		if f, ok := v.(float64); !ok || f != math.Trunc(f) {
			fail("want integer, got %v", v)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			fail("want boolean, got %T", v)
		}
	}
	return errs
}
