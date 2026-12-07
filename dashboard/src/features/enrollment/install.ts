/**
 * Builds one-line agent install commands. Each downloads the official
 * installer, which fetches the agent for this computer from the latest
 * release, verifies its SHA-256 and installs it as a service, so the command
 * works on any computer without downloading anything first:
 *   macOS / Linux: curl -fsSL <install.sh> | sudo sh -s -- --server <url> --token <token> [--enable-exit-node] [--ca-file ca.pem]
 *   Windows:       irm <install.ps1> -OutFile ...; powershell -ExecutionPolicy Bypass -File ... -Server <url> -Token <token> [-EnableExitNode] [-CaFile ca.pem]
 */
export interface InstallOptions {
  /** Also fetch and trust the server's own CA (self-signed gateway certificate). */
  withCa: boolean;
  /** Add --enable-exit-node so phones can use this device's internet. */
  exitNode: boolean;
}

const INSTALLERS = 'https://raw.githubusercontent.com/devopshubtech/AgentMesh/main/scripts/install';

const trimUrl = (u: string) => u.replace(/\/+$/, '');

export function unixInstallCommand(gatewayUrl: string, token: string, o: InstallOptions): string {
  const server = trimUrl(gatewayUrl);
  return (
    (o.withCa ? `curl -fsSLk -o ca.pem ${server}/agentmesh-ca.pem && ` : '') +
    `curl -fsSL ${INSTALLERS}/install.sh | sudo sh -s -- --server ${server} --token ${token}` +
    (o.exitNode ? ' --enable-exit-node' : '') +
    (o.withCa ? ' --ca-file ca.pem' : '')
  );
}

export function windowsInstallCommand(gatewayUrl: string, token: string, o: InstallOptions): string {
  const server = trimUrl(gatewayUrl);
  return (
    (o.withCa ? `curl.exe -fsSLk -o ca.pem ${server}/agentmesh-ca.pem; ` : '') +
    `irm ${INSTALLERS}/install.ps1 -OutFile $env:TEMP\\agentmesh-install.ps1; ` +
    `powershell -ExecutionPolicy Bypass -File $env:TEMP\\agentmesh-install.ps1 -Server ${server} -Token ${token}` +
    (o.exitNode ? ' -EnableExitNode' : '') +
    (o.withCa ? ' -CaFile ca.pem' : '')
  );
}

/** expires_in_s value for a token that never expires (the server stores 9999-12-31). */
export const NEVER_EXPIRES = -1;

/** True for a token created with NEVER_EXPIRES. */
export const neverExpires = (expiresAt: string): boolean => new Date(expiresAt).getUTCFullYear() >= 9999;

export const EXPIRY_OPTIONS = [
  { value: String(3600), label: '1 hour' },
  { value: String(86400), label: '24 hours' },
  { value: String(7 * 86400), label: '7 days' },
  { value: String(30 * 86400), label: '30 days' },
  { value: String(NEVER_EXPIRES), label: 'Never (no expiry)' },
] as const;
