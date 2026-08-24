#!/usr/bin/env python3

import argparse
import json
import time
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def iso(offset_seconds: int) -> str:
    return (datetime.now(timezone.utc) + timedelta(seconds=offset_seconds)).strftime("%Y-%m-%dT%H:%M:%SZ")


MODELS_PAYLOAD = {
    "models": {
        "claude-sonnet-4-5": {
            "quotaInfo": {"remainingFraction": 0.66, "resetTime": iso(2 * 24 * 3600)},
        },
        "claude-opus-4-5": {
            "quotaInfo": {"remainingFraction": 0.41, "resetTime": iso(2 * 24 * 3600)},
        },
        "gemini-3-pro": {
            "quotaInfo": {"remainingFraction": 0.83, "resetTime": iso(5 * 3600)},
        },
        "gemini-3-flash": {
            "quotaInfo": {"remainingFraction": 0.92, "resetTime": iso(5 * 3600)},
        },
        "grok-code-fast-1": {
            "quotaInfo": {"remainingFraction": 0.55, "resetTime": iso(18000)},
        },
    }
}

SUMMARY_PAYLOAD = {
    "description": "demo quota summary",
    "groups": [
        {
            "displayName": "Gemini Models",
            "description": "Gemini quota",
            "buckets": [
                {
                    "bucketId": "gemini-5h",
                    "displayName": "5 hour usage limit",
                    "description": "5h window",
                    "window": "5h",
                    "remainingFraction": 0.72,
                    "remainingAmount": 720,
                    "resetTime": iso(5 * 3600),
                    "disabled": False,
                },
                {
                    "bucketId": "gemini-weekly",
                    "displayName": "Weekly usage limit",
                    "description": "weekly window",
                    "window": "week",
                    "remainingFraction": 0.58,
                    "remainingAmount": 580,
                    "resetTime": iso(4 * 24 * 3600),
                    "disabled": False,
                },
            ],
        },
        {
            "displayName": "Claude Models",
            "description": "Claude quota",
            "buckets": [
                {
                    "bucketId": "claude-weekly",
                    "displayName": "Weekly usage limit",
                    "description": "weekly window",
                    "window": "week",
                    "remainingFraction": 0.34,
                    "remainingAmount": 340,
                    "resetTime": iso(2 * 24 * 3600),
                    "disabled": False,
                },
            ],
        },
    ],
}


class Handler(BaseHTTPRequestHandler):
    delay_ms = 0

    def do_POST(self):
        length = int(self.headers.get("Content-Length", 0))
        if length:
            self.rfile.read(length)

        if self.delay_ms:
            time.sleep(self.delay_ms / 1000.0)

        if self.path.endswith("fetchAvailableModels"):
            payload = MODELS_PAYLOAD
        elif self.path.endswith("retrieveUserQuotaSummary"):
            payload = SUMMARY_PAYLOAD
        else:
            self.send_response(404)
            self.end_headers()
            self.wfile.write(b'{"error":"not found"}')
            return

        body = json.dumps(payload).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, fmt, *args):
        print("%s %s" % (self.address_string(), fmt % args), flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=18090)
    parser.add_argument("--delay-ms", type=int, default=0)
    args = parser.parse_args()

    Handler.delay_ms = args.delay_ms
    server = ThreadingHTTPServer((args.host, args.port), Handler)
    print("mock quota server on http://%s:%d" % (args.host, args.port), flush=True)
    server.serve_forever()


if __name__ == "__main__":
    main()
