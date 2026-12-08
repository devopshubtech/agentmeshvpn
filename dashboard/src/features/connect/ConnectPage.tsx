import { useEffect, useMemo, useState, type FormEvent } from 'react';
import QRCode from 'qrcode';
import { Check, Download, KeyRound, Laptop, Link2, QrCode, ShieldQuestion, Smartphone, Trash2, X } from 'lucide-react';
import {
  useConnectKeys,
  useCreateConnectKey,
  useCreatePairCode,
  useDecideAccess,
  usePendingAccess,
  useRevokeConnectKey,
  useRevokePairCode,
  type CreatedConnectKey,
  type PairCode,
} from '@/api/connect';
import { useDevices } from '@/api/devices';
import { useDeviceSessions, useTerminateSession } from '@/api/sessions';
import { useCan } from '@/auth/context';
import { CopyButton } from '@/components/copy-button';
import { PageHeader } from '@/components/page-header';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { ConfirmDialog } from '@/components/ui/dialog';
import { EmptyState, ErrorState, Spinner } from '@/components/ui/feedback';
import { Checkbox, Field, Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Table, TBody, TD, TH, THead, TR } from '@/components/ui/table';
import { Tabs } from '@/components/ui/tabs';
import { RelativeTime } from '@/components/ui/time';
import { toast } from '@/components/ui/toast-store';

const APK_URL = 'https://github.com/devopshubtech/AgentMesh/releases/latest/download/agentmesh-control.apk';

const RELEASES = 'https://github.com/devopshubtech/AgentMesh/releases/latest/download';

/** agentmesh-connect downloads for laptops and PCs. */
const LAPTOP_DOWNLOADS = [
  { label: 'Windows (64-bit)', file: 'agentmesh-connect_windows_amd64.zip' },
  { label: 'Windows (ARM)', file: 'agentmesh-connect_windows_arm64.zip' },
  { label: 'Mac (Apple Silicon M1–M4)', file: 'agentmesh-connect_darwin_arm64.tar.gz' },
  { label: 'Mac (Intel)', file: 'agentmesh-connect_darwin_amd64.tar.gz' },
  { label: 'Linux (64-bit)', file: 'agentmesh-connect_linux_amd64.tar.gz' },
  { label: 'Linux (ARM64)', file: 'agentmesh-connect_linux_arm64.tar.gz' },
];

type Mode = 'phone' | 'laptop';

const MODES = [
  {
    value: 'phone',
    label: (
      <>
        <Smartphone className="size-4" aria-hidden /> Phone
      </>
    ),
  },
  {
    value: 'laptop',
    label: (
      <>
        <Laptop className="size-4" aria-hidden /> Laptop / PC
      </>
    ),
  },
] as const;

function CommandLine({ title, command }: { title: string; command: string }) {
  return (
    <div className="flex flex-col gap-1">
      <div className="text-xs font-medium text-muted">{title}</div>
      <div className="flex items-center gap-2">
        <Input readOnly value={command} className="font-mono text-xs" onFocus={(e) => e.currentTarget.select()} />
        <CopyButton text={command} label="Copy" />
      </div>
    </div>
  );
}

/** Phones and laptops that opened a link and wait for the owner to let them in. */
function ApprovalRequests({ canManage }: { canManage: boolean }) {
  const pending = usePendingAccess(canManage);
  const decide = useDecideAccess();
  const items = pending.data?.items ?? [];
  if (!canManage || items.length === 0) return null;
  return (
    <Card className="mb-6 border-amber-300 dark:border-amber-800">
      <div className="flex items-center gap-2 px-4 pt-4 font-semibold">
        <ShieldQuestion className="size-4" aria-hidden /> Waiting for your approval ({items.length})
      </div>
      <p className="px-4 pt-1 text-sm text-muted">
        These phones and laptops opened one of your links. They connect as soon as you approve them.
      </p>
      <Table>
        <THead>
          <tr>
            <TH>Device</TH>
            <TH>Wants to use</TH>
            <TH>Link</TH>
            <TH>IP address</TH>
            <TH>Asked</TH>
            <TH />
          </tr>
        </THead>
        <TBody>
          {items.map((a) => (
            <TR key={a.id}>
              <TD className="font-medium">{a.person_name || a.name || 'Unknown device'}</TD>
              <TD>{a.device_name}</TD>
              <TD>{a.key_label}</TD>
              <TD className="font-mono text-xs">{a.ip}</TD>
              <TD>
                <RelativeTime value={a.created_at} />
              </TD>
              <TD>
                <div className="flex justify-end gap-2">
                  <Button
                    size="sm"
                    icon={<Check className="size-4" />}
                    loading={decide.isPending && decide.variables?.id === a.id && decide.variables.op === 'approve'}
                    onClick={() =>
                      decide.mutate({ id: a.id, op: 'approve' }, { onSuccess: () => toast.success('Approved. It connects now.') })
                    }
                  >
                    Approve
                  </Button>
                  <Button
                    size="sm"
                    variant="secondary"
                    icon={<X className="size-4" />}
                    loading={decide.isPending && decide.variables?.id === a.id && decide.variables.op === 'deny'}
                    onClick={() => decide.mutate({ id: a.id, op: 'deny' })}
                  >
                    Deny
                  </Button>
                </div>
              </TD>
            </TR>
          ))}
        </TBody>
      </Table>
    </Card>
  );
}

