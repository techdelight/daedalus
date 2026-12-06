#!/usr/bin/env bash
# Copyright (C) 2026 Techdelight BV
#
# Chat-interface Phase 2 exit drill — THE SCRIPTED HALF
# (docs/chat-phase2-design.md §4.5): `daedalus chat` live mode against a
# REAL control plane and the fake Telegram server, asserting REQUEST SHAPES
# and OUR file states — topic create on first send, thread-id routing, the
# recreate-once path, the digest's one-message form, the refusal line, the
# registry/cursor lifecycle across restarts and losses.
#
# WHAT THIS SCRIPT DOES NOT PROVE, stated per the design: Telegram's
# acceptance of any request, real topic deletion semantics, real General
# behaviour, or anything a phone shows. Those are the operator checklist's
# eleven boxes (docs/chat-phase2-drill.md), and the sprint closes on the
# TICKED boxes, not on this script being green.
#
# Assertion-counted in the Phase 1 drill's style: a silently skipped block
# must not read as a clean run, so the expected count is asserted.
set -euo pipefail

REPO_ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d /tmp/chat-drill2.XXXXXX)
BIN_DIR="$WORK/bin"; DATA_DIR="$WORK/data"; FAKE_DIR="$WORK/fake"
mkdir -p "$BIN_DIR" "$DATA_DIR" "$FAKE_DIR"

PASS=0; FAIL=0
pass() { echo "  ✓ $1"; PASS=$((PASS+1)); }
fail() { echo "  ✗ $1"; FAIL=$((FAIL+1)); }
finish() {
    stop_chat || true
    [[ -n "${FAKE_PID:-}" ]] && kill "$FAKE_PID" 2>/dev/null || true
    pid="$(cat "$DATA_DIR/.daedalus/control.pid" 2>/dev/null)" && kill "$pid" 2>/dev/null || true
    echo; echo "── summary ── $PASS passed, $FAIL failed (expected $EXPECTED_CHECKS)"
    if [[ "$PASS" -eq "$EXPECTED_CHECKS" && "$FAIL" -eq 0 ]]; then
        rm -rf "$WORK"
    else
        echo "workspace kept for inspection: $WORK"
        exit 1
    fi
}
EXPECTED_CHECKS=27
trap finish EXIT

dae() { NO_COLOR=1 DAEDALUS_DATA_DIR="$DATA_DIR" DAEDALUS_CONTROL_FAKE_RUNNER=success DAEDALUS_CONTROL_FAKE_VERIFY=pass "$BIN_DIR/daedalus" "$@"; }

db() {
    if command -v sqlite3 >/dev/null 2>&1; then
        sqlite3 "$DATA_DIR/control.db" "$1" 2>/dev/null
    else
        python3 - "$DATA_DIR/control.db" "$1" <<'PY' 2>/dev/null
import sqlite3,sys
con=sqlite3.connect(sys.argv[1])
for row in con.execute(sys.argv[2]).fetchall():
    print("|".join("" if v is None else str(v) for v in row))
PY
    fi
}
max_seq() { db "SELECT COALESCE(MAX(seq),0) FROM events;"; }
cursor() { tr -d '[:space:]' < "$DATA_DIR/chat/cursor"; }

# tgq <python-expr> — evaluate over the fake's calls.jsonl; `calls` is the
# parsed list of sendMessage/createForumTopic/getUpdates records.
tgq() {
    python3 - "$FAKE_DIR/calls.jsonl" "$1" <<'PY'
import json,sys
calls=[json.loads(l) for l in open(sys.argv[1]) if l.strip()] if len(sys.argv)>1 else []
print(eval(sys.argv[2]))
PY
}
# wait_tg <python-expr> — poll until the expression is truthy (max 10s).
wait_tg() {
    for _ in $(seq 1 100); do
        [[ "$(tgq "$1")" == "True" ]] && return 0
        sleep 0.1
    done
    return 1
}

CHAT_PID=""
start_chat() {
    NO_COLOR=1 DAEDALUS_DATA_DIR="$DATA_DIR" DAEDALUS_CONTROL_FAKE_RUNNER=success DAEDALUS_CONTROL_FAKE_VERIFY=pass \
        DAEDALUS_CHAT_TELEGRAM_BASE="$(cat "$FAKE_DIR/url")" \
        "$BIN_DIR/daedalus" chat --poll 200ms --cursor "$DATA_DIR/chat/cursor" >"$WORK/chat.out" 2>>"$WORK/chat.err" &
    CHAT_PID=$!
}
stop_chat() {
    [[ -n "$CHAT_PID" ]] || return 0
    kill -TERM "$CHAT_PID" 2>/dev/null || true
    wait "$CHAT_PID" 2>/dev/null || true
    CHAT_PID=""
}

