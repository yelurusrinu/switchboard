# Switchboard

**Speak to your whole organisation.** Team Thanos, Build with Gemini, PS 01:
Voice-Powered Enterprise Knowledge & Decision Agent.

Switchboard is a voice-first internal tool. Anyone in an organisation can ask a
question or ask for work to be done by speaking English, Hindi, Tamil, or a mix such as
Hinglish and Tanglish. It answers from the organisation's own knowledge, cites
its sources, and changes records only after the speaker confirms.

## What it does

| Feature | Where |
|---|---|
| Real-time voice with interruptions (Gemini Live native audio) | Voice → Talk |
| Cross-language search: a Hinglish question finds a Hindi circular | Voice → Talk, Knowledge |
| Newer, more authoritative sources win, and the old one is marked superseded | Voice → Talk, Context map |
| Spoken requests become records (work orders, tickets, stock, incidents, flags, messages) after a read-back and confirm | Voice → Talk |
| Approvals: high priority, SEV1/SEV2, flag changes and big stock moves wait for a senior person | Voice → Briefing |
| Organisation tree: units, people, machines, open work, alerts | Voice → Organisation |
| Communication learning: how each person writes, in what language, to whom, at what hours, who answers what | Voice → People & comms |
| Upload documents in any language (PDF, Word, Markdown, text) | Voice → Knowledge |
| Context cards pop up while a meeting is recorded | Meetings |
| Phone numbers, emails, Aadhaar, PAN and card numbers masked in logs | Voice → Settings |
| Metrics: first-audio latency p50/p90, answer accuracy, time saved, cost per turn | Voice → Metrics |
| Shift report and morning briefing | Voice → Shift report, Briefing |

It works for three kinds of organisation, each with its own demo data, tools and
prompts: a software company, a factory and a field-service business.

## Run it

Requires Go 1.24+, Node 20+ with pnpm, and a Gemini API key from Google AI Studio.

```sh
cd web && pnpm install && pnpm build
cd ../backend && go build -o ../equal-work-manager ./cmd/server
cd .. && ./equal-work-manager -addr 127.0.0.1:7777 -local-trust -db ./data/manager.db
```

Open http://127.0.0.1:7777, choose **Voice**, pick an organisation type, then add
the Gemini key under the settings icon. To use it from a phone on the same Wi-Fi,
add `-tls`, change the address to `0.0.0.0:7777` and drop `-local-trust`, so
people have to sign in.

## How it fits together

```
Phone / browser ── mic audio, WebSocket ──▶ Go server ── Gemini Live (native audio, tools)
                                              │
                                              ├── search_knowledge: cross-language, authority + recency + feedback
                                              ├── propose_action → read-back → confirm → approval → record
                                              ├── org tree, comms profiles, context graph, meeting context
                                              └── SQLite: docs, records, people, messages, voice logs
```

The voice code is in `backend/internal/api/voice*.go`, `backend/internal/store/field*.go`,
`backend/internal/store/packs.go` and `web/src/talk/`.

## Checks

```sh
cd backend && go test ./internal/api ./internal/store   # includes the 15-question golden set
cd web && npx vitest run src/talk                       # Organisation, People & comms, Knowledge
node web/scripts/switchboard-check.mjs                  # every Voice page, 3 org types, desktop and phone
```

Switchboard is built on Dispatch, an agent-management app by its original author,
used with permission. Dispatch's inbox, agents and tasks are still available in
the app.
