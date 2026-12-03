#!/usr/bin/env python3
"""
Jev vs Dispatch's current triage, on your own inbox history.

Ground truth is what you actually did with each item (inbox_activity, plus
awaiting_since for emails you replied to from Gmail itself):
  act     you replied, forwarded, handed it to an agent, or made a task
  ignore  you marked it done or muted the sender, and did none of the above

The current model's prediction is the suggestion it stored (inbox_triage):
reply / handover / task -> act; done / wait -> ignore.

Jev gets the same item text (sender, channel, subject, the last ~1,500
characters of the conversation) and the same questions as the triage
prompt, as typed questions: a Choice for the suggestion, a Noul for "is it
for me", a Choice for urgency. Jev's act/ignore is its suggestion mapped the
same way, plus a probability (P(act)) so a threshold can be tuned.

Read-only: opens the Dispatch database read-only, sends nothing anywhere but
TypeSafe, writes results to the scratch folder you pass. Accounts with
"Let AI read this account" off are skipped.

  python3 tools/jev-bench/bench.py build  --out $SCRATCH/jev      # dataset only, no key needed
  python3 tools/jev-bench/bench.py run    --out $SCRATCH/jev      # needs TYPESAFE_API_KEY
  python3 tools/jev-bench/bench.py report --out $SCRATCH/jev
"""
import argparse, json, os, sqlite3, statistics, sys, time, urllib.request, urllib.error
from concurrent.futures import ThreadPoolExecutor

DB = os.path.expanduser("~/Library/Application Support/jcode-manager/manager.db")
API = os.environ.get("JEV_API", "https://api.typesafe.ai/v1/systemone")  # JEV_API: tests only
MODEL = os.environ.get("JEV_MODEL", "jev-latest")
PRICE_PER_MTOK = 0.042  # input tokens; output free (docs.typesafe.ai/models)

ACT = {"reply", "handover", "task"}

QUESTIONS = {
    "suggestion": {
        "type": "choice",
        "instructions": "What should the user (the inbox owner) do with this item?",
        "criteria": {
            "done": "Nothing to do: FYI, newsletter, notification, automated alert, or already handled",
            "reply": "The user should answer it themselves",
            "handover": "Real work (investigate, fix, check data) that someone or an agent should do",
            "task": "The user must do something later that is not just a reply",
            "wait": "Someone else is handling it, or it needs time before anything can be done",
        },
    },
    "for_me": {
        "type": "noul",
        "instructions": "This item is really for the user personally (not a mailing list, not an automated notice, not someone else's job, not only copied).",
    },
    "urgency": {
        "type": "choice",
        "instructions": "How urgent is this for the user?",
        "criteria": {
            "high": "A client or production problem, a deadline today, or someone blocked",
            "normal": "Ordinary work that needs attention in the next day or so",
            "low": "Newsletters, notifications, FYI",
        },
    },
}


def connect():
    return sqlite3.connect(f"file:{DB}?mode=ro", uri=True)