echo "[0] build"
( cd "$REPO_ROOT" && go build -o "$BIN_DIR/daedalus" ./cmd/daedalus \
                  && go build -o "$BIN_DIR/daedalus-control" ./cmd/daedalus-control \
                  && go build -o "$BIN_DIR/fake-telegram" ./scripts/fake-telegram )

echo "[1] the fake Telegram server, and the three keys beside the binary"
"$BIN_DIR/fake-telegram" -dir "$FAKE_DIR" -url-file "$FAKE_DIR/url" &
FAKE_PID=$!
for _ in $(seq 1 50); do [[ -s "$FAKE_DIR/url" ]] && break; sleep 0.1; done
[[ -s "$FAKE_DIR/url" ]] && pass "fake Telegram listening at $(cat "$FAKE_DIR/url")" || fail "fake Telegram did not start"
cat > "$BIN_DIR/config.json" <<EOCFG
{
  "version": "drill",
  "chat-bot-token": "12345:DRILL-TOKEN",
  "chat-allowlist": [111],
  "chat-forum-group": -100777
}
EOCFG

echo "[2] seed a board with history live mode must NOT replay"
proj="$WORK/proj"; mkdir -p "$proj"
( cd "$proj" && git init -q && git config user.email d@drill && git config user.name drill \
  && echo seed > seed.txt && git add -A && git commit -q -m init )
proj2="$WORK/proj2"; cp -r "$proj" "$proj2"
python3 - "$DATA_DIR/projects.json" "$proj" "$proj2" <<'PY'
import json,os,sys
path,dir1,dir2=sys.argv[1:4]
reg=json.load(open(path)) if os.path.exists(path) else {"version":3,"projects":{}}
reg.setdefault("projects",{})["drill"]={"directory":dir1,"target":"dev"}
reg["projects"]["drill2"]={"directory":dir2,"target":"dev"}
json.dump(reg,open(path,"w"))
PY
dae task create --project drill --objective "history before live mode existed" >/dev/null
dae task cancel T-1 >/dev/null
PRE_SEQ=$(max_seq)
[[ "$PRE_SEQ" -gt 0 ]] && pass "seeded $PRE_SEQ pre-existing events" || fail "seeding produced no events"

echo "[3] first live start: the cold-start announcement, a cursor at latest, no replay"
start_chat
wait_tg "any(c.get('method')=='sendMessage' and 'starting with no topic registry' in c.get('text','') for c in calls)" \
    && pass "cold-start announcement sent to General" || fail "no cold-start announcement"
for _ in $(seq 1 100); do [[ -f "$DATA_DIR/chat/cursor" ]] && break; sleep 0.1; done
sleep 1
[[ "$(cursor)" == "$PRE_SEQ" ]] && pass "fresh cursor == latest seq ($PRE_SEQ)" || fail "cursor $(cursor) != $PRE_SEQ"
NON_ANNOUNCE=$(tgq "sum(1 for c in calls if c.get('method')=='sendMessage' and 'starting with no topic registry' not in c.get('text',''))")
[[ "$NON_ANNOUNCE" == "0" ]] && pass "no old event delivered ($PRE_SEQ in history)" || fail "$NON_ANNOUNCE deliveries on cold start"

echo "[4] topic create on first send, and the message lands in it"
dae task create --project drill --objective "first live notification" >/dev/null
dae task dispatch T-2 >/dev/null
dae task verify T-2 >/dev/null 2>&1 || true
wait_tg "any(c.get('method')=='sendMessage' and 'T-2: verified' in c.get('text','') for c in calls)" \
    || true
tgq "sum(1 for c in calls if c.get('method')=='createForumTopic' and c.get('name')=='drill')" | grep -qx 1 \
    && pass "createForumTopic(name=drill) on first send" || fail "topic not created exactly once"
