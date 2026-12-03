#!/usr/bin/env python3
"""
Offline check of bench.py's run/report paths: a local fake of the TypeSafe
API (same request/response shape as docs.typesafe.ai) answers instead of
the real service. No key, no network, no cost.
"""
import json, os, subprocess, sys, tempfile, threading
from http.server import BaseHTTPRequestHandler, HTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
seen = {"auth": [], "bodies": 0, "rate_limited": 0}


class Fake(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def do_POST(self):
        seen["auth"].append(self.headers.get("Authorization"))
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        assert body["model"] and body["state"] and set(body["questions"]) == {"suggestion", "for_me", "urgency"}, body.keys()
        assert body["questions"]["suggestion"]["type"] == "choice" and body["questions"]["for_me"]["type"] == "noul"
        seen["bodies"] += 1
        # One 429 to exercise the retry path.
        if seen["bodies"] == 3 and not seen["rate_limited"]:
            seen["rate_limited"] = 1
            self.send_response(429)
            self.send_header("retry-after", "0")
            self.end_headers()
            return
        replyish = "?" in body["state"][-400:]
        probs = {"done": 0.1, "reply": 0.7, "handover": 0.1, "task": 0.05, "wait": 0.05} if replyish else {"done": 0.8, "reply": 0.05, "handover": 0.05, "task": 0.05, "wait": 0.05}
        choice = max(probs, key=probs.get)
        out = {"model": "jev-1.13.0", "answers": {
            "suggestion": {"type": "choice", "choice": choice, "confidence": 0.7, "probabilities": probs},
            "for_me": {"type": "noul", "noul": 0.6},
            "urgency": {"type": "choice", "choice": "normal", "confidence": 0.5, "probabilities": {"high": 0.2, "normal": 0.6, "low": 0.2}},
        }, "usage": {"input_tokens": 600, "output_tokens": 50}}
        data = json.dumps(out).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


srv = HTTPServer(("127.0.0.1", 0), Fake)
threading.Thread(target=srv.serve_forever, daemon=True).start()
url = f"http://127.0.0.1:{srv.server_port}/v1/systemone"
out = tempfile.mkdtemp(prefix="jevbench-")
env = dict(os.environ, TYPESAFE_API_KEY="test-key", JEV_API=url)
bench = os.path.join(HERE, "bench.py")
subprocess.run([sys.executable, bench, "build", "--out", out], check=True, env=env)
r = subprocess.run([sys.executable, bench, "run", "--out", out, "--limit", "20", "--workers", "4"], env=env, capture_output=True, text=True)
print(r.stdout[-2500:], r.stderr[-1500:])
assert r.returncode == 0, "run failed"
rows = [json.loads(l) for l in open(os.path.join(out, "jev.jsonl"))]
assert len(rows) == 20 and not any("error" in x for x in rows), [x.get("error") for x in rows if "error" in x]
assert all(a == "Bearer test-key" for a in seen["auth"]), "auth header"
assert seen["rate_limited"] == 1, "429 path not exercised"
assert "Jev (['jev-1.13.0'])" in r.stdout and "latency per item" in r.stdout and "per 1,000 items" in r.stdout
# The sample keeps the mix: both labels and more than one source.
ds = {json.loads(l)["id"]: json.loads(l) for l in open(os.path.join(out, "dataset.jsonl"))}
labels = {ds[x["id"]]["label"] for x in rows}
sources = {ds[x["id"]]["source"] for x in rows}
assert labels == {"act", "ignore"} and len(sources) >= 3, (labels, sources)
# Resume: a second run asks nothing new.
before = seen["bodies"]
subprocess.run([sys.executable, bench, "run", "--out", out, "--limit", "20"], env=env, check=True, capture_output=True)
assert seen["bodies"] == before, "resume re-asked items"
# A failed ask (bad key) is asked again on the next run, not treated as done.
with open(os.path.join(out, "jev.jsonl"), "a") as f:
    f.write(json.dumps({"id": rows[0]["id"], "error": "HTTP 401: bad key"}) + "\n")
ds_ids = [json.loads(l)["id"] for l in open(os.path.join(out, "dataset.jsonl"))]
extra = next(i for i in ds_ids if i not in {x["id"] for x in rows})
with open(os.path.join(out, "jev.jsonl"), "a") as f:
    f.write(json.dumps({"id": extra, "error": "HTTP 401: bad key"}) + "\n")
before = seen["bodies"]
subprocess.run([sys.executable, bench, "run", "--out", out], env=env, check=True, capture_output=True)
assert seen["bodies"] > before, "an item that failed earlier was not asked again"
print("OK: 20 items, 1 retried 429, auth header, report printed, resume asks nothing")
EOF_MARK = None