def build(out):
    """From the running Dispatch's own API (it holds the decryption key: the
    database seals message text, so reading it directly gives ciphertext)."""
    base = os.environ.get("DISPATCH_URL", "http://127.0.0.1:7788")
    get = lambda p: json.load(urllib.request.urlopen(base + p, timeout=60))
    db = connect()
    no_ai = set()
    for src, settings in db.execute("select source, settings from inbox_integrations"):
        try:
            if json.loads(settings or "{}").get("noAI"):
                no_ai.add(src)
        except ValueError:
            pass
    acts = {}
    for a in get("/api/v1/inbox/activity?days=365")["items"]:
        acts.setdefault(a["itemId"], set()).add(a["action"])
    rows = []
    for i in get("/api/v1/inbox?all=1")["items"]:
        t = i.get("triage")
        if not t:
            continue
        rows.append((i["id"], i.get("conn") or i["source"], i["source"], i.get("sender", ""), i.get("channel", ""), i.get("title", ""),
                     i.get("fullContent", ""), i.get("summary", ""), i.get("awaitingSince", ""), ",".join(sorted(acts.get(i["id"], ()))),
                     t.get("suggestion", ""), t.get("urgency", ""), t.get("forMe", True), t.get("model", "")))
    items = []
    for (iid, conn, source, sender, channel, title, content, summary, awaiting, acts, sug, urg, forme, model) in rows:
        if conn in no_ai:
            continue
        acts = acts or ""
        if any(a in acts for a in ("reply", "forward", "handover", "task")) or awaiting:
            label = "act"
        elif "done" in acts or "mute" in acts:
            label = "ignore"
        else:
            continue  # no decision by the user: not ground truth
        text = (content or summary or "").strip()
        if text.startswith("enc1:") or (title or "").startswith("enc1:"):
            continue  # still sealed: never send ciphertext
        # The newest part of the thread is what triage is about.
        text = text[-1500:]
        state = f"Source: {source}\nFrom: {sender}\nChannel: {channel}\nSubject: {title}\n\n{text}"
        items.append({
            "id": iid, "source": source, "label": label,
            "current": {"suggestion": sug, "urgency": urg, "for_me": bool(forme), "model": model,
                        "pred": "act" if sug in ACT else "ignore"},
            "state": state,
        })
    os.makedirs(out, exist_ok=True)
    with open(os.path.join(out, "dataset.jsonl"), "w") as f:
        for it in items:
            f.write(json.dumps(it) + "\n")
    n_act = sum(i["label"] == "act" for i in items)
    print(f"dataset: {len(items)} items ({n_act} act, {len(items) - n_act} ignore), skipped AI-off accounts: {sorted(no_ai) or 'none'}")
    print(f"est. Jev cost for one run: ~${len(items) * 700 / 1e6 * PRICE_PER_MTOK:.4f}")


def ask_jev(state, key, questions=None):
    body = json.dumps({"state": state, "model": MODEL, "questions": questions or QUESTIONS}).encode()
    req = urllib.request.Request(API, data=body, headers={"Authorization": f"Bearer {key}", "Content-Type": "application/json"})
    for attempt in range(5):
        t0 = time.time()
        try:
            with urllib.request.urlopen(req, timeout=60) as r:
                data = json.load(r)
            return data, time.time() - t0
        except urllib.error.HTTPError as e:
            if e.code == 429 or e.code >= 500:
                time.sleep(float(e.headers.get("retry-after") or 2 ** attempt))
                continue
            raise RuntimeError(f"HTTP {e.code}: {e.read()[:300]!r}")
    raise RuntimeError("gave up after retries")


# v2: atomic questions (TypeSafe's advice: one gut-check per question, combine
# in code) with the context Claude's prompt has, the user's identity and that
# copied / automated / someone-else's mail is not theirs to act on.
ME = os.environ.get("DISPATCH_ME", "Bhargava (bhargava@equal.in), at Equal")
QUESTIONS_V2 = {
    "asks_me": {"type": "noul", "instructions": f"In the newest message, someone directly asks {ME} by name or role to answer, decide, approve or do something."},
    "someone_else": {"type": "noul", "instructions": f"The newest message is addressed to or being handled by someone other than {ME} (another team, a colleague, a vendor), and {ME} is only copied or informed."},
    "automated": {"type": "noul", "instructions": "This is an automated notification, newsletter, alert, report, or a ticket-system update, not a person writing."},
    "resolved": {"type": "noul", "instructions": "The newest message says the matter is resolved, done, thanked, or only acknowledges."},
    "suggestion": QUESTIONS["suggestion"],
}


def v2_act(a):
    """Act when asked directly and not someone else's, automated or resolved."""
    p = a["asks_me"]["noul"] * (1 - a["someone_else"]["noul"]) * (1 - a["automated"]["noul"]) * (1 - a["resolved"]["noul"])
    return p