THREAD=$(tgq "next((c['thread'] for c in calls if c.get('method')=='createForumTopic' and c.get('name')=='drill'), 0)")
tgq "any(c.get('method')=='sendMessage' and c.get('thread')==$THREAD and 'T-2: verified' in c.get('text','') and 'ask: nothing — done and verified' in c.get('text','') for c in calls)" | grep -qx True \
    && pass "the message landed in the drill topic with the §4.3 form" || fail "message missing from thread $THREAD"
python3 -c "import json;r=json.load(open('$DATA_DIR/chat/registry.json'));exit(0 if r['topics'].get('drill')==$THREAD else 1)" \
    && pass "registry.json maps drill -> $THREAD" || fail "registry does not map drill to $THREAD"

echo "[5] second event, same project: the thread id routes, no second create"
dae task create --project drill --objective "second live notification" >/dev/null
dae task dispatch T-3 >/dev/null
dae task verify T-3 >/dev/null 2>&1 || true
wait_tg "any(c.get('method')=='sendMessage' and 'T-3: verified' in c.get('text','') for c in calls)" || true
tgq "sum(1 for c in calls if c.get('method')=='createForumTopic')" | grep -qx 1 \
    && pass "no second createForumTopic" || fail "extra topic creations"
tgq "any(c.get('method')=='sendMessage' and c.get('thread')==$THREAD and 'T-3: verified' in c.get('text','') for c in calls)" | grep -qx True \
    && pass "second message routed to the same thread" || fail "T-3 not in thread $THREAD"

echo "[6] the hand-deleted topic: refused once, recreated once, said so, resent"
echo "$THREAD" > "$FAKE_DIR/deleted-threads"
dae task create --project drill --objective "lands after a hand deletion" >/dev/null
dae task dispatch T-4 >/dev/null
dae task verify T-4 >/dev/null 2>&1 || true
wait_tg "any(c.get('method')=='sendMessage' and 'T-4: verified' in c.get('text','') and c.get('thread')!=$THREAD and not c.get('refused') for c in calls)" || true
tgq "any(c.get('method')=='sendMessage' and c.get('refused') and c.get('thread')==$THREAD for c in calls)" | grep -qx True \
    && pass "the send into the deleted thread was refused (the recreate trigger)" || fail "no refused send recorded"
NEW_THREAD=$(tgq "next((c['thread'] for c in calls if c.get('method')=='createForumTopic' and c.get('thread')!=$THREAD), 0)")
tgq "(lambda idx=[i for i,c in enumerate(calls) if (c.get('method')=='createForumTopic' and c.get('thread')==$NEW_THREAD) or (c.get('method')=='sendMessage' and c.get('thread')==$NEW_THREAD and not c.get('refused'))]: len(idx)>=3 and 'history was deleted' in calls[idx[1]]['text'] and 'T-4: verified' in calls[idx[2]]['text'])()" | grep -qx True \
    && pass "recreate, the hand-deletion notice, then the message — in that order" || fail "recreate sequence wrong"
python3 -c "import json;r=json.load(open('$DATA_DIR/chat/registry.json'));exit(0 if r['topics'].get('drill')==$NEW_THREAD else 1)" \
    && pass "registry updated to the recreated thread" || fail "registry still maps the dead thread"
rm -f "$FAKE_DIR/deleted-threads"
tgq "sum(1 for c in calls if c.get('method')=='sendMessage' and not c.get('refused'))" > "$WORK/sends-before-7"

echo "[7] quiet restart: no announcement, no replay (the step the lazy registry fails)"
stop_chat
start_chat
sleep 1.5
tgq "sum(1 for c in calls if 'starting with no topic registry' in c.get('text',''))" | grep -qx 1 \
    && pass "no second cold-start announcement" || fail "the announcement repeated on a quiet restart"
tgq "sum(1 for c in calls if c.get('method')=='sendMessage' and not c.get('refused'))" | grep -qx "$(cat "$WORK/sends-before-7")" \
    && pass "no replay: send count unchanged across the restart" || fail "sends appeared on a quiet restart"

echo "[8] cursor loss alone: announced, resumed from the present, NO orphaned-history notice"
stop_chat
rm "$DATA_DIR/chat/cursor"
start_chat
wait_tg "any('the event cursor was lost' in c.get('text','') for c in calls)" \
    && pass "the cursor-lost announcement" || fail "cursor loss not announced"
