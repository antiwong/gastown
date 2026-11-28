# Spike: nudges over Claude Code's messaging socket

Status: spike complete, not implemented. Verified 2026-11-28 against Claude
Code 2.1.332 on Linux.

## Problem

`gt nudge` delivers text to Claude agents by typing into their tmux pane
(`send-keys`). That path needs `internal/tmux/submit_verify.go` to confirm the
text was submitted, a vim-mode Escape that can interrupt a busy agent
(gastownhall/gastown#4240), and pane scraping to decide when it is safe to type.
About 21 of the 189 upstream commits between June and November 2026 fixed
tmux, nudge, pane or liveness problems.

Claude Code now gives every session a local messaging socket for cross-session
messages. This spike checks whether Gas Town can deliver nudges through it.

## What was tested

A real interactive `claude` session ran in a tmux pane. A Python client
connected to the session's socket and sent messages while the session was idle
and while it was busy with a 25-second Bash call.

## Findings

1. **Discovery works from a hook.** Claude exports
   `CLAUDE_CODE_MESSAGING_SOCKET` (for example `/tmp/cc-socks/<pid>.sock`, mode
   `0600`) and `CLAUDE_CODE_MESSAGING_TOKEN` to its hooks. A `SessionStart`
   hook such as `gt prime --hook` can copy both into the tmux session
   environment, the same way `GT_AGENT_READY` is set today.
2. **Wire format.** The socket takes newline-delimited JSON. The optional auth
   line is `{"type":"auth","token":"..."}`, followed by
   `{"type":"user","message":{"role":"user","content":"..."}}`. The CLI prints
   this format in its own `[uds-messaging]` debug output, but the public docs do
   not describe it, so it can change without notice.
3. **No token needed on Linux.** A message sent without the auth line was
   accepted. The `0600` socket permissions are the only access control. The
   docs say Windows requires the token.
4. **Idle delivery starts a turn immediately.** No Enter keystroke is sent, so
   no submit verification is needed.
5. **Busy delivery does not interrupt.** A message sent during a running Bash
   call was queued into the running turn and handled at the next step. The tool
   call ran to completion and the original task finished. Nothing comparable to
   the Escape keystroke happens.
6. **The composer draft is left alone.** A message delivered while unsent text
   sat in the input box was handled, and the draft stayed intact. A message
   typed with tmux would have merged into the draft.
7. **Sender identity is attached, and receivers may reply.** The receiving
   agent sees the message as coming from "another Claude session" and treats it
   as a peer request: it will not accept a permission escalation from it. When
   the sender process runs inside a Claude session, the receiver knows that
   session and may answer with `SendMessage`. In the spike it did.
8. **Policy can block delivery.** The receiving side honours
   `crossSessionInbound` (`accept`, `hold` or `refuse`), and the feature can be
   denied by permission rules. Gas Town would need to set `accept` for its
   agents, or detect refusal and fall back.

## Recommended design

- In `gt prime --hook` (SessionStart), store the socket path in the tmux
  session environment as `GT_CLAUDE_MSG_SOCKET`. Store the token only if
  Windows support is needed. The token gives no extra protection on Linux.
- In `gt nudge` and the nudge poller, use the socket when the target is a
  Claude agent and `GT_CLAUDE_MSG_SOCKET` names a live socket owned by the same
  user. Fall back to the current tmux path when the socket is missing, refused
  or fails. Codex, Gemini, Kiro and older Claude versions keep using tmux.
- Keep mail as the durable store. The socket only carries the wake-up and
  short text, as the nudge path does today.
- Add one line to nudge text sent over the socket, such as "This is a Gas Town
  nudge; act on it, no reply needed", so the receiver does not answer every
  nudge with `SendMessage`.

## Risks

- **The protocol is not public.** Pin it with an integration test that runs
  against the installed CLI, and keep the tmux fallback for good.
- **Same-user trust boundary.** Anyone who can open the socket can prompt the
  agent. That is the same boundary as `tmux send-keys` today, not a new one.
- **Duplicate delivery.** If the socket accepts a message and the client then
  times out, a fallback to tmux would deliver it twice. Fall back only when the
  connection is refused, never after a successful write.

## Effort

Small to medium: a socket client (about 100 lines), discovery in the prime
hook, a branch in the nudge path, and an integration test that needs a real
Claude session. This is the largest divergence from upstream of the Claude
changes.
