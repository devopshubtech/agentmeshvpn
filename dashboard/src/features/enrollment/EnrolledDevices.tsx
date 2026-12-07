import { Link } from 'react-router';
import { CheckCircle2, Clock, Loader2, RefreshCw, WifiOff } from 'lucide-react';
import { useDeviceAction, useEnrolledDevices } from '@/api/devices';
import type { Device } from '@/api/types';
import { useCan } from '@/auth/context';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { ErrorState } from '@/components/ui/feedback';
import { RelativeTime } from '@/components/ui/time';
import { toast } from '@/components/ui/toast-store';
import { cn } from '@/lib/cn';

/** Where a registered device stands, in plain words. */
function deviceState(d: Device): { label: string; tone: 'green' | 'yellow' | 'gray' | 'red'; icon: typeof CheckCircle2 } {
  if (d.status === 'pending') return { label: 'Waiting for approval', tone: 'yellow', icon: Clock };
  if (d.status === 'revoked') return { label: 'Revoked', tone: 'red', icon: WifiOff };
  if (d.status === 'disabled') return { label: 'Disabled', tone: 'gray', icon: WifiOff };
  if (d.connectivity === 'online') return { label: 'Connected', tone: 'green', icon: CheckCircle2 };
  return { label: 'Offline', tone: 'gray', icon: WifiOff };
}

/**
 * Devices registered with one enrollment token. Refreshes by itself every few
 * seconds and on demand, so after the install command runs on a device it
 * shows up here and turns "Connected".
 */
export function EnrolledDevices({ tokenId }: { tokenId: string }) {
  const devices = useEnrolledDevices(tokenId);
  const action = useDeviceAction();
  const canManage = useCan('devices.manage');
  const items = devices.data?.items ?? [];

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">Devices registered with this token</h3>
        <Button
          variant="outline"
          size="sm"
          icon={<RefreshCw className={cn('size-3.5', devices.isFetching && 'animate-spin')} />}
          onClick={() => void devices.refetch()}
        >
          Refresh
        </Button>
      </div>
      {devices.isError ? (
        <ErrorState error={devices.error} onRetry={() => void devices.refetch()} />
      ) : items.length === 0 ? (
        <div className="flex items-center gap-2 rounded-md border border-dashed border-border px-3 py-3 text-sm text-muted">
          <Loader2 className="size-4 animate-spin" aria-hidden />
          {devices.isPending
            ? 'Loading…'
            : 'Waiting for a device: run the install command on it. It appears here within a few seconds.'}
        </div>
      ) : (
        <ul className="divide-y divide-border rounded-md border border-border">
          {items.map((d) => {
            const st = deviceState(d);
            const Icon = st.icon;
            return (
              <li key={d.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2 text-sm">
                <Icon
                  className={cn(
                    'size-4 shrink-0',
                    st.tone === 'green' && 'text-emerald-600',
                    st.tone === 'yellow' && 'text-amber-600',
                    (st.tone === 'gray' || st.tone === 'red') && 'text-muted',
                  )}
                  aria-hidden
                />
                <Link to={`/devices/${d.id}`} className="font-medium hover:underline">
                  {d.name}
                </Link>
                <Badge tone={st.tone}>{st.label}</Badge>
                {d.capabilities.includes('exit_node') && <Badge tone="blue">exit node</Badge>}
                <span className="ml-auto text-xs text-muted">
                  {d.last_seen_at ? (
                    <>
                      seen <RelativeTime value={d.last_seen_at} />
                    </>
                  ) : (
                    <>
                      registered <RelativeTime value={d.created_at} />
                    </>
                  )}
                </span>
                {d.status === 'pending' && canManage && (
                  <Button
                    size="sm"
                    loading={action.isPending && action.variables?.id === d.id}
                    onClick={() =>
                      action.mutate(
                        { id: d.id, action: 'approve' },
                        {
                          onSuccess: () => {
                            toast.success(`${d.name} approved`);
                            void devices.refetch();
                          },
                        },
                      )
                    }
                  >
                    Approve
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
