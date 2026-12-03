# Plan: the phone as a proper assistant (two-way voice, acts on the Inbox, drives agents)

Asked 20 Oct. Planning only: nothing below is built yet.

## What you asked for

1. Dictation on the phone works.
2. Two-way communication on the phone: you speak, it answers aloud.
3. The phone app is a real assistant: it takes instructions, acts on the Inbox,
   uses agents to process work, and responds back.

## What exists today (checked in the code, 20 Oct)

| Piece | State |
|---|---|
| Assistant brain | `POST /api/v1/assistant` runs one long-lived jcode session on the Mac, with memory. It sees what the page sends and answers with a reply plus proposed actions. |
| Tools it can use | About 70 MCP tools: Inbox (list, read, reply, done, snooze, forward, file, search), Slack and Teams messages, mail send and drafts, calendar, meetings, tasks, sessions list, `session_send` to an agent. Changes and sends need your approval. |
| Starting an agent | `POST /api/v1/sessions` exists, but there is no assistant tool to start one. |
| Phone reaches the Mac | Yes: Wi-Fi or the internet relay, with a paired token. The assistant endpoint is allowed from a phone. |
| Phone UI | The same web app. The floating Assistant has a voice mode (`useVoice`): it listens, sends the words, and reads the reply with `speechSynthesis`. |
| Speech to text | The Mac's own whisper server (new in 0.1.141), through `POST /api/v1/speech/transcribe`, which a phone can reach. |

## Why dictation fails on the phone (findings, not yet fixed)

1. **No microphone permission in the Android app.** `AndroidManifest.xml` declares
   only `INTERNET`. Without `RECORD_AUDIO`, Android refuses the mic outright.
2. **The WebView never grants the mic to the page.** `MainActivity.kt` has no
   `WebChromeClient.onPermissionRequest`, so `getUserMedia` is refused even if
   the permission existed. (The Mac app grants it in Swift; Android has no
   equivalent yet.)
3. **The mic button hides.** `useDictation` asks `GET /speech/status` and shows
   the button only when a speech server answers on the *Manager's own host*.
   From a phone, "the manager" is the Mac through the relay, so this works only
   if the Mac's engine is running. When the Mac sleeps or Dispatch is closed the
   button vanishes with no explanation.
4. **Reading aloud is the phone's own voice** (`speechSynthesis`), which is
   inconsistent in the Android WebView and often silent.

I have not reproduced these on a device. (1) and (2) are certain from the code:
the app cannot ask for or receive the microphone. (3) and (4) are likely.

## The design

### A. Make dictation work on the phone (small, first)

- Add `RECORD_AUDIO` and `MODIFY_AUDIO_SETTINGS` to the manifest.
- In `MainActivity.kt`: ask Android for the permission at first use and answer
  the WebView's `onPermissionRequest` for audio capture (the page's own origin
  only), like the Mac app already does.
- Phone mic button: always shown on the phone; when the Mac is unreachable it
  says so ("Your Mac is not connected") instead of vanishing.
- Rebuild and sign the APK. Test on the emulator with a real mic recording
  injected, then on a real phone.

### B. Two-way voice, hands-free (the "talk to it" loop)

- A **Talk** mode on the phone: tap once, speak, it answers aloud, then listens
  again (the loop already exists in `useVoice`). Changes:
  - Record on the phone, send to the Mac for speech to text (private, accurate,
    same engine as the Mac).
  - **Speak the reply with a voice from the Mac**, not the WebView: add
    `POST /api/v1/speech/speak` using macOS's `say` (works on every Mac, no
    download), returning audio the phone plays. Optional later: Kokoro for a
    nicer voice if installed. This avoids relying on Android's voices.
  - Barge-in: speaking over it stops the reply.
  - Short spoken replies: the assistant is told when the question was spoken
    (`spoken: true` already exists) so it answers in a sentence or two and puts
    detail on screen.
- Works through the relay, so it works away from home.

### C. The assistant does the work (the real change)

