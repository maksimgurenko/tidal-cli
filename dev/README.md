# Development access

These standalone Python helpers let developers exercise HTTP and sign-in while the Go CLI is under construction. They do not complete T06, T09 or the live acceptance gates. Use synthetic data for agents and automated tests.

## Local demo for agents

The demo needs only Python 3. If it is already running on port 8766, use the existing instance. Otherwise run `python3 dev/demo.py` from the project root. Stop a foreground instance with Ctrl+C. The temporary user service, if active, stops with `systemctl --user stop tidal-cli-dev-demo`.

```sh
base=http://127.0.0.1:8766/v2
curl -fsS -H 'Authorization: Bearer demo' "$base/users/me"
curl -fsS -H 'Authorization: Bearer demo' "$base/playlists"
curl -fsS -H 'Authorization: Bearer demo' "$base/playlists/p7/relationships/items"
curl -fsS -H 'Authorization: Bearer demo' "$base/userCollectionTracks/me/relationships/items"
```

The fake account owns Gym. Follow the first page's `links.next` on the same loopback origin. Expect 101/e71, 102/e72, 101/e73, 103/e74 in order. Match the deliberately reversed `included` details by ID. Favorites include a missing tempo and 145.1 BPM. The daily mix list is empty.

For local OAuth tests inject the loopback base into test clients only. The issuer has `/authorize` and `/token` on port 8766, client ID `demo`, callback `http://127.0.0.1:8765/callback` and S256 PKCE. Simulated consent is automatic. Each demo refresh token rotates. The fixed bearer string `demo` is public and permits reading all fake routes. The fixture models only these example responses. It does not enforce scope restrictions on reads or implement playlist writes. Never point real tokens at the fixture.

Run `python3 -B dev/test_oauth.py -v` for isolated login, callback rejection, grant checks, refresh rotation, duplicate entries and logout. Tests use temporary ports and a fake credential store.

## Test account sign-in

For a human operator with Python 3, requests, secretstorage and an unlocked Linux Secret Service. See [TIDAL app settings](https://developer.tidal.com/dashboard) and [OAuth documentation](https://developer.tidal.com/documentation/api-sdk/api-sdk-authorization).

1. Add the exact redirect `http://127.0.0.1:8765/callback`. The test helper requests all ten dashboard permissions by default, including write access. Enable `collection.read`, `collection.write`, `entitlements.read`, `playback`, `playlists.read`, `playlists.write`, `recommendations.read`, `search.read`, `search.write` and `user.read`.
2. Run `python3 dev/oauth.py login` and open the local link on this machine within 15 minutes. To upgrade an existing grant, sign in again with the same account. The helper replaces the saved grant only after confirming the account, exact permissions and presence of a refresh token. For a smaller grant, start signed out and use `python3 dev/oauth.py login --access playlists.read`. Identity is always requested.
3. Check the command result after consent. The helper lists the confirmed scopes and checks identity, playlists, collection and recommendations when requested. It performs no write or playback tests. An empty response proves only that the endpoint replied. No content or token is printed.
4. Run `python3 dev/oauth.py status` to list saved permissions and `python3 dev/oauth.py check` to refresh and repeat the probes. Run `python3 dev/oauth.py logout` to remove this local grant. Logout does not revoke the app at TIDAL.

The helper uses the public `TIDAL_CLIENT_ID` from the environment or the existing project .env. The personal authorization flow does not use the app secret. Access tokens stay in memory. The renewable grant is kept separately in the default Secret Service collection under application `tidal-cli-dev-oauth`, one account per client. No token export or write operation is provided. Do not paste authorization URLs containing codes, credentials or live account data into agent prompts.
