#!/usr/bin/env bash
# Copyright (C) 2026 Techdelight BV
#
# Chat-interface Phase 1 exit drill (docs/chat-interface-plan.md §4):
# generate a known event sequence against a real control daemon, kill and
# restart the tailer mid-stream, and assert every event is observed exactly
# once with the cursor file matching the last seq. Also drills D4's
# initial-value rule: a cold start begins at the latest seq and replays
# nothing.
#
# Assertion-counted in the spike-forge-contract.sh style: a silently skipped
# block must not read as a clean run, so the expected count is asserted.
#
# Self-contained: builds the binaries, runs in a throwaway data dir with the
# fake runner/verifier — no Docker, no messenger, nothing durable touched.
set -euo pipefail

REPO_ROOT=$(cd "$(dirname "$0")/.." && pwd)
WORK=$(mktemp -d /tmp/chat-drill.XXXXXX)
BIN_DIR="$WORK/bin"; DATA_DIR="$WORK/data"
mkdir -p "$BIN_DIR" "$DATA_DIR"

PASS=0; FAIL=0
pass() { echo "  ✓ $1"; PASS=$((PASS+1)); }
fail() { echo "  ✗ $1"; FAIL=$((FAIL+1)); }
finish() {
    stop_tailer || true
    # Kill the drill's own daemon BEFORE removing the workspace: the pid file
    # is the only name we have for it, and the first version of this script
    # deleted the file first and leaked a daemon per run.
    pid="$(cat "$DATA_DIR/.daedalus/control.pid" 2>/dev/null)" && kill "$pid" 2>/dev/null || true
    echo; echo "── summary ── $PASS passed, $FAIL failed (expected $EXPECTED_CHECKS)"
    if [[ "$PASS" -eq "$EXPECTED_CHECKS" && "$FAIL" -eq 0 ]]; then
        rm -rf "$WORK"
    else
        echo "workspace kept for inspection: $WORK"
        exit 1
    fi
}
EXPECTED_CHECKS=10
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

TAILER_PID=""
start_tailer() { # start_tailer <outfile>
    # The binary is backgrounded DIRECTLY (env-prefixed simple command), not
    # via the dae() wrapper: `func args &` backgrounds a subshell, $! names
    # that subshell, and SIGTERM then kills the wrapper while the tailer
    # lives on orphaned — which this drill's first run caught as duplicated
    # seqs from two tailers sharing one cursor.
    NO_COLOR=1 DAEDALUS_DATA_DIR="$DATA_DIR" DAEDALUS_CONTROL_FAKE_RUNNER=success DAEDALUS_CONTROL_FAKE_VERIFY=pass \
        "$BIN_DIR/daedalus" chat --dry-run --poll 200ms --cursor "$DATA_DIR/chat/cursor" >"$1" 2>"$1.info" &
    TAILER_PID=$!
}
stop_tailer() {
    [[ -n "$TAILER_PID" ]] || return 0
    kill -TERM "$TAILER_PID" 2>/dev/null || true
    wait "$TAILER_PID" 2>/dev/null || true
    TAILER_PID=""
}
wait_lines() { # wait_lines <file> <n> — waits for at least n lines
    for _ in $(seq 1 100); do
        [[ "$(wc -l < "$1" 2>/dev/null || echo 0)" -ge "$2" ]] && return 0
        sleep 0.1
    done
    return 1
}

echo "[0] build"
( cd "$REPO_ROOT" && go build -o "$BIN_DIR/daedalus" ./cmd/daedalus \
                  && go build -o "$BIN_DIR/daedalus-control" ./cmd/daedalus-control )

echo "[1] seed a board with history the tailer must NOT replay"
proj="$WORK/proj"; mkdir -p "$proj"
( cd "$proj" && git init -q && git config user.email d@drill && git config user.name drill \
  && echo seed > seed.txt && git add -A && git commit -q -m init )
