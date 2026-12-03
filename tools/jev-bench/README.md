# Jev triage benchmark (POC)

Compares Jev (TypeSafe's typed-decision model) with Dispatch's current
triage (a Claude call per batch of 10) on your own inbox history.

- Ground truth: what you did with each item. `act` = replied, forwarded,
  handed to an agent or made a task; `ignore` = marked done or muted.
- Current: the suggestion triage stored for the item.
- Jev: the same text and questions, as a Choice (suggestion), a Noul
  (for me) and a Choice (urgency), one request per item.

Read-only. Nothing is sent or changed; only TypeSafe receives item text.
Accounts with "Let AI read this account" off are skipped.

```
python3 tools/jev-bench/bench.py build  --out "$JCODE_SCRATCH_DIR/jev"   # no key needed
export TYPESAFE_API_KEY=...            # console.typesafe.ai/keys (keep it out of git)
python3 tools/jev-bench/bench.py run    --out "$JCODE_SCRATCH_DIR/jev" --limit 30   # smoke test
python3 tools/jev-bench/bench.py run    --out "$JCODE_SCRATCH_DIR/jev"              # all (~$0.01)
python3 tools/jev-bench/bench.py report --out "$JCODE_SCRATCH_DIR/jev"
```

Baseline on 6 Oct 2026 (289 items you decided, 56 act / 233 ignore):
current triage accuracy 72.0%, act precision 38.3%, recall 73.2%, F1 0.50.

The dataset is read from the running Dispatch's API (it decrypts sealed
message text); items still sealed are skipped, never sent. `--limit N` picks
a seeded sample with the same act/ignore and source mix. The "best P(act)"
line tunes its threshold on the same items, so it is optimistic.
`test_bench.py` checks the run/report paths against a local fake of the API
(no key, no cost).

## Results, 6 Oct 2026 (jev-1.13.0, 289 items you decided: 56 act, 233 ignore)

| | flagged | precision (act) | recall (act) | accuracy | per item | per 1,000 items |
|---|---|---|---|---|---|---|
| Current (Claude Sonnet/Opus, batched) | 107 | 38.3% | 73.2% | 72.0% | not measured here (one call per 10 items) | (Claude plan) |
| Jev v1: same 5-way question | 199 | 24.1% | 85.7% | 45.0% | 0.54 s | $0.043 |
| Jev v2: 4 atomic Nouls with your identity, AUC 0.77 | | | | | 0.58 s | $0.045 |
| Jev v2, combined in code (5-fold CV), at the current recall | 119 | 34.5% | 73.2% | | | |

Findings: Jev is fast (0.5 s, any number in parallel) and nearly free, but
on "does this need me" it is not better than the current triage. v1 flags
almost everything with people in it (75 handovers you just marked done).
v2's best signals: "asks me directly" (AUC 0.67) and "automated" (0.60
inverted); "resolved" says little. Combined, it reaches about the current
model's quality, slightly behind at matched recall.

Caveats: ground truth is what you did in Dispatch (replies from your phone
or mails you just ignored are not seen), 56 positives is small, Jev saw
1,500 characters vs 5,000 for Claude, and Claude also sees your habits and
recent corrections.
