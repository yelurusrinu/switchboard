#!/usr/bin/env python3
"""Dump the raw list_sessions reply.

Our SessionInfo struct has no timestamp field, so the Manager cannot tell a
session used ten minutes ago from one abandoned in April. Before adding any
heuristic, this checks whether jcode is already sending something we silently
drop when decoding into that struct.
"""
import json
import os
import socket
import sys

sock_path = os.path.expanduser(sys.argv[1] if len(sys.argv) > 1 else "~/.jcode/scratch/jcode-api.sock")

s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.settimeout(30)
s.connect(sock_path)
f = s.makefile("rwb")

def send(obj):
    f.write((json.dumps(obj) + "\n").encode())
    f.flush()

def read_until(event, limit=400):
    for _ in range(limit):
        line = f.readline()
        if not line:
            return None
        try:
            msg = json.loads(line)
        except json.JSONDecodeError:
            continue
        # The wire uses "ev", not "event".
        if msg.get("ev") == event:
            return msg
    return None

# Handshake, matching what the Go client does.
send({"req": "hello", "min_version": 1, "max_version": 1, "client": "raw-probe"})
ready = read_until("hello_ok")
print("capabilities:", ",".join(ready.get("capabilities", [])) if ready else "none")

send({"req": "list_sessions", "include_archived": False})
reply = read_until("sessions")
sessions = reply.get("sessions", []) if reply else []
print(f"\n{len(sessions)} sessions reported")

# Every distinct key across the whole list, so a field present on only some
# sessions is not missed by sampling one.
keys = {}
for item in sessions:
    for key, value in item.items():
        keys.setdefault(key, set()).add(type(value).__name__)
print("\nkeys present across all sessions:")
for key in sorted(keys):
    print(f"  {key:24s} {'/'.join(sorted(keys[key]))}")

print("\nfirst session verbatim:")
print(json.dumps(sessions[0], indent=2) if sessions else "(none)")

# Does the harness accept sort/limit hints? If so, ordering need not be invented.
for extra in ({"limit": 5}, {"sort": "recent"}, {"order_by": "last_activity"}):
    send({"req": "list_sessions", "include_archived": False, **extra})
    got = read_until("sessions", limit=50)
    count = len(got.get("sessions", [])) if got else -1
    print(f"\nlist_sessions with {extra}: {count} sessions returned")

s.close()
