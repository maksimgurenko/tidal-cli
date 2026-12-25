"""Small loopback fixture for development. Never contacts TIDAL or reads credentials."""

import base64
import hashlib
import json
import secrets
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import parse_qs, urlencode, urlsplit

CALLBACK = "http://127.0.0.1:8765/callback"
SCOPES = {
    "collection.read",
    "collection.write",
    "entitlements.read",
    "playback",
    "playlists.read",
    "playlists.write",
    "recommendations.read",
    "search.read",
    "search.write",
    "user.read",
}


def track(identifier, title, bpm=None):
    attrs = {
        "title": title,
        "duration": "PT4M",
        "explicit": False,
        "popularity": 0.5,
        "mediaTags": [],
    }
    if bpm is not None:
        attrs["bpm"] = bpm
    return {"type": "tracks", "id": identifier, "attributes": attrs}


TRACKS = {
    t["id"]: t
    for t in [
        track("101", "Run", 138),
        track("102", "Run (Live)", 145),
        track("103", "Drift"),
        track("104", "Outside", 145.1),
    ]
}
PLAYLIST = {
    "type": "playlists",
    "id": "p7",
    "attributes": {
        "name": "Gym",
        "numberOfItems": 4,
        "accessType": "UNLISTED",
        "playlistType": "USER",
        "duration": "PT16M",
    },
}


class Demo(BaseHTTPRequestHandler):
    timeout = 4

    def log_message(self, *args):
        pass

    def send(self, obj, status=200, location=None):
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        if location:
            self.send_header("Location", location)
        self.end_headers()
        self.wfile.write(json.dumps(obj).encode())

    def do_GET(self):
        parts = urlsplit(self.path)
        q = dict(parse_qs(parts.query))
        if parts.path == "/authorize":
            scopes = q.get("scope", [""])[0]
            if (
                q.get("client_id") != ["demo"]
                or q.get("redirect_uri") != [CALLBACK]
                or q.get("code_challenge_method") != ["S256"]
                or "code_challenge" not in q
                or not set(scopes.split()) <= SCOPES
                or "state" not in q
            ):
                return self.send({"error": "invalid_request"}, 400)
            code = secrets.token_urlsafe()
            self.server.codes[code] = (q["code_challenge"][0], scopes)
            redirect = (
                CALLBACK + "?" + urlencode({"code": code, "state": q["state"][0]})
            )
            return self.send({}, 302, redirect)

        bearer = self.headers.get("Authorization", "")
        if bearer != "Bearer demo":
            return self.send({"error": "demo token required"}, 401)
        if parts.path == "/v2/users/me":
            return self.send(
                {
                    "data": {
                        "type": "users",
                        "id": "demo",
                        "attributes": {"country": "MX", "username": "Demo"},
                    }
                }
            )
        if parts.path == "/v2/playlists":
            return self.send({"data": [PLAYLIST]})
        if parts.path == "/v2/playlists/p7/relationships/items":
            second = q.get("page[cursor]") == ["two"]
            rows = (
                [("101", "e73"), ("103", "e74")]
                if second
                else [("101", "e71"), ("102", "e72")]
            )
            items = [
                {"type": "tracks", "id": t, "meta": {"itemId": e}} for t, e in rows
            ]
            links = (
                {}
                if second
                else {
                    "next": f"http://127.0.0.1:{self.server.server_port}"
                    + parts.path
                    + "?page%5Bcursor%5D=two"
                }
            )
            return self.send(
                {
                    "data": items,
                    "included": [TRACKS[t] for t, e in reversed(rows)],
                    "links": links,
                }
            )
        if parts.path == "/v2/userCollectionTracks/me/relationships/items":
            return self.send(
                {
                    "data": [{"type": "tracks", "id": t} for t in TRACKS],
                    "included": list(TRACKS.values()),
                }
            )
        if parts.path == "/v2/userDailyMixes/me/relationships/items":
            return self.send({"data": []})
        return self.send({"error": "outside fixture"}, 404)

    def do_POST(self):
        if self.path != "/token":
            return self.send({"error": "read only"}, 405)
        length = int(self.headers.get("Content-Length", "0"))
        if not 0 < length <= 4096:
            return self.send({}, 400)
        params = parse_qs(self.rfile.read(length).decode())
        if params.get("grant_type") == ["authorization_code"]:
            row = self.server.codes.pop(params.get("code", [""])[0], None)
            verifier = params.get("code_verifier", [""])[0].encode()
            challenge = (
                base64.urlsafe_b64encode(hashlib.sha256(verifier).digest())
                .decode()
                .rstrip("=")
            )
            if (
                not row
                or row[0] != challenge
                or params.get("client_id") != ["demo"]
                or params.get("redirect_uri") != [CALLBACK]
            ):
                return self.send({"error": "invalid_grant"}, 400)
            scopes = row[1]
        elif params.get("grant_type") == ["refresh_token"]:
            if params.get("client_id") != ["demo"]:
                return self.send({"error": "invalid_request"}, 400)
            scopes = self.server.refreshes.pop(
                params.get("refresh_token", [""])[0], None
            )
            if not scopes:
                return self.send({"error": "invalid_grant"}, 400)
        else:
            return self.send({"error": "unsupported_grant_type"}, 400)
        refresh = secrets.token_urlsafe()
        self.server.refreshes[refresh] = scopes
        self.send(
            {
                "token_type": "Bearer",
                "access_token": "demo",
                "expires_in": 300,
                "scope": scopes,
                "refresh_token": refresh,
            }
        )


def server(port=8766):
    instance = HTTPServer(("127.0.0.1", port), Demo)
    instance.codes, instance.refreshes = {}, {}
    return instance


if __name__ == "__main__":
    with server() as fixture:
        print(
            "Synthetic data only. http://127.0.0.1:8766/v2 · Authorization: Bearer demo",
            flush=True,
        )
        fixture.serve_forever()