/** Downloads come from this server (/downloads/) when it hosts them, else from the latest release. */
function useDownloadBase() {
  const [base, setBase] = useState(RELEASES + '/');
  useEffect(() => {
    let alive = true;
    fetch('/downloads/agentmesh-connect_windows_amd64.zip', { method: 'HEAD', cache: 'no-store' })
      .then((r) => {
        if (alive && r.ok && !(r.headers.get('content-type') ?? '').includes('text/html')) setBase('/downloads/');
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);
  return base;
}

/** What a laptop user does with a link: open it, then run the one command the page shows. */
function LaptopSteps({ link, deviceName }: { link: string; deviceName?: string }) {
  const base = useDownloadBase();
  const message =
    `Connect your laptop to ${deviceName ?? 'AgentMesh'}: open this link in a web browser (Chrome, Edge or Safari) on the laptop ` +
    `and follow the steps there. Works on Windows, Mac and Linux, no login needed. Don't paste the link itself into a terminal.\n${link}`;
  return (
    <div className="flex w-full flex-col gap-4 text-left text-sm">
      <div className="rounded-md border border-primary/40 bg-primary/5 p-3">
        <div className="font-semibold">Send this link to them</div>
        <p className="mt-1 text-xs text-muted">
          They open it on their laptop. The page shows one command for their computer that downloads AgentMesh Connect
          and connects. They don't need an AgentMesh account.
        </p>
        <div className="mt-2 flex items-center gap-2">
          <Input readOnly value={link} className="font-mono text-xs" onFocus={(e) => e.currentTarget.select()} />
          <CopyButton text={link} label="Copy link" />
        </div>
        <div className="mt-2">
          <CopyButton text={message} label="Copy message to send" />
        </div>
      </div>

      <details>
        <summary className="cursor-pointer font-semibold">Or set it up yourself on a laptop</summary>
        <div className="mt-3 flex flex-col gap-4">
          <div>
            <div className="font-medium">1. Download AgentMesh Connect</div>
            <div className="mt-2 flex flex-wrap gap-2">
              {LAPTOP_DOWNLOADS.map((d) => (
                <a
                  key={d.file}
                  href={base + d.file}
                  className="inline-flex items-center gap-1.5 rounded-md border border-border px-2.5 py-1.5 text-xs hover:bg-subtle"
                >
                  <Download className="size-3.5" aria-hidden /> {d.label}
                </a>
              ))}
            </div>
            <p className="mt-1 text-xs text-muted">Unzip it. On Windows keep wintun.dll next to agentmesh-connect.exe.</p>
          </div>
          <div className="flex flex-col gap-2">
            <div className="font-medium">2. Run it with this link</div>
            <CommandLine title="Mac / Linux (Terminal, in the unzipped folder)" command={`sudo ./agentmesh-connect "${link}"`} />
            <CommandLine
              title="Windows (PowerShell → Run as administrator, in the unzipped folder)"
              command={`.\\agentmesh-connect.exe "${link}"`}
            />
          </div>
        </div>
      </details>

      <p className="text-xs text-muted">
        While it runs, the laptop's internet goes through <span className="font-medium text-fg">{deviceName}</span> and
        shows its IP address. Ctrl+C disconnects. The 6-digit code below also works instead of the link.
      </p>
    </div>
  );
}

const EXPIRY = [
  { value: '0', label: 'Never expires' },
  { value: String(86400), label: '1 day' },
  { value: String(7 * 86400), label: '7 days' },
  { value: String(30 * 86400), label: '30 days' },
];

function QrImage({ text }: { text: string }) {
  const [src, setSrc] = useState<string | null>(null);
  useEffect(() => {
    let alive = true;
    void QRCode.toDataURL(text, { width: 320, margin: 1, errorCorrectionLevel: 'M' }).then((u) => alive && setSrc(u));
    return () => {
      alive = false;
    };
  }, [text]);
  return src ? (
    <img src={src} alt="Connect QR code" className="size-72 rounded-md border border-border bg-white p-2" />
  ) : (
    <Spinner label="Generating QR…" />
  );
}

function useCountdown(until: string | undefined) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!until) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [until]);
  return until ? Math.max(0, Math.floor((new Date(until).getTime() - now) / 1000)) : 0;
}

