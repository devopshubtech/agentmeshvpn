# AgentMesh Connect: use an exit node from a laptop

`agentmesh-connect` does on a **Mac, Windows or Linux computer** what the AgentMesh phone app does on a phone: it sends this computer's internet traffic through an AgentMesh exit node, so websites see the exit node's IP address.

Use the same **connect link** (from the QR code) or **6-digit code** that the server owner creates in the dashboard under **Connect a phone**.

## Connect

It needs administrator rights, because it creates a network interface and changes routes and DNS while connected. Press **Ctrl+C** to disconnect; everything is put back.

**macOS** (Apple Silicon or Intel):

```bash
tar -xzf agentmesh-connect_*_darwin_*.tar.gz
xattr -d com.apple.quarantine agentmesh-connect 2>/dev/null
sudo ./agentmesh-connect "https://vpn.example.com/join.html#k=..."
```

**Linux:**

```bash
tar -xzf agentmesh-connect_*_linux_*.tar.gz
sudo ./agentmesh-connect "https://vpn.example.com/join.html#k=..."
```

**Windows:** unzip the folder (keep `wintun.dll` next to `agentmesh-connect.exe`), open **PowerShell as administrator** in that folder, then:

```powershell
.\agentmesh-connect.exe "https://vpn.example.com/join.html#k=..."
```

Put the link in quotes. Instead of the link you can type the 6-digit code: `agentmesh-connect 123456`.

When it is connected it prints the exit node's name and your new public IP.

## Later

| Command | What it does |
|---|---|
| `agentmesh-connect` | Reconnect to the server used last time |
| `agentmesh-connect list` | Show saved servers |
| `agentmesh-connect <name>` | Reconnect to a saved server |
| `agentmesh-connect remove <name>` | Forget a saved server |
| `--ca-file ca.pem` | Trust the server's own CA without the question below |

## Good to know

- **Approval:** if the owner approves each new device, it prints "Waiting for the owner to approve this computer" and connects once they do.
- **Private certificate:** a server whose domain points straight at it uses its own AgentMesh CA. On the first connection you are shown its fingerprint and asked whether to trust it.
- **Local network:** printers, NAS and other devices on your own network stay reachable directly.
- **IPv6:** exit nodes carry IPv4. IPv6 is blocked while connected so it cannot leak around the exit node; apps use IPv4 instead.
- **DNS:** lookups go to 1.1.1.1 through the exit node while connected.
- **Network changes:** when Wi-Fi changes or the connection drops, it reconnects by itself.
- **Speed:** traffic goes through the AgentMesh server and the exit node, so the exit node's upload speed is the limit.
- Saved servers and keys are in `/Library/Application Support/AgentMesh Connect` (macOS), `/etc/agentmesh-connect` (Linux) or `C:\ProgramData\AgentMesh Connect` (Windows), readable by administrators only.
