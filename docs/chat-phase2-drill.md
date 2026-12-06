# Chat Phase 2 — the live drill (operator checklist)

*The eleven steps of the plan's Phase 2 exit checkpoint
(chat-interface-plan.md §5), as boxes. Run them **in order** — later steps
depend on state earlier ones create — against a real bot, a real forum
supergroup, and a real second account, set up per
[chat-operator-setup.md](chat-operator-setup.md). One assertion per step,
so a skipped step cannot read as green.*

**Sprint 73 closes on the TICKED boxes, not on this page existing.** Only
the operator holds the bot token and the supergroup, so only the operator
can tick them. The scripted half (`scripts/drill-chat-phase2.sh`, green in
CI) covers the request shapes and the file states; nothing on this page is
provable from inside a test — every box below is Telegram's real behaviour
or a phone's.

- [ ] **1. Drive a task to awaiting-approval.** Assert: the notification
  arrives **in that project's topic** — not General, not another topic.
- [ ] **2. Drive an event in a second project, one with no topic yet.**
  Assert: the topic **appears**. (Step 1 already created the first
  project's topic, so only a different project asserts creation on first
  use.)
- [ ] **3. Delete that topic by hand, drive another event.** Assert: the
  topic is **recreated**, and it opens with the stated history-was-lost
  notice: *"this topic was recreated — the old topic's history was deleted
  with it."*
- [ ] **4. Remove the whole state directory (`<data-dir>/chat/`) and
  restart against the same group.** Assert: the one-time no-registry
  announcement appears **in General**: *"starting with no topic registry;
  if this install previously had topics, new ones will be created
  alongside them."*
- [ ] **5. Restart again with no event in between.** Assert: **no second
  announcement.**
- [ ] **6. Drive one event.** Assert: the **duplicate topic appears beside
  the original** (the old topics belong to Telegram; the registry was
  wiped, so a new one is born).
- [ ] **7. Same event, asserted separately.** Assert: **no replay of older
  events** — the D4 start-from-latest rule, observed live.
- [ ] **8. Same event, asserted separately.** Assert: **no**
  orphaned-history notice — a lazy registry fails exactly here, by
  misreading step 5's quiet-board restart as a loss.
- [ ] **9. Delete the cursor file alone and restart.** Assert: the
  cursor-lost announcement appears **in General**: *"the event cursor was
  lost: an unknown number of events between the last delivery and now were
  skipped. Resuming from the present."* (Depends on step 6 having written
  a registry entry — the surviving registry is what makes this loss
  detectable.)
- [ ] **10. Stop the process, generate several events, restart.** Assert:
  **one digest in General** — `while disconnected: …` counting per
  project, with a `still waiting:` line when decisions are open.
- [ ] **11. Message the bot from a non-allowlisted account.** Assert: the
  **log line** naming the allowlist as the refusal reason — `chat:
  ignoring message from user <id>: not on chat-allowlist` — the line, not
  the silence, because silence is also what ordinary group text from an
  allowlisted account earns (R4.4).

When all eleven boxes are ticked, Sprint 73's Phase 2 exit checkpoint is
met; record the tick date here: **ran on: ____ , by: ____**.