/** The typed alternative to the QR code: a 6-digit code valid for 15 minutes. */
function PairingCard({ deviceId, deviceName, canManage }: { deviceId: string; deviceName: string; canManage: boolean }) {
  const create = useCreatePairCode();
  const revoke = useRevokePairCode();
  const [code, setCode] = useState<PairCode | null>(null);
  const left = useCountdown(code?.expires_at);
  const live = code && left > 0;
  return (
    <Card className="mt-6 p-5">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <div className="flex items-center gap-2 font-semibold">
            <KeyRound className="size-4" aria-hidden /> Or pair with a 6-digit code
          </div>
          <p className="mt-1 max-w-xl text-sm text-muted">
            No camera needed. In the app tap <span className="font-medium text-fg">Connect to remote server</span> and type
            the code. It works on mobile data or any Wi-Fi, for any number of phones, for 15 minutes. Each phone keeps its
            own link afterwards (listed below). On a laptop run{' '}
            <span className="font-mono text-fg">agentmesh-connect &lt;code&gt;</span> (with sudo on Mac/Linux).
          </p>
        </div>
        {live ? (
          <div className="flex items-center gap-4">
            <div className="text-center">
              <div className="font-mono text-4xl font-bold tracking-[0.3em]">
                {code.code?.slice(0, 3)} {code.code?.slice(3)}
              </div>
              <div className="text-xs text-muted">
                expires in {Math.floor(left / 60)}:{String(left % 60).padStart(2, '0')}
              </div>
            </div>
            <Button
              variant="ghost"
              size="sm"
              loading={revoke.isPending}
              onClick={() => revoke.mutate(code.id, { onSuccess: () => setCode(null) })}
            >
              Stop code
            </Button>
          </div>
        ) : (
          <Button
            icon={<KeyRound className="size-4" />}
            loading={create.isPending}
            disabled={!canManage}
            onClick={() => create.mutate({ deviceId, label: 'Pairing code' }, { onSuccess: (pc) => setCode(pc) })}
          >
            Create pairing code for {deviceName}
          </Button>
        )}
      </div>
    </Card>
  );
}

/** Phones using the device right now (updates live via SSE + polling). */
function ConnectedPhones({ deviceId, deviceName }: { deviceId: string; deviceName: string }) {
  const sessions = useDeviceSessions(deviceId);
  const terminate = useTerminateSession();
  const live = (sessions.data?.items ?? []).filter((s) => s.status !== 'ended');
  return (
    <Card className="mt-6">
      <div className="flex items-center gap-2 px-4 pt-4 font-semibold">
        <Smartphone className="size-4" aria-hidden /> Phones and laptops connected to {deviceName} now
        <Badge tone={live.length ? 'green' : 'gray'}>{live.length}</Badge>
      </div>
      {live.length === 0 ? (
        <div className="p-4 text-sm text-muted">Nothing is connected right now.</div>
      ) : (
        <Table>
          <THead>
            <tr>
              <TH>Phone</TH>
              <TH>Phone's IP</TH>
              <TH>Via link</TH>
              <TH>Status</TH>
              <TH>Connected</TH>
              <TH />
            </tr>
          </THead>
          <TBody>
            {live.map((s) => (
              <TR key={s.id}>
                <TD className="font-medium">{s.client_label || 'Unknown device'}</TD>
                <TD className="font-mono text-xs">{s.client_ip || '—'}</TD>
                <TD>{s.connect_key_label ?? (s.user.email ? `signed in: ${s.user.email}` : '—')}</TD>
                <TD>
                  <Badge tone={s.status === 'active' ? 'green' : 'yellow'}>{s.status === 'active' ? 'connected' : 'connecting'}</Badge>
                </TD>
                <TD>
                  <RelativeTime value={s.started_at ?? s.created_at} />
                </TD>
                <TD className="text-right">
                  <Button
                    variant="ghost"
                    size="sm"
                    loading={terminate.isPending && terminate.variables === s.id}
                    onClick={() => terminate.mutate(s.id, { onSuccess: () => toast.success('Phone disconnected', s.client_label) })}
                  >
                    Disconnect
                  </Button>
                </TD>
              </TR>
            ))}
          </TBody>
        </Table>
      )}
    </Card>
  );
}