Today the assistant answers and proposes actions from the screen you are on.
For a phone you talk to, it needs to run **errands**: "reply to Srijan that
Friday works, then summarise what the HDFC thread needs from me".

1. **Same tools on the phone.** The phone sends no page context to speak of, so
   the assistant uses its tools (inbox search/read, tasks, calendar, sessions)
   to find what you mean. Most exist; the phone just has to be allowed to use
   the assistant endpoint with tools on (it already is).
2. **Start and follow agents.** New tools: `session_start` (folder or project,
   runtime, prompt), `session_status`, `session_read_latest` (last result).
   "Ask an agent to investigate the BGV failures" starts a jcode session and
   returns at once; the assistant reports back when it finishes.
3. **Errands that outlive the call.** A small "errand" record (what you asked,
   which session or approval it is waiting on, state). The assistant checks it
   and **tells you when it is done**, as a push to the phone and a spoken
   summary the next time you open Talk. Without this, a 10-minute agent task
   would just time out the 2-minute request.
4. **Approvals stay with you, and work by voice.** Sends and changes already
   wait for approval. On the phone an approval becomes a card plus a spoken
   prompt: "Send this to Srijan: 'Friday works.' Say yes to send." Anything
   that leaves the Mac still needs your explicit yes; the assistant never sends
   on its own.
5. **Notifications back to you.** Android notifications for: errand finished,
   approval needed, agent asking a question. (Needs a notification channel in
   the app; today the app has none.)

### D. Safety and limits (decided up front)

- The phone token already cannot reach terminals, MCP, connecting accounts or
  updates. The assistant on the phone adds no new reach: it uses the Mac's
  existing tools, and every send waits for a yes.
- Accounts with "AI off" stay redacted, as now.
- Agents started from the phone run with the same sandbox and approvals as ones
  started on the Mac. A voice instruction never widens what an agent may do.
- A lost phone can already read mail and message agents. Voice adds convenience,
  not new access, but it does raise the cost of a stolen unlocked phone, so:
  token expiry and a "sign this phone out" button come with this work (they were
  already on the list from the security review).

## Order of work and size

| Step | What | Rough size |
|---|---|---|
| 1 | A. Phone dictation: permission, WebView grant, honest "Mac not connected", rebuild APK | 0.5 day |
| 2 | B. `speak` endpoint (macOS `say`), Talk mode on phone, barge-in, short spoken replies | 1.5 days |
| 3 | C1-C2. Assistant tools: start, status and read an agent session | 1 day |
| 4 | C3. Errands: record, follow, report back | 1.5 days |
| 5 | C4. Voice approvals | 1 day |
| 6 | C5. Android notifications and token expiry / sign-out | 1.5 days |

Each step is shippable on its own, and step 1 fixes what you hit today.

## How each step will be checked (so "done" means it works)

- **1:** the APK on the emulator and a real phone: grant the permission, press
  the mic, speak, text appears; with the Mac offline the button explains why.
- **2:** a spoken question in, a spoken answer out, through the relay, with the
  Mac's voice; interrupting it stops it.
- **3-4:** "ask an agent to do X" starts a real session, and the result comes
  back to the phone without a timeout; verified against a real jcode session.
- **5:** a held send is approved and declined by voice; nothing sends without
  the yes.
- **6:** a notification arrives on the phone when an errand finishes.

## Decisions I need from you

1. **Voice for replies.** The Mac's built-in voice (works now, a bit robotic) or
   Kokoro (nicer, needs a download, not on a fresh Mac by default)? I recommend
   starting with the built-in voice.
2. **Hands-free on the phone.** Tap to talk each time (safer), or always
   listening while the app is open (convenient, but it listens to the room)? I
   recommend tap to talk.
3. **Agents from the phone.** May the assistant start new agent sessions on its
   own for an errand, or must you say "go" each time? I recommend: it proposes,
   you say yes, then it runs.
4. **iPhone.** The current phone app is Android only. Is iOS needed?
