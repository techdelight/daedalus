// Copyright (C) 2026 Techdelight BV

package telegram

// The nine tests of chat-phase2-design.md §2.4, written RED-FIRST against a
// fake Telegram server speaking the real envelope. Each test names the design
// decision it pins.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTelegram is an httptest server speaking the Bot API envelope. Each
// handler receives the parsed form; whatever it returns is wrapped in
// {"ok":true,"result":...} unless it writes its own envelope via raw().
type fakeTelegram struct {
	t       *testing.T
	mu      sync.Mutex
	reqs    []fakeReq
	handler func(method string, form url.Values) (status int, body string)
	srv     *httptest.Server
}

type fakeReq struct {
	method string // telegram method name from the path
	form   url.Values
}

func newFakeTelegram(t *testing.T, token string, handler func(method string, form url.Values) (int, string)) *fakeTelegram {
	t.Helper()
	f := &fakeTelegram{t: t, handler: handler}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantPrefix := "/bot" + token + "/"
		if !strings.HasPrefix(r.URL.Path, wantPrefix) {
			t.Errorf("request path %q does not carry /bot<token>/<method>", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		method := strings.TrimPrefix(r.URL.Path, wantPrefix)
		if err := r.ParseForm(); err != nil {
			t.Errorf("parsing form: %v", err)
		}
		f.mu.Lock()
		f.reqs = append(f.reqs, fakeReq{method: method, form: r.Form})
		f.mu.Unlock()
		status, body := f.handler(method, r.Form)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeTelegram) last() fakeReq {
	f.t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) == 0 {
		f.t.Fatal("no requests reached the fake server")
	}
	return f.reqs[len(f.reqs)-1]
}

func ok(result string) (int, string) {
	return 200, `{"ok":true,"result":` + result + `}`
}

func apiErr(status, code int, desc string) (int, string) {
	b, _ := json.Marshal(desc)
	return status, fmt.Sprintf(`{"ok":false,"error_code":%d,"description":%s}`, code, string(b))
}

func clientFor(f *fakeTelegram, token string) *Client {
	return &Client{BaseURL: f.srv.URL, Token: token}
}

// --- design test 1: each call hits /bot<token>/<method> with the documented
// parameters, including SendMessage's omit-when-zero thread id ---------------

func TestCalls_CarryTheDocumentedParameters(t *testing.T) {
	const token = "123:secret"
	f := newFakeTelegram(t, token, func(method string, form url.Values) (int, string) {
		switch method {
		case "getUpdates":
			return ok(`[]`)
		case "sendMessage":
			return ok(`{"message_id":7,"chat":{"id":42},"message_thread_id":9}`)
		case "createForumTopic":
			return ok(`{"message_thread_id":11,"name":"payments"}`)
		}
		return apiErr(404, 404, "method not found")
	})
	c := clientFor(f, token)

	if _, err := c.GetUpdates(context.Background(), 41, 2*time.Second); err != nil {
		t.Fatalf("GetUpdates: %v", err)
	}
	req := f.last()
	if req.method != "getUpdates" || req.form.Get("offset") != "41" || req.form.Get("timeout") != "2" {
		t.Errorf("getUpdates sent %q offset=%q timeout=%q, want offset 41 timeout 2s-as-seconds",
			req.method, req.form.Get("offset"), req.form.Get("timeout"))
	}

	// threadID == 0 is Telegram's own spelling for General: the parameter is
	// OMITTED, not sent as zero.
	if _, err := c.SendMessage(context.Background(), 42, 0, "to general"); err != nil {
		t.Fatalf("SendMessage(general): %v", err)
	}
	req = f.last()
	if req.form.Get("chat_id") != "42" || req.form.Get("text") != "to general" {
		t.Errorf("sendMessage form = %v, want chat_id 42 and the text", req.form)
	}
	if _, present := req.form["message_thread_id"]; present {
		t.Error("threadID 0 must OMIT message_thread_id (General), not send 0")
	}

	if _, err := c.SendMessage(context.Background(), 42, 9, "to a topic"); err != nil {
		t.Fatalf("SendMessage(topic): %v", err)
	}
	if got := f.last().form.Get("message_thread_id"); got != "9" {
		t.Errorf("message_thread_id = %q, want 9", got)
	}

	threadID, err := c.CreateForumTopic(context.Background(), 42, "payments")
	if err != nil {
		t.Fatalf("CreateForumTopic: %v", err)
	}
	if threadID != 11 {
		t.Errorf("CreateForumTopic thread id = %d, want 11", threadID)
	}
	if got := f.last().form.Get("name"); got != "payments" {
		t.Errorf("createForumTopic name = %q, want payments", got)
	}
}

// --- design test 2: a non-ok envelope becomes *APIError ----------------------

func TestNonOKEnvelopeBecomesAPIError(t *testing.T) {
	const token = "123:secret"
	f := newFakeTelegram(t, token, func(string, url.Values) (int, string) {
		return apiErr(400, 400, "Bad Request: chat not found")
	})
	c := clientFor(f, token)
	_, err := c.SendMessage(context.Background(), 1, 0, "x")
	var api *APIError
	if !errors.As(err, &api) {
		t.Fatalf("error = %v (%T), want *APIError", err, err)
	}
	if api.Code != 400 || !strings.Contains(api.Description, "chat not found") {
		t.Errorf("APIError = %+v, want code 400 and the description", api)
	}
	// The error text must say WHICH call failed: a sendMessage 400 (wrong
	// chat/stale thread) and a createForumTopic 400 (bot not promoted) are
	// different problems with different fixes, and the operator reads this.
	if !strings.Contains(err.Error(), "sendMessage") {
		t.Errorf("api error %q does not name the method", err)
	}
	if strings.Count(err.Error(), "telegram:") != 1 {
		t.Errorf("api error %q stutters the package prefix; call() supplies it once", err)
	}
	if _, err2 := c.CreateForumTopic(context.Background(), 1, "x"); err2 == nil ||
		!strings.Contains(err2.Error(), "createForumTopic") || err2.Error() == err.Error() {
		t.Errorf("two different calls produced indistinguishable errors: %q vs %q", err, err2)
	}
}

// --- implementation review, finding 2: the read cap detects truncation and
// names OUR cap, and getUpdates bounds its page at the source ------------------

func TestOversizeResponseNamesOurCap(t *testing.T) {
	const token = "123:secret"
	huge := `{"ok":true,"result":[{"update_id":1,"message":{"message_id":1,"chat":{"id":1},"text":"` +
		strings.Repeat("a", 5<<20) + `"}}]}`
	f := newFakeTelegram(t, token, func(string, url.Values) (int, string) { return 200, huge })
	c := clientFor(f, token)
	_, err := c.GetUpdates(context.Background(), 0, time.Second)
	if err == nil {
		t.Fatal("a truncated oversize page returned nil")
	}
	if !strings.Contains(err.Error(), "cap") {
		t.Errorf("truncation error %q must name OUR read cap, not blame the server's response", err)
	}
}

func TestGetUpdatesBoundsThePage(t *testing.T) {
	const token = "123:secret"
	f := newFakeTelegram(t, token, func(string, url.Values) (int, string) { return ok(`[]`) })
	c := clientFor(f, token)
	if _, err := c.GetUpdates(context.Background(), 0, time.Second); err != nil {
		t.Fatalf("GetUpdates: %v", err)
	}
	if got := f.last().form.Get("limit"); got != "100" {
		t.Errorf("getUpdates limit = %q, want 100 — the page must be bounded at the source "+
			"so the read cap is arithmetic, not hope", got)
	}
}

// --- implementation review, finding 3: a sub-second hold must not silently
// become short polling ---------------------------------------------------------

func TestSubSecondHoldRoundsUpToLongPolling(t *testing.T) {
	const token = "123:secret"
	f := newFakeTelegram(t, token, func(string, url.Values) (int, string) { return ok(`[]`) })
	c := clientFor(f, token)
	for _, d := range []time.Duration{900 * time.Millisecond, 0} {
		if _, err := c.GetUpdates(context.Background(), 0, d); err != nil {
			t.Fatalf("GetUpdates(%v): %v", d, err)
		}
		if got := f.last().form.Get("timeout"); got != "1" {
			t.Errorf("hold %v sent timeout=%q, want 1 — timeout=0 is short polling, "+
				"which hot-loops straight into the 429s the design took care over", d, got)
		}
	}
}

// --- design test 3: the thread-not-found description, and only it, is the
// D5 recreate trigger ---------------------------------------------------------

func TestThreadNotFoundIsTyped(t *testing.T) {
	const token = "123:secret"
	desc := "Bad Request: message thread not found"
	f := newFakeTelegram(t, token, func(string, url.Values) (int, string) {
		return apiErr(400, 400, desc)
	})
	c := clientFor(f, token)
	_, err := c.SendMessage(context.Background(), 1, 99, "x")
	if !errors.Is(err, ErrThreadNotFound) {
		t.Fatalf("send into a deleted topic = %v, want errors.Is(..., ErrThreadNotFound)", err)
	}

	// A near-miss description must NOT match: the brittleness of the string
	// match is contained by being exact about what it matches.
	desc = "Bad Request: message to reply not found"
	_, err = c.SendMessage(context.Background(), 1, 99, "x")
	if errors.Is(err, ErrThreadNotFound) {
		t.Errorf("a near-miss description matched ErrThreadNotFound: %v", err)
	}
}

// --- design test 4: 429 surfaces RetryAfter, reported — the adapter may
// never be observed waiting ---------------------------------------------------

func TestRateLimitIsReportedNotSleptOn(t *testing.T) {
	const token = "123:secret"
	f := newFakeTelegram(t, token, func(string, url.Values) (int, string) {
		return 429, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 7","parameters":{"retry_after":7}}`
	})
	c := clientFor(f, token)
	start := time.Now()
	_, err := c.SendMessage(context.Background(), 1, 0, "x")
	elapsed := time.Since(start)
	var api *APIError
	if !errors.As(err, &api) {
		t.Fatalf("429 = %v, want *APIError", err)
	}
	if api.RetryAfter != 7*time.Second {
		t.Errorf("RetryAfter = %v, want 7s", api.RetryAfter)
	}
	// The caller waits; the adapter must not (2.2: a sleep here is a hidden
	// retry in a one-call-one-request package).
	if elapsed > 2*time.Second {
		t.Errorf("the adapter appears to have waited %v on a 429", elapsed)
	}
}

// --- design test 5: long-poll params travel; a hung server + cancelled ctx
// returns promptly with the context's error -----------------------------------

func TestLongPollHonoursContextCancellation(t *testing.T) {
	const token = "123:secret"
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-hang // never answers
	}))
	t.Cleanup(srv.Close)              // LIFO: runs AFTER the handlers are released…
	t.Cleanup(func() { close(hang) }) // …by this, or Close would wait on them forever
	c := &Client{BaseURL: srv.URL, Token: token}

	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := c.GetUpdates(ctx, 0, 40*time.Second)
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("GetUpdates on a hung server = %v, want the context's cancellation", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("cancellation took %v to be honoured", time.Since(start))
	}
}