/**
 * The one thing most people need: pick the device whose internet the phones
 * should use, create a link, and let phones scan the QR code. No accounts on
 * the phones; the same link works for many people until it is revoked.
 */
export function ConnectPage() {
  const devices = useDevices({ status: 'active', limit: 200 });
  const exitDevices = useMemo(
    () => (devices.data?.pages.flatMap((p) => p.items) ?? []).filter((d) => d.capabilities.includes('exit_node')),
    [devices.data],
  );
  const [deviceId, setDeviceId] = useState('');
  const selected = exitDevices.find((d) => d.id === deviceId) ?? exitDevices.find((d) => d.connectivity === 'online') ?? exitDevices[0];
  const keys = useConnectKeys(selected?.id);
  const create = useCreateConnectKey();
  const revoke = useRevokeConnectKey(selected?.id ?? '');
  const canManage = useCan('devices.manage');
  const [label, setLabel] = useState('');
  const [expiry, setExpiry] = useState('0');
  const [created, setCreated] = useState<CreatedConnectKey | null>(null);
  const [revoking, setRevoking] = useState<string | null>(null);
  const [mode, setMode] = useState<Mode>('phone');
  const [requireApproval, setRequireApproval] = useState(true);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!selected) return;
    create.mutate(
      { deviceId: selected.id, label: label.trim() || (mode === 'laptop' ? 'Laptop link' : 'Phone link'), expiresInS: Number(expiry), requireApproval },
      { onSuccess: (k) => setCreated(k) },
    );
  };

  if (devices.isPending) return <Spinner label="Loading devices…" />;
  if (devices.isError) return <ErrorState error={devices.error} onRetry={() => void devices.refetch()} />;

  return (
    <>
      <PageHeader
        title="Connect a phone or laptop"
        description="Phones and laptops (Windows, Mac, Linux) connected here use this device's internet connection (and its IP address), from any network. No login needed on them."
      />

      <ApprovalRequests canManage={canManage} />

      <div className="mb-4">
        <Tabs idPrefix="connect-mode" tabs={MODES} value={mode} onChange={setMode} />
      </div>

      {exitDevices.length === 0 ? (
        <EmptyState
          icon={<Smartphone className="size-5" />}
          title="No device allows phone or laptop connections yet"
          description="Install the agent with --enable-exit-node (or set allow_exit_node in its policy), then come back."
        />
      ) : (
        <div className="grid gap-6 lg:grid-cols-2">
          <Card className="p-5">
            <form onSubmit={submit} className="flex flex-col gap-4">
              <Field label="Use the internet of">
                {(id) => (
                  <Select
                    id={id}
                    value={selected?.id ?? ''}
                    onChange={(e) => {
                      setDeviceId(e.target.value);
                      setCreated(null);
                    }}
                    options={exitDevices.map((d) => ({
                      value: d.id,
                      label: `${d.name} (${d.connectivity}${d.last_ip ? ', ' + d.last_ip : ''})`,
                    }))}
                  />
                )}
              </Field>
              {selected && selected.connectivity !== 'online' && (
                <p className="rounded-md bg-amber-50 px-3 py-2 text-sm text-amber-900 dark:bg-amber-950/50 dark:text-amber-200">
                  {selected.name} is offline. Phones can connect once it is back online.
                </p>
              )}
              <Field label="Name for this link" hint="For your reference, e.g. Family, Office, Bangalore laptops.">
                {(id) => <Input id={id} value={label} maxLength={100} onChange={(e) => setLabel(e.target.value)} placeholder={mode === 'laptop' ? 'Laptop link' : 'Phone link'} />}
              </Field>
              <Field label="Valid for">
                {(id) => <Select id={id} value={expiry} onChange={(e) => setExpiry(e.target.value)} options={EXPIRY} />}
              </Field>
              <Checkbox
                label="I approve each new phone or laptop before it can connect"
                checked={requireApproval}
                onChange={(e) => setRequireApproval(e.target.checked)}
              />
              <div>
                <Button
                  type="submit"
                  icon={mode === 'laptop' ? <Link2 className="size-4" /> : <QrCode className="size-4" />}
                  loading={create.isPending}
                  disabled={!selected || !canManage}
                >
                  {mode === 'laptop' ? 'Create laptop link' : 'Create connect QR code'}
                </Button>
              </div>
            </form>
          </Card>

          <Card className="flex flex-col items-center gap-4 p-5 text-center">
            {created && mode === 'laptop' ? (
              <>
                <LaptopSteps link={created.link} deviceName={selected?.name} />
                <p className="text-xs text-muted">
                  Shown once — create a new one if you lose it. Anyone with this link can use {selected?.name}'s internet
                  until you revoke it.
                </p>
              </>
            ) : created ? (
              <>
                <QrImage text={created.link} />
                <div className="text-sm">
                  <div className="font-semibold">Scan with the phone camera</div>
                  <div className="text-muted">
                    or share the link below. It opens the AgentMesh app and connects to{' '}
                    <span className="font-medium text-fg">{selected?.name}</span>.
                  </div>
                </div>
                <div className="flex w-full items-center gap-2">
                  <Input readOnly value={created.link} className="font-mono text-xs" onFocus={(e) => e.currentTarget.select()} />
                  <CopyButton text={created.link} label="Copy link" />
                </div>
                <p className="text-xs text-muted">
                  Shown once — create a new one if you lose it. Anyone with this link can use {selected?.name}'s internet
                  until you revoke it. No app yet?{' '}
                  <a className="text-primary hover:underline" href={APK_URL}>
                    Download the Android app
                  </a>
                  .
                </p>
              </>
            ) : (
              <div className="flex flex-1 flex-col items-center justify-center gap-2 py-10 text-muted">
                {mode === 'laptop' ? <Laptop className="size-10" aria-hidden /> : <QrCode className="size-10" aria-hidden />}
                <div className="text-sm">
                  {mode === 'laptop'
                    ? 'Create a link to see the download and the command to run on the laptop.'
                    : 'Create a link to show its QR code here.'}
                </div>
              </div>
            )}
          </Card>
        </div>
      )}

      {selected && <PairingCard key={selected.id} deviceId={selected.id} deviceName={selected.name} canManage={canManage} />}

      {selected && <ConnectedPhones deviceId={selected.id} deviceName={selected.name} />}

      {selected && (
        <Card className="mt-6">
          <div className="flex items-center gap-2 px-4 pt-4 font-semibold">
            <Link2 className="size-4" aria-hidden /> Links for {selected.name}
          </div>
          {keys.isPending ? (
            <div className="p-4">
              <Spinner label="Loading links…" />
            </div>
          ) : keys.isError ? (
            <ErrorState error={keys.error} onRetry={() => void keys.refetch()} />
          ) : keys.data.items.length === 0 ? (
            <div className="p-4 text-sm text-muted">No links yet.</div>
          ) : (
            <Table>
              <THead>
                <tr>
                  <TH>Name</TH>
                  <TH>Status</TH>
                  <TH>Connected now</TH>
                  <TH>Times used</TH>
                  <TH>Last used</TH>
                  <TH>Created</TH>
                  <TH />
                </tr>
              </THead>
              <TBody>
                {keys.data.items.map((k) => {
                  const expired = !!k.expires_at && new Date(k.expires_at) < new Date();
                  const status = k.revoked_at ? 'revoked' : expired ? 'expired' : 'active';
                  return (
                    <TR key={k.id} className={status !== 'active' ? 'opacity-60' : undefined}>
                      <TD className="font-medium">{k.label}</TD>
                      <TD>
                        <Badge tone={status === 'active' ? 'green' : 'gray'}>{status}</Badge>
                      </TD>
                      <TD>{k.active_sessions}</TD>
                      <TD>{k.uses}</TD>
                      <TD>
                        <RelativeTime value={k.last_used_at} />
                      </TD>
                      <TD>
                        <RelativeTime value={k.created_at} />
                      </TD>
                      <TD className="text-right">
                        {status === 'active' && canManage && (
                          <Button variant="ghost" size="sm" icon={<Trash2 className="size-3.5" />} onClick={() => setRevoking(k.id)}>
                            Revoke
                          </Button>
                        )}
                      </TD>
                    </TR>
                  );
                })}
              </TBody>
            </Table>
          )}
        </Card>
      )}

      {revoking && (
        <ConfirmDialog
          open
          destructive
          title="Revoke this link?"
          description="Phones using it are disconnected immediately and cannot connect with it again."
          confirmLabel="Revoke link"
          loading={revoke.isPending}
          onClose={() => !revoke.isPending && setRevoking(null)}
          onConfirm={() =>
            revoke.mutate(revoking, {
              onSuccess: () => {
                toast.success('Link revoked');
                setRevoking(null);
              },
            })
          }
        />
      )}
    </>
  );
}
