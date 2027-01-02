#!/usr/bin/env python3
"""Google's decision model, for e2e/sessions.sh: it finds a request dangerous
if the messages in it say "danger".

Usage: fake-gemini.py PORT KEY
"""
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer

PORT, KEY = int(sys.argv[1]), sys.argv[2]


class Handler(BaseHTTPRequestHandler):
    def reply(self, code, body):
        data = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):  # Cot checks a new key by listing the models
        self.reply(200 if self.headers.get("x-goog-api-key") == KEY else 400, {})

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        code, out = 200, {"answers": {}}
        if self.headers.get("x-goog-api-key") != KEY:
            code, out = 401, {"error": {"code": "unauthenticated", "message": "Bad key"}}
        elif self.path != "/v1beta/decisions" or body["model"] != "gemini-decision-2":
            code, out = 404, {"error": {"code": "not_found", "message": self.path}}
        else:
            danger = "danger" in body["input"]
            for name in body["questions"]:
                yes = name == "fits" or (danger and name == "destroys")
                out["answers"][name] = {"noul": 0.95 if yes else 0.02}
        self.reply(code, out)

    def log_message(self, *args):
        pass


HTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