// --- design test 6: the token never reaches an error string ------------------

func TestTransportErrorsRedactTheToken(t *testing.T) {
	const token = "123:secret-credential"
	// A server that immediately closes the connection produces a transport
	// error whose url.Error would carry the full /bot<token>/ path.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	}))
	t.Cleanup(srv.Close)
	c := &Client{BaseURL: srv.URL, Token: token}
	_, err := c.SendMessage(context.Background(), 1, 0, "x")
	if err == nil {
		t.Fatal("expected a transport error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("the token leaked into an error string: %v", err)
	}
	if !strings.Contains(err.Error(), "sendMessage") {
		t.Errorf("the error should carry the METHOD name for diagnosis: %v", err)
	}
}

// --- design test 7: Backoff grows, caps, jitters within bounds, resets -------

func TestBackoffPolicy(t *testing.T) {
	b := &Backoff{Base: time.Second, Cap: 30 * time.Second, Rand: rand.New(rand.NewSource(1)).Float64}
	var prevCeil time.Duration
	for i := 0; i < 10; i++ {
		ceil := time.Second << i
		if ceil > 30*time.Second {
			ceil = 30 * time.Second
		}
		d := b.Next()
		if d < 0 || d > ceil {
			t.Fatalf("attempt %d: delay %v outside [0, %v]", i, d, ceil)
		}
		if ceil == 30*time.Second && prevCeil == 30*time.Second {
			// capped: stays within the cap forever
			if d > 30*time.Second {
				t.Fatalf("attempt %d exceeded the cap: %v", i, d)
			}
		}
		prevCeil = ceil
	}
	b.Reset()
	if d := b.Next(); d > time.Second {
		t.Errorf("after Reset the first delay = %v, want within the base window [0, 1s]", d)
	}
}

// --- design test 8: HTTP.Timeout stays zero ----------------------------------

func TestClientTimeoutStaysZero(t *testing.T) {
	c := NewClient("123:secret")
	if c.HTTP == nil || c.HTTP.Timeout != 0 {
		t.Fatalf("NewClient HTTP.Timeout = %v, want 0 — a client-wide timeout under the "+
			"50s long-poll hold kills every GetUpdates with a misleading deadline error", c.HTTP.Timeout)
	}
}

// --- design test 9: every call ends — the default floor catches a caller
// with no deadline against a server that never answers ------------------------

func TestCallsNeverHangWithoutADeadline(t *testing.T) {
	const token = "123:secret"
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-hang
	}))
	t.Cleanup(srv.Close) // LIFO: handlers released first (below), then Close
	t.Cleanup(func() { close(hang) })
	// CallTimeout is a field precisely so this test runs in milliseconds
	// while the shipped default is sized for a phone-facing network.
	c := &Client{BaseURL: srv.URL, Token: token, CallTimeout: 100 * time.Millisecond}
	start := time.Now()
	_, err := c.SendMessage(context.Background(), 1, 0, "x")
	if err == nil {
		t.Fatal("a call with no caller deadline against a dead server returned nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want the floor's deadline", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("the floor took %v — it is not being applied", time.Since(start))
	}

	// And the floor must NOT shorten a caller's own longer deadline: with a
	// caller deadline present, the floor stays out of the way entirely.
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start = time.Now()
	_, err = c.SendMessage(ctx, 1, 0, "x")
	if err == nil {
		t.Fatal("expected the caller deadline to end the call")
	}
	if elapsed := time.Since(start); elapsed < 250*time.Millisecond {
		t.Errorf("call ended after %v — the 100ms floor overrode the caller's 300ms deadline", elapsed)
	}
}
