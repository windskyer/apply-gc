import { useEffect, useRef, useState } from 'react';
import { ArrowUp, MessageCircle, Minus } from 'lucide-react';

const topics = [
  [/预约|缺货|补货|到货/, '预约'],
  [/地区|美区|国区|适用|国家/, '地区'],
  [/查单|订单|找回|邮箱|验证码/, '订单'],
  [/付款|支付|发卡|多久|兑换码|没收到/, '付款'],
] as const;

function answer(question: string, faq: string[][]) {
  const topic = topics.find(([pattern]) => pattern.test(question))?.[1];
  return faq.find(([q]) => q === question)?.[1]
    ?? (topic && faq.find(([q]) => q.includes(topic))?.[1])
    ?? '我暂时无法回答这个问题。可以点选下方的常见问题，或到「查询订单」查看订单进度。';
}

export function ShopChat({ faq }: { faq: string[][] }) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState('');
  const [history, setHistory] = useState<string[][]>([]);
  const trigger = useRef<HTMLButtonElement>(null);
  const log = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (open && log.current) log.current.scrollTop = log.current.scrollHeight;
  }, [history, open]);

  function close() {
    setOpen(false);
    requestAnimationFrame(() => trigger.current?.focus());
  }

  function send(question: string) {
    setHistory(previous => [...previous, [question, answer(question, faq)]]);
  }

  if (!open) return (
    <button ref={trigger} className="chat-tab" aria-label="打开购物助手" onClick={() => setOpen(true)}>
      <MessageCircle size={21}/>咨询
    </button>
  );

  return (
    <section className="shop-chat" aria-label="购物助手" onKeyDown={event => {
      if (event.key === 'Escape') close();
    }}>
      <header>
        <MessageCircle size={21}/><strong>购物助手</strong><small>自动回复</small>
        <button aria-label="收起聊天" onClick={close}><Minus size={20}/></button>
      </header>
      <div ref={log} className="chat-log" role="log" aria-label="对话记录">
        <p>你好！想了解哪方面的购买信息？请勿发送验证码或兑换码。</p>
        {history.map(([question, reply], index) => (
          <div key={index}><p className="chat-question">{question}</p><p>{reply}</p></div>
        ))}
      </div>
      <div className="chat-options">
        {faq.map(([question]) => <button key={question} onClick={() => send(question)}>{question}</button>)}
      </div>
      <form onSubmit={event => {
        event.preventDefault();
        if (!draft.trim()) return;
        send(draft.trim());
        setDraft('');
      }}>
        <input autoFocus aria-label="输入问题" placeholder="输入购买问题…" maxLength={300}
          value={draft} onChange={event => setDraft(event.target.value)}/>
        <button aria-label="发送" disabled={!draft.trim()}><ArrowUp size={19}/></button>
      </form>
    </section>
  );
}