python3 - "$DATA_DIR/projects.json" drill "$proj" <<'PY'
import json,os,sys
path,name,dir=sys.argv[1:4]
reg=json.load(open(path)) if os.path.exists(path) else {"version":3,"projects":{}}
reg.setdefault("projects",{})[name]={"directory":dir,"target":"dev"}
json.dump(reg,open(path,"w"))
PY
dae task create --project drill --objective "history before the tailer existed" >/dev/null
dae task cancel T-1 >/dev/null
PRE_SEQ=$(max_seq)
[[ "$PRE_SEQ" -gt 0 ]] && pass "seeded $PRE_SEQ pre-existing events" || fail "seeding produced no events"

echo "[2] cold start: begins at latest, replays nothing (D4)"
start_tailer "$WORK/run1.tsv"
for _ in $(seq 1 100); do [[ -f "$DATA_DIR/chat/cursor" ]] && break; sleep 0.1; done
sleep 1   # a full poll with nothing new
stop_tailer
[[ ! -s "$WORK/run1.tsv" ]] && pass "cold start printed nothing for $PRE_SEQ old events" \
    || { fail "cold start replayed history"; head "$WORK/run1.tsv"; }
[[ "$(cursor)" == "$PRE_SEQ" ]] && pass "fresh cursor == latest seq ($PRE_SEQ)" \
    || fail "fresh cursor $(cursor) != latest seq $PRE_SEQ"

echo "[3] stream, kill mid-stream"
start_tailer "$WORK/run2.tsv"
dae task create --project drill --objective "work the tailer watches" >/dev/null
dae task dispatch T-2 >/dev/null
dae task verify T-2 >/dev/null 2>&1 || true   # fake verify; verdict either way is events
wait_lines "$WORK/run2.tsv" 2 || true
stop_tailer   # SIGTERM between rows — the cursor holds the last PRINTED seq
RUN2_LINES=$(wc -l < "$WORK/run2.tsv")
[[ "$RUN2_LINES" -ge 1 ]] && pass "tailer observed the stream ($RUN2_LINES rows before the kill)" \
    || fail "tailer observed nothing before the kill"
LAST2=$(tail -1 "$WORK/run2.tsv" | cut -f1)
[[ "$(cursor)" == "$LAST2" ]] && pass "cursor after kill == last observed seq ($LAST2)" \
    || fail "cursor $(cursor) != last observed seq $LAST2 — it moved ahead of or behind what was printed"

echo "[4] restart: resume, finish the stream, take new events"
start_tailer "$WORK/run3.tsv"
dae task create --project drill --objective "work created after the restart" >/dev/null
dae task cancel T-3 >/dev/null
sleep 2   # let the tailer drain and go idle
stop_tailer
FINAL_SEQ=$(max_seq)
OBSERVED=$(cat "$WORK/run2.tsv" "$WORK/run3.tsv" | cut -f1 | sort -n)
DUPES=$(echo "$OBSERVED" | uniq -d)
[[ -z "$DUPES" ]] && pass "no event observed twice across the kill/restart" \
    || fail "duplicated seqs across restart: $(echo $DUPES | head -c 80)"
EXPECTED_SEQS=$(db "SELECT seq FROM events WHERE seq > $PRE_SEQ ORDER BY seq;")
if [[ "$OBSERVED" == "$EXPECTED_SEQS" ]]; then
    pass "every event after the cold-start cursor observed exactly once ($(echo "$OBSERVED" | wc -l) events)"
else
    fail "observed set != event log after seq $PRE_SEQ"
    diff <(echo "$EXPECTED_SEQS") <(echo "$OBSERVED") | head
fi
[[ "$(cursor)" == "$FINAL_SEQ" ]] && pass "final cursor == last seq ($FINAL_SEQ)" \
    || fail "final cursor $(cursor) != last seq $FINAL_SEQ"

echo "[5] verdicts: the classification runs live"
ALL="$WORK/all.tsv"; cat "$WORK/run2.tsv" "$WORK/run3.tsv" > "$ALL"
grep -Pq "\tnotify\t" "$ALL" && pass "a notify moment was classified (task verdict rows)" \
    || fail "no notify verdict in the stream — T-2's verification should have produced one"
grep -P "\tignore\t" "$ALL" | grep -q "queued" && pass "dispatch plumbing classified ignore" \
    || fail "no ignore verdict for a queued transition"

