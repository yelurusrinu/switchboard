#!/usr/bin/env python3
"""
Local stand-in for RippleHire's candidate-portal + admin-portal APIs (the
hosts behind RIPPLEHIRE_BASE_URL / RIPPLEHIRE_CP_BASE_URL / RIPPLEHIRE_TOKEN_URL).

Every request the app would normally send to real RippleHire is sent here
instead and logged verbatim (method, path, body). From here:

  - GET requests (and the OAuth token POST, which only authenticates - it
    writes nothing to a candidate record) are PROXIED to the real
    RippleHire host, with the app's own real headers forwarded verbatim
    (access_token / Authorization / OnBehalf come from .env.local via the
    app's config - the sink does not need its own copy of any secret).
    Reads therefore return REAL candidate data.
  - Every other write (POST/PUT/PATCH that is not the oauth/token path -
    approve, custom fields, collab tab, move-applicant) is answered with a
    canned success response and NEVER reaches RippleHire, exactly as
    before.

This is what makes "end-to-end local testing against prod inputs" safe:
reads - both AWS (DynamoDB, S3, collection-app; see run_local_prod.sh) and
now RippleHire's own API - are real, while every WRITE to RippleHire is
still intercepted, because that's the one system this codebase does not
own and must never touch outside of a real production deploy.

Usage
-----
    python3 scripts/local-dev/rh_sink.py [--port 9299] [--log PATH]

Then point the app at it (see scripts/local-dev/run_local_prod.sh, which does
this automatically):

    RIPPLEHIRE_BASE_URL=http://localhost:9299
    RIPPLEHIRE_CP_BASE_URL=http://localhost:9299
    RIPPLEHIRE_TOKEN_URL=http://localhost:9299/portal/oauth/token

Every intercepted call is appended to the log file as a `=== METHOD /path ===`
header followed by the pretty-printed (or raw) body - grep it for the RHID
you're testing to see exactly what the app sent (GETs: forwarded; writes:
captured only, never sent).

Known limitation (writes only): every write response is a generic 200
success. If the code path you're exercising branches on the RESPONSE body
of a real RH write (rather than just firing-and-forgetting), that branch
will not be exercised faithfully - the sink can't know what real RH would
have returned for a write it never sent. Also watch for the RH API client's
known "custom-fields PUT succeeded but didn't persist" retry logic (see
RHApiClient) - the sink always reports write success immediately, so that
retry path is never realistically triggered here. GETs do not have this
limitation since they now hit the real API.
"""
import argparse
import json
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, HTTPServer

DEFAULT_PORT = 9299
DEFAULT_LOG = "/tmp/rh-sink.log"

# Real RippleHire prod hosts GET requests are proxied to, keyed by path prefix
# - mirrors RHConfig's adminPortalWebClient (ripplehire.api.base-url) vs.
# candidatePortalWebClient (ripplehire.api.candidate-portal-base-url) split.
ADMIN_PORTAL_HOST = "https://hdfcbank.ripplehire.com"
CANDIDATE_PORTAL_HOST = "https://hdfcbank-cp.ripplehire.com"

# Headers the app sends that must be forwarded as-is to real RH (its own
# real credentials, already configured via .env.local) - anything else
# (Host, Content-Length, etc.) must NOT be forwarded unchanged to a
# different host.
FORWARD_REQUEST_HEADERS = {
    "access_token", "authorization", "onbehalf", "content-type", "accept",
}


def _real_host_for_path(path: str) -> str:
    # /portal-api/... and /portal/oauth/token -> candidate portal.
    # /apis/... and /ripplehire/apis/... -> admin portal.
    if path.startswith("/portal"):
        return CANDIDATE_PORTAL_HOST
    return ADMIN_PORTAL_HOST


def build_handler(log_path: str):
    class Handler(BaseHTTPRequestHandler):
        def _proxy_get_or_token(self, method: str, raw: str):
            """Forward a GET (or the oauth/token POST) to the real RH host, headers as sent."""
            target = _real_host_for_path(self.path) + self.path
            headers = {
                k: v for k, v in self.headers.items()
                if k.lower() in FORWARD_REQUEST_HEADERS
            }
            data = raw.encode() if raw else None
            req = urllib.request.Request(target, data=data, headers=headers, method=method)
            try:
                with urllib.request.urlopen(req, timeout=30) as resp:
                    body = resp.read()
                    status = resp.status
                    content_type = resp.headers.get("Content-Type", "application/json")
            except urllib.error.HTTPError as e:
                body = e.read()
                status = e.code
                content_type = e.headers.get("Content-Type", "application/json") if e.headers else "application/json"
            except Exception as e:
                body = json.dumps({"error": f"rh_sink proxy failed: {e}"}).encode()
                status = 502
                content_type = "application/json"

            with open(log_path, "a") as f:
                f.write(f"    -> PROXIED to {target} -> HTTP {status}\n")

            self.send_response(status)
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def _handle(self):
            n = int(self.headers.get("Content-Length") or 0)
            raw = self.rfile.read(n).decode("utf-8", "replace") if n else ""
            with open(log_path, "a") as f:
                f.write(f"\n=== {self.command} {self.path} ===\n")
                try:
                    f.write(json.dumps(json.loads(raw), indent=2) + "\n")
                except Exception:
                    f.write(raw + "\n")

            # Real reads: every GET, plus the OAuth token POST (pure
            # authentication, no candidate-record write).
            if self.command == "GET" or "oauth/token" in self.path:
                self._proxy_get_or_token(self.command, raw)
                return

            # Generic success shape that satisfies every RH write endpoint this
            # codebase calls (updateRequestStatus, toolIntegStatus,
            # updateByRhid custom fields, moveApplicant). Callers that read
            # specific response fields will get nulls/defaults - that's
            # expected; the sink only fakes writes, it never fabricates a
            # candidate record.
            body = json.dumps({"status": "success", "message": "captured by local rh_sink"})

            b = body.encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(b)))
            self.end_headers()
            self.wfile.write(b)

        do_POST = do_PUT = do_GET = do_PATCH = _handle

        def log_message(self, *_args):
            pass  # keep stdout quiet; everything of interest goes to the log file

    return Handler


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--port", type=int, default=DEFAULT_PORT, help=f"Port to listen on (default {DEFAULT_PORT})")
    parser.add_argument("--log", default=DEFAULT_LOG, help=f"Log file path (default {DEFAULT_LOG})")
    parser.add_argument("--append", action="store_true",
                         help="Append to an existing log instead of truncating it on startup")
    args = parser.parse_args()

    if not args.append:
        open(args.log, "w").close()

    print(f"rh_sink listening on 127.0.0.1:{args.port}, logging to {args.log}", flush=True)
    print("GET requests (and oauth/token) are proxied to real RippleHire. "
          "Every other write (POST/PUT/PATCH) is faked with a generic 200 success.", flush=True)
    HTTPServer(("127.0.0.1", args.port), build_handler(args.log)).serve_forever()


if __name__ == "__main__":
    main()
