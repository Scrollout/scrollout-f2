package changes

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// The answer is the precondition of a new domain, the number in the tag, or the tag that no domain has.
func FuzzReadPrecondition(f *testing.F) {
	f.Add(`"7"`, "")
	f.Add("", "*")
	f.Add(`W/"7"`, "")
	f.Add(`"7", "8"`, "x")
	f.Fuzz(func(t *testing.T, match, noneMatch string) {
		header := http.Header{}
		for name, value := range map[string]string{"If-Match": match, "If-None-Match": noneMatch} {
			if value != "" {
				header.Set(name, value)
			}
		}
		revision, rejected := readPrecondition(header)
		if rejected != nil {
			return
		}
		permitted := []http.Header{{"If-Match": {`"` + revision.String() + `"`}}}
		switch revision {
		case 0:
			permitted = []http.Header{{"If-None-Match": {"*"}}}
		case noRevision:
			permitted = append(permitted, http.Header{"If-Match": {match}})
		default:
			// Only the number itself.
		}
		if !slices.ContainsFunc(permitted, func(want http.Header) bool { return maps.EqualFunc(want, header, slices.Equal) }) {
			t.Errorf("%v gives %d", header, revision)
		}
	})
}

func FuzzReadFields(f *testing.F) {
	f.Add("application/json", `{"nextHop":"a.example","spamLevel":5}`)
	f.Add("application/json; charset=utf-8", `{}`)
	f.Add("text/plain", `{"x":1}`)
	f.Add("application/json", `null`)
	f.Fuzz(func(t *testing.T, mediaType, body string) {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "/", strings.NewReader(body))
		request.Header.Set("Content-Type", mediaType)
		fields, rejected := readFields(httptest.NewRecorder(), request)
		if (fields == nil) != (rejected != nil) {
			t.Errorf("%q %q: %v and %v", mediaType, body, fields, rejected)
		}
		for name := range fields {
			if name != "nextHop" && name != "spamLevel" {
				t.Errorf("%q: the unknown field %q is accepted", body, name)
			}
		}
	})
}

func FuzzReadChangeQuery(f *testing.F) {
	for _, seed := range []string{"domain=a.example", "domain=a.example&before=7&pageSize=100", "domain=&pageSize=0", "domain=a.example&pageSize=101&before=-1", "domain=a.example&before=%zz"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, text string) {
		query, detail := readChangeQuery(text)
		// Each value of a faulty query can be absent or wrong, so none of them counts.
		_, err := url.ParseQuery(text)
		isValid := err == nil && query.domain.String() != "" && query.before > 0 && query.pageSize >= 1 && query.pageSize <= 100
		if detail == "" && !isValid {
			t.Errorf("%q gives %+v", text, query)
		}
	})
}
