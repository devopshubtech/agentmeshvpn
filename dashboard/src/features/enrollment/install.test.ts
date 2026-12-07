import { describe, expect, it } from 'vitest';
import { unixInstallCommand, windowsInstallCommand } from './install';

const URL = 'https://vpn.example.com/';
const TOKEN = 'am_enr_abc';

describe('install commands', () => {
  it('macOS / Linux downloads the installer and passes the options', () => {
    expect(unixInstallCommand(URL, TOKEN, { withCa: false, exitNode: true })).toBe(
      'curl -fsSL https://raw.githubusercontent.com/devopshubtech/AgentMesh/main/scripts/install/install.sh' +
        ' | sudo sh -s -- --server https://vpn.example.com --token am_enr_abc --enable-exit-node',
    );
  });

  it('macOS / Linux fetches the server CA first when asked', () => {
    const cmd = unixInstallCommand(URL, TOKEN, { withCa: true, exitNode: false });
    expect(cmd.startsWith('curl -fsSLk -o ca.pem https://vpn.example.com/agentmesh-ca.pem && ')).toBe(true);
    expect(cmd.endsWith('--token am_enr_abc --ca-file ca.pem')).toBe(true);
    expect(cmd).not.toContain('--enable-exit-node');
  });

  it('Windows downloads install.ps1 and runs it past the execution policy', () => {
    expect(windowsInstallCommand(URL, TOKEN, { withCa: false, exitNode: true })).toBe(
      'irm https://raw.githubusercontent.com/devopshubtech/AgentMesh/main/scripts/install/install.ps1' +
        ' -OutFile $env:TEMP\\agentmesh-install.ps1; powershell -ExecutionPolicy Bypass -File $env:TEMP\\agentmesh-install.ps1' +
        ' -Server https://vpn.example.com -Token am_enr_abc -EnableExitNode',
    );
  });

  it('Windows fetches the server CA first when asked', () => {
    const cmd = windowsInstallCommand(URL, TOKEN, { withCa: true, exitNode: false });
    expect(cmd.startsWith('curl.exe -fsSLk -o ca.pem https://vpn.example.com/agentmesh-ca.pem; ')).toBe(true);
    expect(cmd.endsWith('-Token am_enr_abc -CaFile ca.pem')).toBe(true);
  });
});
