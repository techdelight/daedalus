# Chat interface — operator setup

*The one-time setup the plan's §5 owes: everything between "I have a phone"
and a bot that delivers daedalus notifications into a Telegram group. Written
during P2-M3; config and the topic registry (M1/M2) are built, live delivery
lands with M3. Until then `daedalus chat --dry-run` is the only mode, and it
needs none of the Telegram half.*

## The shape, in one paragraph

One bot, one **forum supergroup** (a Telegram group with Topics enabled), and
inside it one topic per project — created by the bot itself the first time a
project has something to say, never by hand (decision D5). Task- and
project-scoped notifications go to the owning project's topic; queue- and
programme-scoped messages, announcements and the reconnect digest go to
General (requirement R5.1). Only allowlisted Telegram accounts are ever
answered; everyone else gets silence and a log line (R4.1/R4.4).

## 1. The Telegram half (once)

1. **Create the bot.** Message [@BotFather](https://t.me/BotFather), send
   `/newbot`, follow the two prompts. The reply contains the bot token
   (`123456789:AbCd…`). That token is a credential — it goes into
   `config.json` (section 2 below) plus the one setup curl in step 4, and
   nowhere else: never into a repo, a script, or a shell history you keep.

2. **Create the group and enable Topics.** Create a new Telegram group with
   yourself in it. In the group's settings, enable **Topics**. Telegram
   converts the group to a supergroup when you do this, and *that changes the
   group's chat id* — so enable Topics first and collect ids after, not
   before.

3. **Add the bot as admin.** Add the bot to the group, then promote it to
   admin with at least the **Manage Topics** right — `createForumTopic` is
   refused without it, and per-project topics are the whole point. Admin
   status also means the bot receives every group message (Telegram's privacy
   mode does not apply to admins), which step 11 of the exit drill and
   Phase 3 both depend on.

4. **Collect the two ids.** Send any message in the group (General is fine),
   then ask the bot what it saw:

   ```sh
   curl -s "https://api.telegram.org/bot<TOKEN>/getUpdates"
   ```

   In the JSON, `message.chat.id` is the forum group's chat id — negative,
   starting `-100` — and `message.from.id` is your own user id for the
   allowlist. Do this **before** live mode ever runs: `getUpdates` allows one
   consumer, so a curl while `daedalus chat` is polling either steals an
   update from the bot or is refused with a 409.

## 2. The daedalus half (once)

The three keys live in the same `config.json` that already holds
`auth-token` — the **active version's** file, `<prefix>/current/config.json`
(default prefix `~/.local/share/daedalus`). The binary resolves its config
beside its own real path, through the `current` symlink the installer
manages — a `config.json` at the prefix root is never read, so putting the
keys there earns you the missing-keys refusal with the keys "already
entered". Same posture as `auth-token`: entered once, never committed, and
the token never appears in any log or error this code writes (R4.3).

```json
{
  "chat-bot-token": "123456789:AbCd…",
  "chat-allowlist": [111111111],
  "chat-forum-group": -1001234567890
}
```

- `chat-bot-token` — the BotFather credential, as a string.
- `chat-allowlist` — the Telegram user ids allowed to be answered, as an
  array of numbers. Several people means several ids.
- `chat-forum-group` — the forum supergroup's chat id, as a number,
  negative `-100…` form included.

If any key is missing, `daedalus chat` fails at startup with **one** error
naming all three keys and where they go — fix the file once, not three
times.

Upgrades carry these keys forward: `setup.sh` merges every key of the
active version's config into the new version's (`daedalus config-carry`,
run before the version flip). One consequence worth knowing: if this file
was hand-edited into something that is not valid JSON — a trailing comma
is enough — the upgrade stops loudly with the old version still active;
fix the file and rerun the installer.

## 3. Running it

- **Today (through M2):** `daedalus chat --dry-run` tails the event log and
  prints what would be sent, with the real notify/ignore classification and a
  persisted cursor. `--cursor <path>` overrides the cursor file,
  `--poll <duration>` the 2s tail cadence. A bare `daedalus chat` refuses
  loudly on purpose; live mode is M3, and a bare invocation that silently
  dry-ran would turn into a different command under your feet when it lands.
- **After M3:** `daedalus chat` is live mode — the long poll, the topics, the
  delivery. Same config, nothing else to set up.

State lives under `<data-dir>/chat/` (the installer points `data-dir` at
`<install-dir>/.cache`): `cursor` is the last-delivered event position, and
`registry.json` is the project → topic map
(`{"bornInLoss": bool, "topics": {"<project>": <threadID>}}`). Neither is
yours to edit in normal operation — they are listed so a backup or a wipe
is an informed one. The one exception is clearing `bornInLoss` after a
registry loss, below.

## 4. What to expect, and what recovers on its own

First live start on a fresh install announces itself once in General:

> starting with no topic registry; if this install previously had topics,
> new ones will be created alongside them

— followed, if decisions are already open, by a `still waiting:` line
naming them — then creates each project's topic on that project's first
message. Every
recovery below is automatic — the notices exist so history that is gone is
never silently pretended whole:

- **A topic was deleted by hand.** The next message for that project
  recreates it once, opening with: *"this topic was recreated — the old
  topic's history was deleted with it."*
- **`registry.json` alone is lost.** Topics are rebuilt as projects speak,
  each opening with: *"this topic was created after a registry loss — if
  this project had a topic before, its earlier history is in an older one."*
  That hedged wording is deliberate and persists across restarts until you
  clear it: stop `daedalus chat`, delete the `bornInLoss` field from
  `registry.json`, restart — **in that order**; an edit under a running
  process is silently overwritten on its next write, which leaves the flag
  looking unclearable (design §3.2).
- **`cursor` alone is lost.** General gets: *"the event cursor was lost: an
  unknown number of events between the last delivery and now were skipped.
  Resuming from the present."* — followed, if decisions are open, by a
  `still waiting:` line naming them: the gap is exactly when restating
  them matters. Nothing is replayed — the cursor is born at the present,
  so a loss degrades to a stated unknown, never to a false "nothing
  happened".
- **The whole state directory is wiped.** The cold-start announcement above,
  in the existing group: old topics stay (Telegram's history is Telegram's),
  new ones appear alongside them, and nothing replays.
- **Backlog while the process was down.** On restart, one digest in General
  counting what accumulated per project, instead of a flood — plus a
  `still waiting:` line naming the decisions open right now, so a count of
  settled transitions never buries a live ask.

Messages *to* the bot: an account not on `chat-allowlist` gets no reply ever;
the only trace is a log line — `chat: ignoring message from user <id>: not on
chat-allowlist`. An allowlisted account's ordinary group chatter also gets
silence (R4.4); in Phase 2 the bot speaks and listens to nothing.
