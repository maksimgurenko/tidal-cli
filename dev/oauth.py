"""Test account sign-in. Requests all ten app permissions by default. No dependencies on the Go CLI."""

import argparse
import base64
import fcntl
import hashlib
import json
import os
import secrets
import sys
import time
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlencode, urlsplit

import requests
import secretstorage

HOST, PORT = "127.0.0.1", 8765
LOCAL = f"http://{HOST}:{PORT}"
REDIRECT = LOCAL + "/callback"
AUTH = "https://login.tidal.com/authorize"
TOKEN = "https://auth.tidal.com/v1/oauth2/token"
API = "https://openapi.tidal.com/v2"
READS = {
    "playlists.read": "/playlists?filter%5Bowners.id%5D=me",
    "collection.read": "/userCollectionTracks/me/relationships/items",
    "recommendations.read": "/userDailyMixes/me/relationships/items",
}
SCOPES = {
    *READS,
    "user.read",
    "collection.write",
    "entitlements.read",
    "playback",
    "playlists.write",
    "search.read",
    "search.write",
}


class Failure(Exception):
    pass


def client_id():
    value = os.getenv("TIDAL_CLIENT_ID")
    if not value:
        # The earlier app setup saved this public identifier in the project.
        with (Path(__file__).resolve().parents[1] / ".env").open() as src:
            value = next(
                (
                    s.partition("=")[2].strip()
                    for s in src
                    if s.startswith("TIDAL_CLIENT_ID=")
                ),
                None,
            )
    if not value or not value.isascii() or not value.isalnum():
        raise Failure("Set TIDAL_CLIENT_ID to your development app ID.")
    return value


def vault():
    # Use the default local keyring and refuse to unlock it.
    bus = secretstorage.dbus_init()
    collection = secretstorage.Collection(bus)
    if collection.is_locked():
        raise Failure("Unlock the default Linux keyring and retry.")
    return collection


def request(url, *, token=None, form=None):
    headers = {"Accept": "application/json" if form else "application/vnd.api+json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    response = requests.request(
        "POST" if form else "GET",
        url,
        headers=headers,
        data=form,
        allow_redirects=False,
        timeout=15,
    )
    if response.status_code != 200:
        raise Failure(f"{urlsplit(url).path} returned HTTP {response.status_code}")
    return response.json()


def check_identity(result, required, expected=None):
    access = result["access_token"]
    scopes = set(result["scope"].split())
    if scopes != required or scopes - SCOPES:
        raise Failure("Unexpected grants. Check the requested scopes in the dashboard.")
    me = request(API + "/users/me", token=access)["data"]
    if me["type"] != "users" or not me["id"] or (expected and me["id"] != expected):
        raise Failure("Could not confirm the expected account.")
    return me["id"]


def probe(access, scopes):
    print("users/me OK. No personal data printed.", flush=True)
    failed = False
    for scope, path in READS.items():
        if scope not in scopes:
            continue
        try:
            payload = request(API + path, token=access)
            if not isinstance(payload.get("data"), list):
                raise Failure("unexpected response shape")
            print(scope, "OK", flush=True)
        except (Failure, requests.RequestException, ValueError) as exc:
            print(
                scope,
                str(exc) if isinstance(exc, Failure) else "read failed",
                flush=True,
            )
            failed = True
    return not failed