def ask_v2(it, key):
    data, secs = ask_jev(f"The inbox owner is {ME}.\n\n" + it["state"], key, QUESTIONS_V2)
    a = data["answers"]
    return {"id": it["id"], "model": data.get("model"), "secs": secs, "usage": data.get("usage", {}),
            "p_act": v2_act(a), "suggestion": a["suggestion"]["choice"], "confidence": a["suggestion"].get("confidence"),
            "nouls": {k: a[k]["noul"] for k in ("asks_me", "someone_else", "automated", "resolved")}}


def sample(items, n):
    """A small run that looks like the whole set: the same act/ignore and
    source mix, picked the same way every time (seeded), so a smoke test of
    30 items is not 30 Outlook notifications."""
    import random
    rng = random.Random(7)
    groups = {}
    for it in items:
        groups.setdefault((it["label"], it["source"]), []).append(it)
    picked = []
    for key, group in sorted(groups.items()):
        rng.shuffle(group)
        picked += group[: max(1, round(n * len(group) / len(items)))]
    rng.shuffle(picked)
    return picked[:n]


def typesafe_key():
    """TYPESAFE_API_KEY from the environment, else the macOS keychain item
    added with: security add-generic-password -a "$USER" -s TYPESAFE_API_KEY -w
    (read only for this run, never printed or written anywhere)."""
    key = os.environ.get("TYPESAFE_API_KEY", "").strip()
    if key:
        return key
    import subprocess
    try:
        r = subprocess.run(["security", "find-generic-password", "-a", os.environ.get("USER", ""), "-s", "TYPESAFE_API_KEY", "-w"],
                           capture_output=True, text=True, timeout=10)
        return r.stdout.strip() if r.returncode == 0 else ""
    except (OSError, subprocess.TimeoutExpired):
        return ""


def run(out, limit, workers):
    key = typesafe_key()
    if not key:
        sys.exit("No TypeSafe key: set TYPESAFE_API_KEY, or add it to the keychain with\n"
                 "  security add-generic-password -a \"$USER\" -s TYPESAFE_API_KEY -w\n"
                 "The dataset is built; nothing was sent.")
    items = [json.loads(l) for l in open(os.path.join(out, "dataset.jsonl"))]
    if limit:
        items = sample(items, limit)
    done = {}
    path = os.path.join(out, "jev.jsonl")
    if os.path.exists(path):
        for l in open(path):
            r = json.loads(l)
            if "error" not in r:  # a failed ask (bad key, outage) is asked again
                done[r["id"]] = r
    todo = [i for i in items if i["id"] not in done]
    print(f"{len(todo)} to ask ({len(done)} already done), model {MODEL}, {workers} at a time")

    def one(it):
        try:
            data, secs = ask_jev(it["state"], key)
            a = data["answers"]
            probs = a["suggestion"].get("probabilities", {})
            return {"id": it["id"], "model": data.get("model"), "secs": secs, "usage": data.get("usage", {}),
                    "suggestion": a["suggestion"]["choice"], "confidence": a["suggestion"].get("confidence"),
                    "p_act": sum(probs.get(k, 0) for k in ACT), "probabilities": probs,
                    "for_me": a["for_me"].get("noul"), "urgency": a["urgency"]["choice"]}
        except Exception as e:
            return {"id": it["id"], "error": str(e)}

    auth_failed = False
    with open(path, "a") as f, ThreadPoolExecutor(workers) as pool:
        for n, r in enumerate(pool.map(one, todo), 1):
            f.write(json.dumps(r) + "\n")
            f.flush()
            if "HTTP 401" in r.get("error", "") or "HTTP 403" in r.get("error", ""):
                auth_failed = True
            if n % 25 == 0 or "error" in r:
                print(n, r.get("error", ""))
    if auth_failed:
        sys.exit("TypeSafe refused the key (401/403). Check it at console.typesafe.ai/keys; failed items will be asked again next run.")
    report(out)


