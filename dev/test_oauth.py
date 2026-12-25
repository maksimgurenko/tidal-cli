"""Offline checks for the development helper only. No keyring or external calls."""

import json
import socket
import time
from contextlib import redirect_stdout
from io import StringIO
from threading import Thread
from unittest import TestCase, main
from unittest.mock import MagicMock, patch

import demo
import oauth
import requests


class OAuthTest(TestCase):
    def test_read_grants(self):
        with self.assertRaises(oauth.Failure):
            oauth.check_identity(
                {"access_token": "dummy", "scope": "user.read playlists.write"},
                {"user.read"},
            )
        with self.assertRaises(oauth.Failure):
            oauth.check_identity(
                {"access_token": "dummy", "scope": "user.read"}, oauth.SCOPES
            )

    def test_upgrade_existing_grant(self):
        self.assertEqual(oauth.SCOPES, demo.SCOPES)
        item, store = MagicMock(), MagicMock()
        store.search_items.return_value = [item]
        item.get_secret.return_value = json.dumps(
            {
                "account": "one",
                "refresh": "old",
                "scopes": "user.read playlists.read",
            }
        ).encode()
        with (
            patch.object(oauth, "callback") as login,
            patch.object(oauth, "request") as me,
            patch.object(oauth, "probe", return_value=True),
            redirect_stdout(StringIO()),
        ):
            for account, scopes, refresh in [
                ("other", oauth.SCOPES, "new"),
                ("one", oauth.SCOPES - {"search.write"}, "new"),
                ("one", oauth.SCOPES, ""),
                ("one", oauth.SCOPES, "new"),
            ]:
                me.return_value = {"data": {"type": "users", "id": account}}
                login.return_value = {
                    "access_token": "dummy",
                    "refresh_token": refresh,
                    "scope": " ".join(sorted(scopes)),
                }
                if account == "one" and scopes == oauth.SCOPES and refresh:
                    oauth.run("login", "demo", store, oauth.SCOPES)
                else:
                    with self.assertRaises(oauth.Failure):
                        oauth.run("login", "demo", store, oauth.SCOPES)
                    item.set_secret.assert_not_called()
            item.set_secret.assert_called_once()
            saved = json.loads(item.set_secret.call_args.args[0])
            self.assertEqual(saved["refresh"], "new")
            self.assertEqual(set(saved["scopes"].split()), demo.SCOPES)
            item.delete.assert_not_called()
            store.create_item.assert_not_called()

    def test_full_local_flow(self):
        with demo.server(0) as server:
            base = f"http://127.0.0.1:{server.server_port}"
            with socket.socket() as sock:
                sock.bind(("127.0.0.1", 0))
                port = sock.getsockname()[1]
            local = f"http://127.0.0.1:{port}"
            fixture = Thread(target=server.serve_forever, daemon=True)
            fixture.start()
            try:
                with (
                    patch.object(demo, "CALLBACK", local + "/callback"),
                    patch.multiple(
                        oauth,
                        PORT=port,
                        LOCAL=local,
                        REDIRECT=local + "/callback",
                        AUTH=base + "/authorize",
                        TOKEN=base + "/token",
                        API=base + "/v2",
                    ),
                ):
                    self.exercise(base)
            finally:
                server.shutdown()
                fixture.join()

    def exercise(self, base):
        out, store, errors = StringIO(), MagicMock(), []
        store.search_items.return_value = []

        def login():
            try:
                oauth.run("login", "demo", store, oauth.SCOPES)
            except Exception as exc:  # noqa: BLE001 - preserve thread failure type only
                errors.append(type(exc).__name__)

        with redirect_stdout(out):
            thread = Thread(target=login, daemon=True)
            thread.start()
            for _ in range(100):
                if "/start/" in out.getvalue():
                    break
                time.sleep(0.02)
            self.assertIn("/start/", out.getvalue())
            start = out.getvalue().strip().split()[-1]
            local = requests.Session()
            local.trust_env = False
            self.assertEqual(
                local.get(
                    oauth.REDIRECT + "?state=bad&code=fake", timeout=3
                ).status_code,
                400,
            )
            self.assertEqual(local.get(start, timeout=3).status_code, 200)
            thread.join(5)
            self.assertFalse(thread.is_alive())
            self.assertEqual(errors, [])
            saved = store.create_item.call_args.args[2]
            old = json.loads(saved)["refresh"]
            item = MagicMock()
            item.get_secret.return_value = saved
            store.search_items.return_value = [item]
            oauth.run("check", "demo", store, oauth.SCOPES)
            new = json.loads(item.set_secret.call_args.args[0])["refresh"]
            self.assertNotEqual(old, new)
            self.assertNotIn(old, out.getvalue())
            self.assertNotIn(new, out.getvalue())
            self.assertEqual(out.getvalue().count("playlists.read OK"), 2)
            oauth.run("logout", "demo", store, oauth.SCOPES)
            item.delete.assert_called_once()
            url = base + "/v2/playlists/p7/relationships/items"
            entries = []
            while url:
                page = oauth.request(url, token="demo")
                entries.extend((d["id"], d["meta"]["itemId"]) for d in page["data"])
                url = page["links"].get("next")
            self.assertEqual(
                entries,
                [("101", "e71"), ("102", "e72"), ("101", "e73"), ("103", "e74")],
            )
            self.assertEqual(
                local.post(base + "/v2/playlists", timeout=2).status_code, 405
            )
            self.assertEqual(
                local.get(base + "/v2/users/me", timeout=2).status_code, 401
            )


if __name__ == "__main__":
    main()