def callback(client, scopes, ttl=900):
    verifier = secrets.token_urlsafe(48)
    challenge = (
        base64.urlsafe_b64encode(hashlib.sha256(verifier.encode()).digest())
        .decode()
        .strip("=")
    )
    state = secrets.token_urlsafe(32)
    start = "/start/" + secrets.token_urlsafe(16)
    url = (
        AUTH
        + "?"
        + urlencode(
            {
                "response_type": "code",
                "client_id": client,
                "redirect_uri": REDIRECT,
                "state": state,
                "code_challenge": challenge,
                "code_challenge_method": "S256",
                "scope": " ".join(sorted(scopes)),
            }
        )
    )
    outcome = {}

    class Handler(BaseHTTPRequestHandler):
        timeout = 4

        def log_message(self, *args):
            pass  # Never log the callback URL.

        def reply(self, status, text, location=None):
            self.send_response(status)
            self.send_header("Content-Type", "text/plain; charset=utf-8")
            self.send_header("Cache-Control", "no-store")
            self.send_header("Referrer-Policy", "no-referrer")
            if location:
                self.send_header("Location", location)
            self.end_headers()
            self.wfile.write(text.encode())

        def do_GET(self):
            if self.headers.get("Host") != f"{HOST}:{PORT}":
                return self.reply(400, "Bad host.")
            if self.path == start:
                return self.reply(302, "Opening TIDAL.", url)
            parsed = urlsplit(self.path)
            if parsed.path != "/callback":
                return self.reply(404, "Unknown route.")
            params = parse_qs(parsed.query, keep_blank_values=True)
            if params.get("state") != [state]:
                return self.reply(400, "Wrong or expired login session.")
            codes = params.get("code", [])
            if "error" in params or len(codes) != 1 or not codes[0]:
                outcome["error"] = True
                return self.reply(
                    400, "Authorization cancelled or denied. Close this tab."
                )
            outcome["code"] = codes[0]
            self.reply(
                200,
                "Callback received. Close this tab and check the local OAuth result.",
            )

    with HTTPServer((HOST, PORT), Handler) as server:
        server.timeout = 1
        deadline = time.monotonic() + ttl
        print("Sign in here:", LOCAL + start, flush=True)
        while not outcome and time.monotonic() < deadline:
            server.handle_request()
    if "code" not in outcome:
        raise Failure("Authorization cancelled, denied or timed out.")
    return request(
        TOKEN,
        form={
            "grant_type": "authorization_code",
            "client_id": client,
            "code": outcome["code"],
            "redirect_uri": REDIRECT,
            "code_verifier": verifier,
        },
    )


def run(command, client, store, scopes):
    attrs = {"application": "tidal-cli-dev-oauth", "client": client}
    items = list(store.search_items(attrs))
    if len(items) > 1:
        raise Failure("Multiple dev grants found. Check the Linux keyring.")
    if command == "logout":
        if items:
            items[0].delete()
        print("Local development grant cleared.")
        return
    saved = json.loads(items[0].get_secret()) if items else None
    existing = set(saved["scopes"].split()) if saved else set()
    if command == "status":
        if saved:
            print("Stored permissions:", " ".join(sorted(existing & SCOPES)))
        else:
            print("Signed out.")
        return
    if command == "login":
        if existing - scopes:
            raise Failure(
                "Login would drop permissions. Log out first to reduce access."
            )
        result = callback(client, scopes)
        account = check_identity(result, scopes, saved["account"] if saved else None)
        if not result.get("refresh_token"):
            raise Failure("No renewable grant received.")
        payload = json.dumps(
            {
                "account": account,
                "refresh": result["refresh_token"],
                "scopes": result["scope"],
            }
        ).encode()
        label = "TIDAL CLI development"
        if items:
            items[0].set_label(label)
            items[0].set_secret(payload)
        else:
            store.create_item(label, attrs, payload)
        print("Development grant saved in Secret Service.", flush=True)
    else:
        if not saved:
            raise Failure("Sign in first.")
        result = request(
            TOKEN,
            form={
                "grant_type": "refresh_token",
                "client_id": client,
                "refresh_token": saved["refresh"],
            },
        )
        if result.get("refresh_token"):
            saved["refresh"] = result["refresh_token"]
            items[0].set_secret(json.dumps(saved).encode())
        result.setdefault("scope", saved["scopes"])
        check_identity(result, existing, saved["account"])
    print(
        "Confirmed permissions:", " ".join(sorted(result["scope"].split())), flush=True
    )
    if not probe(result["access_token"], set(result["scope"].split())):
        raise Failure("Some reads failed. Check the app permissions and account plan.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["login", "status", "check", "logout"])
    parser.add_argument(
        "--access",
        nargs="+",
        choices=sorted(SCOPES),
        default=sorted(SCOPES),
        help="Request selected permissions plus user.read on login",
    )
    args = parser.parse_args()
    lock = Path(os.environ["XDG_RUNTIME_DIR"]) / "tidal-cli-dev-oauth.lock"
    with lock.open("a") as handle:
        fcntl.flock(handle, fcntl.LOCK_EX | fcntl.LOCK_NB)
        run(args.command, client_id(), vault(), {"user.read", *args.access})


if __name__ == "__main__":
    try:
        main()
    except Failure as exc:
        sys.exit(str(exc))
    except BlockingIOError:
        sys.exit("Another development OAuth command is running.")
    except KeyboardInterrupt:
        sys.exit(130)
    except Exception as exc:  # noqa: BLE001 - prevent exceptions leaking login data
        sys.exit(
            f"{type(exc).__name__} during OAuth. Details withheld to protect credentials."
        )
