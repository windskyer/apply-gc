import { useEffect, useRef, type ReactNode } from 'react';

export function AdminDialog({ titleId, busy, close, children }: {
  titleId: string;
  busy: boolean;
  close: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return <dialog ref={ref} className="checkout-dialog admin-dialog" aria-labelledby={titleId}
    onCancel={event => { event.preventDefault(); if (!busy) close(); }}
    onClick={event => { if (!busy && event.target === event.currentTarget) close(); }}>
    {children}
  </dialog>;
}
