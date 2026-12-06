// Copyright (C) 2026 Techdelight BV

// fake-telegram is the drill's Bot API stand-in (chat-phase2-design.md
// §4.5): it exists ONLY for scripts/drill-chat-phase2.sh, which asserts
// REQUEST SHAPES — what daedalus sent — never Telegram's acceptance of
// them. It records every call as one JSON line and answers the envelope the
// adapter expects. Three levers, all plain files in -dir so a shell drill
// can pull them:
//
//	inbox.jsonl      one Update JSON object per line; getUpdates serves them
//	deleted-threads  one thread id per line; sendMessage into one answers
//	                 400 "message thread not found" (the D5 recreate trigger)
//	calls.jsonl      written by this server: the drill's assertion surface
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type server struct {
	mu         sync.Mutex
	dir        string
	calls      *os.File
	nextThread int64
	nextMsg    int64
}

func main() {
	dir := flag.String("dir", "", "working directory: calls.jsonl is written here; inbox.jsonl and deleted-threads are read from here")
	urlFile := flag.String("url-file", "", "write the listening base URL to this file once ready")
	flag.Parse()
	if *dir == "" {
		fmt.Fprintln(os.Stderr, "fake-telegram: -dir is required")
		os.Exit(2)
	}
	calls, err := os.OpenFile(filepath.Join(*dir, "calls.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake-telegram:", err)
		os.Exit(1)
	}
	s := &server{dir: *dir, calls: calls, nextThread: 100}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake-telegram:", err)
		os.Exit(1)
	}
	if *urlFile != "" {
		if err := os.WriteFile(*urlFile, []byte("http://"+ln.Addr().String()), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "fake-telegram:", err)
			os.Exit(1)
		}
	}
	_ = http.Serve(ln, http.HandlerFunc(s.handle))
}

// handle answers /bot<token>/<method>. The token is accepted unseen — this
// server asserts nothing; the drill reads calls.jsonl and does the judging.
func (s *server) handle(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "bot") {
		http.NotFound(w, r)
		return
	}
	method := parts[1]
	if err := r.ParseForm(); err != nil {
		envelope(w, false, nil, "bad form")
		return
	}
	switch method {
	case "sendMessage":
		s.sendMessage(w, r)
	case "createForumTopic":
		s.createForumTopic(w, r)
	case "getUpdates":
		s.getUpdates(w, r)
	default:
		envelope(w, false, nil, "unknown method "+method)
	}
}

func (s *server) record(entry map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(entry)
	fmt.Fprintln(s.calls, string(b))
}

func (s *server) sendMessage(w http.ResponseWriter, r *http.Request) {
	chatID, _ := strconv.ParseInt(r.Form.Get("chat_id"), 10, 64)
	threadID, _ := strconv.ParseInt(r.Form.Get("message_thread_id"), 10, 64)
	text := r.Form.Get("text")
	if s.threadDeleted(threadID) {
		s.record(map[string]any{"method": "sendMessage", "chat_id": chatID, "thread": threadID, "text": text, "refused": "thread deleted"})
		envelope(w, false, nil, "Bad Request: message thread not found")
		return
	}
	s.mu.Lock()
	s.nextMsg++
	id := s.nextMsg
	s.mu.Unlock()
	s.record(map[string]any{"method": "sendMessage", "chat_id": chatID, "thread": threadID, "text": text})
	envelope(w, true, map[string]any{"message_id": id, "chat": map[string]any{"id": chatID}, "message_thread_id": threadID}, "")
}

func (s *server) createForumTopic(w http.ResponseWriter, r *http.Request) {
	chatID, _ := strconv.ParseInt(r.Form.Get("chat_id"), 10, 64)
	name := r.Form.Get("name")
	s.mu.Lock()
	s.nextThread++
	id := s.nextThread
	s.mu.Unlock()
	s.record(map[string]any{"method": "createForumTopic", "chat_id": chatID, "name": name, "thread": id})
	envelope(w, true, map[string]any{"message_thread_id": id, "name": name}, "")
}

// getUpdates serves inbox.jsonl per the Bot API's offset contract: -1 means
// the last update alone (the §4.2 discard), otherwise every update with
// update_id >= offset. A quiet inbox holds briefly so the drainer's loop
// does not spin the drill's CPU — a miniature of the real long poll.
func (s *server) getUpdates(w http.ResponseWriter, r *http.Request) {
	offset, _ := strconv.ParseInt(r.Form.Get("offset"), 10, 64)
	updates := s.readInbox()
	var out []json.RawMessage
	if offset == -1 {
		if n := len(updates); n > 0 {
			out = updates[n-1:]
		}
	} else {
		for _, u := range updates {
			var peek struct {
				UpdateID int64 `json:"update_id"`
			}
			if json.Unmarshal(u, &peek) == nil && peek.UpdateID >= offset {
				out = append(out, u)
			}
		}
	}
	s.record(map[string]any{"method": "getUpdates", "offset": offset, "served": len(out)})
	if len(out) == 0 {
		time.Sleep(200 * time.Millisecond)
		envelope(w, true, []any{}, "")
		return
	}
	envelope(w, true, out, "")
}

func (s *server) readInbox() []json.RawMessage {
	f, err := os.Open(filepath.Join(s.dir, "inbox.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []json.RawMessage
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" {
			out = append(out, json.RawMessage(line))
		}
	}
	return out
}

func (s *server) threadDeleted(threadID int64) bool {
	if threadID == 0 {
		return false // General cannot be deleted
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, "deleted-threads"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == strconv.FormatInt(threadID, 10) {
			return true
		}
	}
	return false
}

func envelope(w http.ResponseWriter, ok bool, result any, description string) {
	w.Header().Set("Content-Type", "application/json")
	resp := map[string]any{"ok": ok}
	if ok {
		resp["result"] = result
	} else {
		resp["description"] = description
		w.WriteHeader(http.StatusBadRequest)
	}
	_ = json.NewEncoder(w).Encode(resp)
}
