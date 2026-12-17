import { useEffect, useRef, useState } from 'react';
import { Eye, EyeOff, RefreshCw, Trash2, X } from 'lucide-react';
import { AdminProduct, AdminSessionExpired, api, message } from '@/lib/api';

const labels = { available: '可售', reserved: '锁定', delivered: '已发' };
type Card = { id: string; masked: string; status: keyof typeof labels; order_id: string };
type Page = { cards: Card[]; more: boolean };
type Props = {
  product: AdminProduct;
  close: () => void;
  expired: () => void;
  refreshStock: () => Promise<void>;
};

export function CardDialog({ product, close, expired, refreshStock }: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [page, setPage] = useState(1);
  const [data, setData] = useState<Page | null>(null);
  const [visible, setVisible] = useState<{id: string; code: string} | null>(null);
  const [target, setTarget] = useState<Card | null>(null);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  const [notice, setNotice] = useState('');

  useEffect(() => {
    const node = dialog.current!;
    const overflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    node.showModal();
    return () => { node.close(); document.body.style.overflow = overflow; };
  }, []);

  useEffect(() => {
    const request = new AbortController();
    const query = new URLSearchParams({ product_id: product.id, page: String(page) });
    setData(null);
    setVisible(null);
    setError('');
    api<Page>('/api/admin/cards?' + query, undefined, undefined, request.signal).then(result => {
      if (request.signal.aborted) return;
      if (!result.cards.length && page > 1) setPage(page - 1);
      else setData(result);
    }).catch(e => {
      if (request.signal.aborted) return;
      if (e instanceof AdminSessionExpired) expired();
      else setError(message(e));
    });
    return () => request.abort();
  }, [product.id, page, revision, expired]);

  async function perform(card: Card, action: 'reveal' | 'delete') {
    setError('');
    setNotice('');
    setVisible(null);
    setPending(true);
    try {
      const path = '/api/admin/cards/' + card.id + '/' + action;
      const body = { product_id: product.id };
      if (action === 'reveal') {
        const result = await api<{code: string}>(path, body);
        setVisible({id: card.id, code: result.code});
      } else {
        await api(path, body);
        setNotice('已删除兑换码 #' + card.id);
        setTarget(null);
        if (data?.cards.length === 1 && page > 1) setPage(page - 1);
        else setRevision(n => n + 1);
        await refreshStock();
      }
    } catch (e) {
      if (e instanceof AdminSessionExpired) expired();
      else setError(message(e));
      setTarget(null);
    } finally {
      setPending(false);
    }
  }

  function dismiss() {
    if (pending) return;
    if (target) setTarget(null);
    else close();
  }

  return <dialog ref={dialog} className="checkout-dialog card-dialog" aria-labelledby="cards-title"
    onCancel={e => { e.preventDefault(); dismiss(); }} onClick={e => { if (e.target === e.currentTarget) dismiss(); }}>
    <section>
      <div className="checkout-heading">
        <div><h2 id="cards-title">{target ? '确认删除兑换码？' : '兑换码明细'}</h2>
          <p>{product.name} · {product.id}</p></div>
        <button className="checkout-close" aria-label="关闭" disabled={pending} onClick={dismiss}><X size={18}/></button>
      </div>
      {target ? <>
        <p>将永久删除 #{target.id}（{target.masked}），可售库存将减少 1 张。此操作无法撤销。</p>
        <div className="card-actions">
          <button className="button secondary" disabled={pending} onClick={dismiss}>取消</button>
          <button className="button card-remove" disabled={pending} onClick={() => void perform(target, 'delete')}>确认删除</button>
        </div>
      </> : <>
        <div className="card-toolbar">
          <span>仅可删除未分配给订单的兑换码</span>
          <button className="text-button" disabled={pending || (!data && !error)} onClick={() => { setNotice(''); setRevision(n => n + 1); }}><RefreshCw size={14}/>刷新</button>
        </div>
        {notice && <p role="status">{notice}</p>}
        {error && <p role="alert" className="danger">{error}</p>}
        {!data && !error && <p role="status">正在加载兑换码…</p>}
        {data && !data.cards.length && <div className="empty-state">该商品暂无兑换码</div>}
        {data && data.cards.length > 0 && <>
          <ul className="card-list" key={page}>
            {data.cards.map(card => {
              const shown = visible?.id === card.id;
              return <li key={card.id}>
                <div>
                  <code>{shown ? visible.code : card.masked}</code>
                  <small>#{card.id}{card.order_id && ' · 订单 ' + card.order_id}</small>
                </div>
                <span className={'badge ' + (card.status === 'reserved' ? 'review' : card.status === 'available' ? 'confirmed' : '')}>{labels[card.status]}</span>
                <button aria-label={(shown ? '隐藏' : '查看') + '兑换码 #' + card.id} disabled={pending}
                  onClick={() => shown ? setVisible(null) : void perform(card, 'reveal')}>
                  {shown ? <EyeOff size={17}/> : <Eye size={17}/>}
                </button>
                <button aria-label={'删除兑换码 #' + card.id} className="danger" disabled={pending || card.status !== 'available'}
                  onClick={() => { setVisible(null); setTarget(card); }}><Trash2 size={16}/></button>
              </li>;
            })}
          </ul>
          <div className="card-pages">
            <button className="text-button" disabled={pending || page === 1} onClick={() => setPage(page - 1)}>上一页</button>
            <span>第 {page} 页</span>
            <button className="text-button" disabled={pending || !data.more} onClick={() => setPage(page + 1)}>下一页</button>
          </div>
        </>}
      </>}
    </section>
  </dialog>;
}
