package doccheck

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type Exchange struct {
	Method, Target string
	Header         http.Header
	Body           string

	Status     int
	WantHeader http.Header // only the headers the documentation shows
	WantBody   string
}

func (e Exchange) String() string { return e.Method + " " + e.Target }

// Exchanges returns the exchanges documented in doc: a ```http block that
// holds a request, followed by a ```http block that holds its response.
// Each block is written as on the wire: a start line, headers, a blank
// line and the body.
func Exchanges(t testing.TB, doc string) []Exchange {
	t.Helper()
	blocks := Blocks(doc, "http")
	if len(blocks)%2 != 0 {
		t.Fatalf("%d http blocks: every request needs a response block", len(blocks))
	}
	var out []Exchange
	for i := 0; i < len(blocks); i += 2 {
		reqLine, reqHeader, reqBody := splitMessage(t, blocks[i])
		resLine, resHeader, resBody := splitMessage(t, blocks[i+1])
		method, rest, ok := strings.Cut(reqLine, " ")
		target, proto, ok2 := strings.Cut(rest, " ")
		if !ok || !ok2 || proto != "HTTP/1.1" {
			t.Fatalf("request line %q: want METHOD TARGET HTTP/1.1", reqLine)
		}
		proto, status, _ := strings.Cut(resLine, " ")
		codeText, _, _ := strings.Cut(status, " ")
		code, err := strconv.Atoi(codeText)
		if proto != "HTTP/1.1" || err != nil {
			t.Fatalf("status line %q: want HTTP/1.1 CODE REASON", resLine)
		}
		out = append(out, Exchange{
			Method: method, Target: target, Header: reqHeader, Body: reqBody,
			Status: code, WantHeader: resHeader, WantBody: resBody,
		})
	}
	return out
}

func splitMessage(t testing.TB, block string) (start string, header http.Header, body string) {
	t.Helper()
	head, body, _ := strings.Cut(block, "\n\n")
	sc := bufio.NewScanner(strings.NewReader(head))
	header = http.Header{}
	for sc.Scan() {
		if start == "" {
			start = strings.TrimSpace(sc.Text())
			continue
		}
		name, value, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			t.Fatalf("header line %q has no colon", sc.Text())
		}
		header.Add(strings.TrimSpace(name), strings.TrimSpace(value))
	}
	return start, header, strings.TrimSpace(body)
}

var placeholder = regexp.MustCompile(`^<([^<>\n]+)>$`)

// Placeholder reports whether a documented body stands for content that
// cannot be shown as text, such as <PNG 640x480>, and returns what is
// between the angle brackets. The test that replays the exchange makes or
// checks that content itself.
func Placeholder(body string) (string, bool) {
	m := placeholder.FindStringSubmatch(body)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// Replay sends the documented request to h and checks the response against
// the documentation: the status, every header the documentation shows, and
// the body. A JSON body is compared as JSON, so spacing and key order do
// not matter; any other body is compared as text, and an exchange that
// shows no body promises an empty one. A placeholder body is left to the
// caller, who checks the returned response. Replace a placeholder in the
// request body before calling Replay.
func Replay(t testing.TB, h http.Handler, e Exchange) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), e.Method, e.Target, strings.NewReader(e.Body))
	for name, values := range e.Header {
		for _, v := range values {
			req.Header.Add(name, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != e.Status {
		Errorf(t, "%s: the service answered %d %s, the documentation shows %d", e, rec.Code, rec.Body, e.Status)
	}
	for name := range e.WantHeader {
		if got, want := rec.Header().Values(name), e.WantHeader.Values(name); !slices.Equal(got, want) {
			Errorf(t, "%s: header %s is %q, the documentation shows %q", e, name, got, want)
		}
	}
	if _, ok := Placeholder(e.WantBody); ok {
		return rec
	}
	got := strings.TrimSpace(rec.Body.String())
	if strings.HasPrefix(e.WantBody, "{") || strings.HasPrefix(e.WantBody, "[") {
		var want, have any
		if err := json.Unmarshal([]byte(e.WantBody), &want); err != nil {
			t.Fatalf("%s: the documented body is not valid JSON: %v", e, err)
		}
		if err := json.Unmarshal([]byte(got), &have); err != nil || !reflect.DeepEqual(have, want) {
			Errorf(t, "%s: the service answered\n%s\nthe documentation shows\n%s", e, got, e.WantBody)
		}
		return rec
	}
	if got != e.WantBody {
		Errorf(t, "%s: the service answered %q, the documentation shows %q", e, got, e.WantBody)
	}
	return rec
}
