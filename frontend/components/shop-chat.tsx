import { useEffect, useRef, useState } from 'react';
import { ArrowUp, MessageCircle, Minus } from 'lucide-react';

import { api, message } from '@/lib/api';

type ChatMessage = { staff: boolean; body: string };

function session() {
  const key = 'gc-support';
  let token = sessionStorage.getItem(key);
  if (!token) {
    token = Array.from(crypto.getRandomValues(new Uint8Array(32)), n => n.toString(16).padStart(2, '0')).join('');
    sessionStorage.setItem(key, token);
  }
  return token;
}

export function ShopChat({ faq }: { faq: string[][] }) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState('');
  const [history, setHistory] = useState<ChatMessage[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [syncError, setSyncError] = useState('');
  const [unread, setUnread] = useState(false);
  const [started, setStarted] = useState(false);
  const [hint, setHint] = useState('');
  const lastReply = useRef('');
  const trigger = useRef<HTMLButtonElement>(null);
  const log = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (open && log.current) log.current.scrollTop = log.current.scrollHeight;
  }, [history, open]);

  function close() {
    setOpen(false);
    requestAnimationFrame(() => trigger.current?.focus());
  }

  useEffect(() => {
    if (busy || (!open && !started)) return;
    const controller = new AbortController();
    let timer: number;
    async function sync() {
      try {
        const messages = await api<ChatMessage[]>('/api/chat', undefined, session(), controller.signal);
        if (controller.signal.aborted) return;
        const replies = JSON.stringify(messages.filter(m => m.staff));
        if (!open && lastReply.current && lastReply.current !== replies) setUnread(true);
        lastReply.current = replies;
        setHistory(previous => JSON.stringify(previous) === JSON.stringify(messages) ? previous : messages);
        setSyncError('');
        if (messages.length) setStarted(true);
      } catch (e) {
        if (!controller.signal.aborted) setSyncError(message(e));
      }
      if (!controller.signal.aborted) timer = window.setTimeout(sync, open ? 3500 : 12000);
    }
    sync();
    return () => { controller.abort(); window.clearTimeout(timer); };
  }, [open, started, busy]);

  async function send() {
    if (busy || !draft.trim()) return;
    setBusy(true);
    setError('');
    try {
      const sent = await api<ChatMessage>('/api/chat', { body: draft.trim() }, session());
      setHistory(previous => [...previous, sent]);
      setStarted(true);
      setDraft('');
      setHint('');
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  }

  if (!open) return (
    <button ref={trigger} className="chat-tab" aria-label={unread ? "客服有新回复" : "打开人工客服"} onClick={() => { setOpen(true); setUnread(false); }}>
      <MessageCircle size={21}/>{unread ? "新回复" : "咨询"}
    </button>
  );

  return (
    <section className="shop-chat" aria-label="人工客服" onKeyDown={event => {
      if (event.key === 'Escape') close();
    }}>
      <header>
        <MessageCircle size={21}/><strong>人工客服</strong><small>Telegram</small>
        <button aria-label="收起聊天" onClick={close}><Minus size={20}/></button>
      </header>
      <div ref={log} className="chat-log" role="log" aria-label="对话记录">
        <p>你好！消息将通过 Telegram 发给人工客服。请保留此标签页等待回复，勿发送密码、验证码或兑换码。</p>
        {history.map((item, index) => (
          <p key={index} className={item.staff ? undefined : 'chat-question'}>{item.body}</p>
        ))}
      </div>
      <details className="chat-help">
        <summary>常见问题</summary>
        <div className="chat-options">
          {faq.map(([q, a]) => <button key={q} onClick={() => setHint(a)}>{q}</button>)}
          {hint && <p>{hint}</p>}
        </div>
      </details>
      {(error || syncError) && <p className="chat-error" role="alert">{error || syncError}</p>}
      <form onSubmit={event => { event.preventDefault(); send(); }}>
        <input autoFocus readOnly={busy} aria-label="输入问题" placeholder="输入购买问题…" maxLength={300}
          value={draft} onChange={event => setDraft(event.target.value)}/>
        <button aria-label="发送" disabled={busy || !draft.trim()}>{busy ? "…" : <ArrowUp size={19}/>}</button>
      </form>
    </section>
  );
}
