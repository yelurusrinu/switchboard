#!/usr/bin/env python3
"""Ask the live bridge whether it accepts images with a message.

The Manager cannot invent a capability jcode does not have. Before building any
paste handling, this establishes what send_message actually accepts, by trying the
shapes a protocol would plausibly use and reading the replies.

Nothing is sent to a real session: a scratch session is created for the probe and
archived afterwards.
"""
import json
import os
import socket
import sys
import time

sock_path = os.path.expanduser("~/.jcode/scratch/jcode-api.sock")

s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.settimeout(30)
s.connect(sock_path)
f = s.makefile("rwb")


def send(obj):
    f.write((json.dumps(obj) + "\n").encode())
    f.flush()


def read_until(events, limit=200, timeout=15):
    """Read frames until one of `events` arrives, collecting anything notable."""
    deadline = time.time() + timeout
    seen = []
    for _ in range(limit):
        if time.time() > deadline:
            return None, seen
        try:
            line = f.readline()
        except (socket.timeout, OSError):
            # A timed-out socket file object cannot be read again, so the socket
            # timeout is set generously and the deadline above does the pacing.
            return None, seen
        if not line:
            return None, seen
        try:
            msg = json.loads(line)
        except json.JSONDecodeError:
            continue
        ev = msg.get("ev")
        if ev in ("error", "ok", "attached", "session_created"):
            seen.append(msg)
        if ev in events:
            return msg, seen
    return None, seen


send({"req": "hello", "min_version": 1, "max_version": 1, "client": "image-probe"})
hello, _ = read_until({"hello_ok"})
caps = hello.get("capabilities", []) if hello else []
print("capabilities:", ",".join(caps))
print("any capability mentioning images:", [c for c in caps if "image" in c or "attach" in c or "media" in c] or "none")

# A scratch session to probe against.
send({"req": "create_session", "working_dir": "/tmp"})
attached, _ = read_until({"attached"})
# The attach reply nests the session object; the id is not top-level.
session_id = ((attached or {}).get("session") or {}).get("session_id")
print("probe session:", session_id)
if not session_id:
    sys.exit("could not create a probe session")

# A 1x1 transparent PNG.
PNG_1PX = (
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
)

shapes = [
    (
        "content array with an image part",
        {
            "req": "send_message",
            "session_id": session_id,
            "no_reply": True,
            "content": [
                {"type": "text", "text": "probe"},
                {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": PNG_1PX}},
            ],
        },
    ),
    (
        "images alongside a string content",
        {
            "req": "send_message",
            "session_id": session_id,
            "no_reply": True,
            "content": "probe",
            "images": [{"media_type": "image/png", "data": PNG_1PX}],
        },
    ),
    (
        "attachments alongside a string content",
        {
            "req": "send_message",
            "session_id": session_id,
            "no_reply": True,
            "content": "probe",
            "attachments": [{"mime_type": "image/png", "data": PNG_1PX}],
        },
    ),
]

for label, request in shapes:
    print(f"\n--- {label}")
    send(request)
    # send_message is a notify: an accepted request produces no reply, a rejected
    # one produces an error frame. So wait briefly for an error and treat silence
    # as acceptance, which is then checked against history below.
    reply, seen = read_until({"error"}, limit=40, timeout=4)
    if reply:
        err = reply.get("error", {})
        print("   rejected:", err.get("code"), "-", str(err.get("message"))[:160])
    else:
        print("   no error frame (request was not rejected outright)")

# Does the transcript show anything? A silently ignored field is worse than a
# rejection, so history is the real answer.
send({"req": "get_history", "session_id": session_id})
history, _ = read_until({"history"}, timeout=10)
messages = (history or {}).get("messages", [])
print(f"\nhistory holds {len(messages)} messages")
for message in messages[:6]:
    content = message.get("content")
    kind = type(content).__name__
    preview = content if isinstance(content, str) else json.dumps(content)[:120]
    print(f"  role={message.get('role')} content_type={kind} :: {str(preview)[:120]}")

send({"req": "archive_session", "session_id": session_id})
read_until({"ok"}, timeout=5)
print("\nprobe session archived")
s.close()
