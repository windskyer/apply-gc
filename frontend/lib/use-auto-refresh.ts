import { useEffect, useEffectEvent } from 'react';

export function useAutoRefresh(enabled: boolean, interval: number, refresh: (signal: AbortSignal) => Promise<void>) {
  const tick = useEffectEvent(refresh);
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      try {
        if (!document.hidden) await tick(controller.signal);
      } finally {
        if (!controller.signal.aborted) timer = setTimeout(poll, interval);
      }
    }
    timer = setTimeout(poll, interval);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [enabled, interval]);
}