def metrics(pairs):
    tp = sum(p == "act" and y == "act" for p, y in pairs)
    fp = sum(p == "act" and y == "ignore" for p, y in pairs)
    fn = sum(p == "ignore" and y == "act" for p, y in pairs)
    tn = sum(p == "ignore" and y == "ignore" for p, y in pairs)
    n = len(pairs) or 1
    prec = tp / (tp + fp) if tp + fp else 0
    rec = tp / (tp + fn) if tp + fn else 0
    f1 = 2 * prec * rec / (prec + rec) if prec + rec else 0
    return {"n": len(pairs), "accuracy": (tp + tn) / n, "precision_act": prec, "recall_act": rec, "f1_act": f1,
            "tp": tp, "fp": fp, "fn": fn, "tn": tn}


def fmt(m):
    return (f"n={m['n']:>4}  acc {m['accuracy']:.1%}  act: precision {m['precision_act']:.1%} recall {m['recall_act']:.1%} "
            f"F1 {m['f1_act']:.2f}  (tp {m['tp']} fp {m['fp']} fn {m['fn']} tn {m['tn']})")


def report(out):
    items = {json.loads(l)["id"]: json.loads(l) for l in open(os.path.join(out, "dataset.jsonl"))}
    jev = {}
    p = os.path.join(out, "jev.jsonl")
    if os.path.exists(p):
        for l in open(p):
            r = json.loads(l)
            if "error" not in r:
                jev[r["id"]] = r
    both = [i for i in items if i in jev]
    print(f"\nItems with ground truth: {len(items)}; answered by Jev: {len(both)}")
    print("Current triage (stored suggestions; models:", sorted({items[i]['current']['model'] for i in items}), ")")
    print("  all items      ", fmt(metrics([(items[i]["current"]["pred"], items[i]["label"]) for i in items])))
    if not both:
        return
    print("  same items     ", fmt(metrics([(items[i]["current"]["pred"], items[i]["label"]) for i in both])))
    print(f"Jev ({sorted({jev[i]['model'] for i in both})})")
    print("  suggestion map ", fmt(metrics([("act" if jev[i]["suggestion"] in ACT else "ignore", items[i]["label"]) for i in both])))
    best = None
    for th in [x / 20 for x in range(2, 19)]:
        m = metrics([("act" if jev[i]["p_act"] >= th else "ignore", items[i]["label"]) for i in both])
        if best is None or m["f1_act"] > best[1]["f1_act"]:
            best = (th, m)
    print(f"  best P(act)≥{best[0]:.2f} (tuned on this same set: optimistic)", fmt(best[1]))
    # Confidence gating: how good is Jev when it is sure?
    sure = [i for i in both if (jev[i]["confidence"] or 0) >= 0.8]
    if sure:
        print(f"  confidence≥0.8 ({len(sure)/len(both):.0%} of items)", fmt(metrics([("act" if jev[i]["suggestion"] in ACT else "ignore", items[i]["label"]) for i in sure])))
    agree = sum(jev[i]["suggestion"] == items[i]["current"]["suggestion"] for i in both) / len(both)
    print(f"  same 5-way suggestion as current: {agree:.1%}")
    lat = sorted(jev[i]["secs"] for i in both)
    toks = [jev[i]["usage"].get("input_tokens", 0) for i in both]
    print(f"  latency per item: median {statistics.median(lat):.2f}s, p95 {lat[int(len(lat)*0.95)-1]:.2f}s")
    print(f"  input tokens: mean {statistics.mean(toks):.0f}; cost this run ${sum(toks)/1e6*PRICE_PER_MTOK:.4f}; "
          f"per 1,000 items ${statistics.mean(toks)*1000/1e6*PRICE_PER_MTOK:.3f}")
    by = {}
    for i in both:
        by.setdefault(items[i]["source"], []).append(i)
    for src, ids in sorted(by.items()):
        print(f"  {src:<9} current", fmt(metrics([(items[i]["current"]["pred"], items[i]["label"]) for i in ids])))
        print(f"  {src:<9} jev    ", fmt(metrics([("act" if jev[i]["suggestion"] in ACT else "ignore", items[i]["label"]) for i in ids])))




