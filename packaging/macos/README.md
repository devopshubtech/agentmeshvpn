# AgentMesh server for macOS (native, no Docker)

Install or upgrade from this unpacked package. There is **no default install folder**: you choose it with `--prefix` (use the same folder again to upgrade that install).

Example folder: `/usr/local/.app/.svc/.agent`

## Upgrade an existing install (for example 0.6.x to 0.7.x)

Phones on the 0.7 apps need server 0.7. Older servers answer `route not found` or `unknown field "client_id"`.

```bash
cd /usr/local/.app/.svc/.agent
sudo tar -xzf ~/Downloads/agentmesh-server_<version>_macos_arm64.tar.gz   # creates agentmesh-server/
cd agentmesh-server
sudo ./install.sh --prefix /usr/local/.app/.svc/.agent
```

- Answer **N** to "Change the dashboard admin login?".
- The database URL, keys, certificates and settings are kept. An old Cloudflare tunnel from a previous version is stopped and removed; pass `--public-url https://your.domain` once to set your own address. Migrations run automatically and the services restart.
- The installer creates the 4 exit nodes itself. An older single exit agent from the previous install keeps running as one extra node; remove it with `sudo agentmesh-agent uninstall` if you don't want it.
- Check: `curl -s https://<your-address>/v1/access` must answer **401** (not 404), and `curl -s http://127.0.0.1:18080/readyz` must succeed.
- Phones: use a fresh QR code or the new Android app.

## First install

```bash
sudo ./install.sh --prefix /full/path/you/choose
```

It asks how many **exit nodes** to create on this Mac (minimum and default 4: `<name>-exit-1..N`, about 10 MB each; phones fail over between them on the same QR code) and remembers the number; `--exit-nodes N` changes it later, `--reset-exit-nodes` registers them again. It asks for the database URL (direct/unpooled Postgres, for example Neon), the dashboard admin login and your public address, and makes this Mac the exit node. The other options are listed at the top of `install.sh`.

## Your domain

The server does not set up any tunnel or DNS: you manage the domain yourself. Point it at this Mac's port **13443** (DNS + router port forward, or your own reverse proxy / tunnel), then:

```bash
sudo ./install.sh --prefix <folder> --public-url https://vpn.example.com
```

The server's certificate (AgentMesh CA) includes that domain, so pointing the domain straight at port 13443 works; a proxy of yours in front can use its own certificate. Without `--public-url` phones can connect on the same network only.

## Layout under the install folder

| What | Path |
|---|---|
| Unpacked package | `<prefix>/agentmesh-server/` |
| Binaries | `<prefix>/bin/` |
| Settings, env file | `<prefix>/etc/`, `<prefix>/etc/agentmesh.env` |
| Certificates | `<prefix>/etc/certs/` |
| Logs | `<prefix>/log/` |
| Runtime data | `<prefix>/var/` |
| Web dashboard files | `<prefix>/web/` |

Restart a service: `sudo launchctl kickstart -k system/com.agentmesh.control-api`. Remove: `sudo ./install.sh --prefix <folder> --uninstall` (add `--purge` to delete settings).