dae task create --project drill --objective "after the cursor loss" >/dev/null
dae task dispatch T-5 >/dev/null
dae task verify T-5 >/dev/null 2>&1 || true
wait_tg "any(c.get('method')=='sendMessage' and 'T-5: verified' in c.get('text','') and c.get('thread')==$NEW_THREAD for c in calls)" \
    && pass "the next event landed in the SURVIVING topic" || fail "T-5 did not land in thread $NEW_THREAD"
tgq "sum(1 for c in calls if 'created after a registry loss' in c.get('text',''))" | grep -qx 0 \
    && pass "no orphaned-history notice — the registry survived and the code knows it" || fail "loss-mode notice fired on a cursor-only loss"

echo "[9] backlog on reconnect: ONE digest in General, counting per project, creating nothing"
stop_chat
dae task create --project drill --objective "accumulates while down" >/dev/null
dae task dispatch T-6 >/dev/null
dae task verify T-6 >/dev/null 2>&1 || true
dae task create --project drill2 --objective "a second project accumulates" >/dev/null
dae task dispatch T-7 >/dev/null
dae task verify T-7 >/dev/null 2>&1 || true
CREATES_BEFORE=$(tgq "sum(1 for c in calls if c.get('method')=='createForumTopic')")
start_chat
wait_tg "any(c.get('method')=='sendMessage' and c.get('thread')==0 and c.get('text','').startswith('while disconnected:') for c in calls)" \
    && pass "the digest arrived in General" || fail "no digest"
tgq "sum(1 for c in calls if c.get('text','').startswith('while disconnected:'))" | grep -qx 1 \
    && pass "exactly ONE digest message" || fail "digest count wrong"
tgq "(lambda t=next((c['text'] for c in calls if c.get('text','').startswith('while disconnected:')),''): 'drill' in t and 'drill2' in t)()" | grep -qx True \
    && pass "the digest counts both projects" || fail "digest missing a project"
sleep 0.5
tgq "sum(1 for c in calls if c.get('method')=='createForumTopic')" | grep -qx "$CREATES_BEFORE" \
    && pass "the digest created no topics" || fail "the digest created a topic"

echo "[10] the whole state directory wiped: the one-time announcement, still no replay"
stop_chat
SENDS_BEFORE=$(tgq "sum(1 for c in calls if c.get('method')=='sendMessage' and not c.get('refused'))")
rm -rf "$DATA_DIR/chat"
start_chat
wait_tg "sum(1 for c in calls if 'starting with no topic registry' in c.get('text',''))==2" \
    && pass "the cold-start announcement fired for the wipe" || fail "no announcement after the wipe"
sleep 1
AFTER=$(tgq "sum(1 for c in calls if c.get('method')=='sendMessage' and not c.get('refused'))")
[[ "$AFTER" -le $((SENDS_BEFORE + 2)) ]] && pass "no replay after the wipe (announcement±still-waiting only)" \
    || fail "events replayed after the wipe: $SENDS_BEFORE -> $AFTER"

echo "[11] the drainer: a stranger earns the log line, the operator's chatter earns silence"
LAST_UPDATE=1000
cat > "$FAKE_DIR/inbox.jsonl" <<EOJ
{"update_id": $LAST_UPDATE, "message": {"message_id": 1, "chat": {"id": -100777}, "from": {"id": 999}, "text": "who are you?"}}
{"update_id": $((LAST_UPDATE+1)), "message": {"message_id": 2, "chat": {"id": -100777}, "from": {"id": 111}, "text": "ordinary operator chatter"}}
EOJ
for _ in $(seq 1 100); do
    grep -q "chat: ignoring message from user 999: not on chat-allowlist" "$WORK/chat.err" && break
    sleep 0.1
done
grep -q "chat: ignoring message from user 999: not on chat-allowlist" "$WORK/chat.err" \
    && pass "the refusal line, verbatim, naming the allowlist" || fail "no refusal line in the log"
grep -q "ignoring message from user 111" "$WORK/chat.err" \
    && fail "the allowlisted sender was refused" || pass "allowlisted chatter earned silence in the log"
sleep 0.5
tgq "sum(1 for c in calls if c.get('method')=='sendMessage' and 'who are you' in c.get('text',''))" | grep -qx 0 \
    && pass "no reply was sent to anyone (outbound only)" || fail "the bot answered"

echo
echo "done — the live half is docs/chat-phase2-drill.md, and the sprint closes on its ticked boxes."