def run_v2(out, workers):
    """Second variant: atomic Nouls with the user's identity, combined in code."""
    key = typesafe_key()
    if not key:
        sys.exit("No TypeSafe key.")
    items = {json.loads(l)["id"]: json.loads(l) for l in open(os.path.join(out, "dataset.jsonl"))}
    path = os.path.join(out, "jev_v2.jsonl")
    done = {}
    if os.path.exists(path):
        for l in open(path):
            r = json.loads(l)
            if "error" not in r:
                done[r["id"]] = r
    todo = [i for i in items.values() if i["id"] not in done]

    def one(it):
        try:
            return ask_v2(it, key)
        except Exception as e:
            return {"id": it["id"], "error": str(e)}

    with open(path, "a") as f, ThreadPoolExecutor(workers) as pool:
        for r in pool.map(one, todo):
            f.write(json.dumps(r) + "\n")
            if "error" in r:
                print(r["error"])
    res = {}
    for l in open(path):
        r = json.loads(l)
        if "error" not in r:
            res[r["id"]] = r
    both = [i for i in items if i in res]
    print(f"\nJev v2 (atomic, with your identity): {len(both)} items")
    print("  current       ", fmt(metrics([(items[i]["current"]["pred"], items[i]["label"]) for i in both])))
    for th in (0.3, 0.4, 0.5, 0.6):
        print(f"  v2 P(act)≥{th:.1f} ", fmt(metrics([("act" if res[i]["p_act"] >= th else "ignore", items[i]["label"]) for i in both])))
    # Held-out threshold: pick on even items, score on odd (less optimistic).
    ids = sorted(both)
    train, test = ids[::2], ids[1::2]
    best = max((x / 20 for x in range(1, 19)), key=lambda th: metrics([("act" if res[i]["p_act"] >= th else "ignore", items[i]["label"]) for i in train])["f1_act"])
    print(f"  v2 held-out (threshold {best:.2f} picked on the other half)", fmt(metrics([("act" if res[i]["p_act"] >= best else "ignore", items[i]["label"]) for i in test])))
    print("  current, same half     ", fmt(metrics([(items[i]["current"]["pred"], items[i]["label"]) for i in test])))
    lat = sorted(res[i]["secs"] for i in both)
    toks = [res[i]["usage"].get("input_tokens", 0) for i in both]
    print(f"  latency median {statistics.median(lat):.2f}s p95 {lat[int(len(lat)*0.95)-1]:.2f}s; cost ${sum(toks)/1e6*PRICE_PER_MTOK:.4f}")
    by = {}
    for i in both:
        by.setdefault(items[i]["source"], []).append(i)
    for src, s in sorted(by.items()):
        print(f"  {src:<8} current", fmt(metrics([(items[i]["current"]["pred"], items[i]["label"]) for i in s])))
        print(f"  {src:<8} v2@0.5 ", fmt(metrics([("act" if res[i]["p_act"] >= 0.5 else "ignore", items[i]["label"]) for i in s])))

if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("cmd", choices=["build", "run", "report", "run2"])
    ap.add_argument("--out", required=True)
    ap.add_argument("--limit", type=int, default=0)
    ap.add_argument("--workers", type=int, default=8)
    a = ap.parse_args()
    {"build": lambda: build(a.out), "run": lambda: run(a.out, a.limit, a.workers), "report": lambda: report(a.out), "run2": lambda: run_v2(a.out, a.workers)}[a.cmd]()
