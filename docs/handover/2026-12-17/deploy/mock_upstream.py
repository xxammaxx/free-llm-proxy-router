#!/usr/bin/env python3
"""Controlled mock upstream for fallback tests.

Port 9001 always answers 429 with Retry-After.
Port 9002 answers 200 with a valid OpenAI chat completion.
Used only by flr-fallback-test.sh; never exposed outside 127.0.0.1.
"""
import json
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        sys.stderr.write("mock[%d] %s\n" % (self.server.server_port, fmt % args))

    def _send(self, code, payload, headers=None):
        body = json.dumps(payload).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        for k, v in (headers or {}).items():
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path.endswith("/models"):
            model = "mock-coder-a" if self.server.server_port == 9001 else "mock-coder-b"
            self._send(200, {"object": "list", "data": [{"id": model, "object": "model"}]})
        else:
            self._send(404, {"error": {"message": "not found"}})

    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        self.rfile.read(length)
        if self.server.server_port == 9001:
            self._send(429, {"error": {"message": "rate limited", "type": "rate_limit"}},
                       {"Retry-After": "60",
                        "x-ratelimit-reset-requests": "1m0s"})
        else:
            self._send(200, {
                "id": "chatcmpl-mock",
                "object": "chat.completion",
                "created": 1763000000,
                "model": "mock-coder-b",
                "choices": [{
                    "index": 0,
                    "message": {"role": "assistant", "content": "pong from mock-b"},
                    "finish_reason": "stop",
                }],
                "usage": {"prompt_tokens": 3, "completion_tokens": 4, "total_tokens": 7},
            })


def serve(port):
    srv = ThreadingHTTPServer(("127.0.0.1", port), Handler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv


if __name__ == "__main__":
    a = serve(9001)
    b = serve(9002)
    print("mock upstreams listening on 9001 (429) and 9002 (200)", flush=True)
    threading.Event().wait()
