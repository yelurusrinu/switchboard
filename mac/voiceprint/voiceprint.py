"""
Dispatch voiceprint server (local, 127.0.0.1:2023).

POST /embed  body: a WAV file (16 kHz mono, or anything soundfile reads)
  -> {"embedding": [...]}   a unit-length speaker embedding
GET  /health -> {"ok": true}

Model: 3D-Speaker ERes2Net (sherpa-onnx), on this Mac. Audio is read from
the request and dropped; nothing is written. Dispatch compares embeddings
to tell speakers apart within a recording (Speaker 1, 2, ...).
"""
import io, json, os, sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import numpy as np, soundfile as sf, sherpa_onnx as so

HERE = os.path.dirname(os.path.abspath(__file__))
ex = so.SpeakerEmbeddingExtractor(so.SpeakerEmbeddingExtractorConfig(model=os.path.join(HERE, "emb.onnx"), num_threads=2))

class H(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass
    def reply(self, code, obj):
        b = json.dumps(obj).encode()
        self.send_response(code); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self):
        self.reply(200, {"ok": True}) if self.path == "/health" else self.reply(404, {"error": "not found"})
    def do_POST(self):
        if self.path != "/embed":
            return self.reply(404, {"error": "not found"})
        n = int(self.headers.get("Content-Length", "0"))
        if n <= 0 or n > 20_000_000:
            return self.reply(400, {"error": "send a WAV"})
        try:
            a, sr = sf.read(io.BytesIO(self.rfile.read(n)), dtype="float32")
            if a.ndim > 1:
                a = a.mean(axis=1)
            if len(a) < sr * 1.0:
                return self.reply(422, {"error": "too short"})
            s = ex.create_stream(); s.accept_waveform(sr, a); s.input_finished()
            v = np.array(ex.compute(s)); v = v / (np.linalg.norm(v) or 1)
            self.reply(200, {"embedding": [round(float(x), 5) for x in v]})
        except Exception as e:
            self.reply(400, {"error": str(e)[:200]})

ThreadingHTTPServer(("127.0.0.1", int(os.environ.get("PORT", "2023"))), H).serve_forever()
