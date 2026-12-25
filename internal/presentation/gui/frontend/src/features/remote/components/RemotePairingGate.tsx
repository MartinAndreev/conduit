import { useEffect, useState } from 'react';
import { KeyRound, Loader2, ShieldCheck } from 'lucide-react';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';

export interface RemotePairingGateProps {
  machineName?: string;
  onPaired: () => void;
}

/**
 * Mobile-friendly (360px+) pairing gate rendered when opening the Conduit PWA
 * over Tailscale without an active remote device session cookie.
 */
export function RemotePairingGate({ machineName, onPaired }: RemotePairingGateProps) {
  const [token, setToken] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const submitToken = async (raw: string) => {
    const clean = raw.trim();
    if (!clean) {
      setError('Paste the pairing token from Conduit Desktop Settings.');
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const resp = await fetch('/api/v1/remote/pair', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token: clean }),
      });
      if (!resp.ok) {
        let msg = `Authentication failed (${resp.status})`;
        try {
          const data = await resp.json();
          if (data?.error?.message) msg = data.error.message;
        } catch {
          // ignore
        }
        throw new Error(msg);
      }
      onPaired();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  // Auto-pair when opened via a one-click `#pair=<token>` link, immediately
  // stripping the token from the URL bar so it never stays in browser history.
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const hash = window.location.hash;
    if (hash.startsWith('#pair=')) {
      const extracted = decodeURIComponent(hash.slice('#pair='.length));
      window.history.replaceState(null, '', window.location.pathname + window.location.search);
      if (extracted) {
        setToken(extracted);
        void submitToken(extracted);
      }
    }
  }, []);

  return (
    <div className="flex min-h-screen w-full items-center justify-center bg-background p-4 text-foreground">
      <div className="w-full max-w-sm rounded-2xl border border-border bg-card p-5 shadow-xl space-y-4">
        <div className="flex items-center gap-2.5">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-violet-500/15 text-violet-400">
            <ShieldCheck className="h-5 w-5" />
          </div>
          <div className="min-w-0">
            <h1 className="text-sm font-semibold truncate">Conduit Remote PWA</h1>
            <p className="text-[11px] text-muted-foreground truncate">
              {machineName ? `Pairing with ${machineName}` : 'Tailscale device authentication required'}
            </p>
          </div>
        </div>

        {error && (
          <div className="rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            {error}
          </div>
        )}

        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            void submitToken(token);
          }}
        >
          <div className="space-y-1.5">
            <label htmlFor="remote-device-token" className="text-[11px] font-medium text-muted-foreground">
              Device Pairing Token
            </label>
            <Input
              id="remote-device-token"
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder="cnd_rem_..."
              autoComplete="off"
              className="h-10 font-mono text-xs"
            />
          </div>
          <Button type="submit" className="w-full h-10" disabled={submitting}>
            {submitting ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <KeyRound className="h-4 w-4" />
            )}
            <span>Pair & Connect</span>
          </Button>
        </form>

        <p className="text-[11px] leading-relaxed text-muted-foreground">
          Generate a pairing link or token in Conduit Desktop under{' '}
          <span className="text-foreground font-medium">Settings → Remote / Tailscale</span>.
        </p>
      </div>
    </div>
  );
}
