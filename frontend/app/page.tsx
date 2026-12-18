'use client';
import dynamic from 'next/dynamic';
import { useAutoRefresh } from '@/lib/use-auto-refresh';
import { useCallback, useEffect, useRef, useState } from 'react';
import { Bell, ArrowLeft, ArrowRight, Check, ReceiptText, ChevronDown, CreditCard, Gift, Mail, PackageCheck, RefreshCw, Search, ShieldCheck, Sparkles, X } from 'lucide-react';
import { ShareButton } from '@/components/share';
import { Brand, Footer } from '@/components/brand';
import { refundLabel, refundBlocked, Access, Order, Product, api, date, deliveryStatus, message, money, status } from '@/lib/api';

function AppleMark({ size = 35 }: { size?: number }) {
  return <img className="apple-mark" src="/apple-gift.svg" width={Math.round(size * 0.8)} height={size} alt=""/>;
}

const Admin = dynamic(() => import('./admin/admin-console'), {
  loading: () => <main className="admin-login" role="status">正在加载工作台…</main>,
});

export default function Home() {
  const [admin, setAdmin] = useState(false);
  useEffect(() => {
    function syncHash() {
      setAdmin(window.location.hash === '#admin');
    }
    syncHash();
    window.addEventListener('hashchange', syncHash);
    return () => window.removeEventListener('hashchange', syncHash);
  }, []);

  useEffect(() => {
    if (admin) {
      window.scrollTo({ top: 0, behavior: 'instant' });
    } else if (location.hash === '#shop' || location.hash === '#lookup') {
      document.getElementById(location.hash.slice(1))?.scrollIntoView({ behavior: 'instant' });
    }
  }, [admin]);

  return admin ? <Admin/> : <Store/>;
}

function duration(seconds: number) {
  return [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .slice(seconds >= 3600 ? 0 : 1).map(n => String(n).padStart(2, '0')).join(':');
}

function Store() {
  const [products, setProducts] = useState<Product[]>([]), [loading, setLoading] = useState(true), [productError, setProductError] = useState('');
  const [selected, setSelected] = useState(''), [email, setEmail] = useState(''), [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(''), [notice, setNotice] = useState(''), [current, setCurrent] = useState<Access | null>(null), [order, setOrder] = useState<Order | null>(null);
  const [lookupEmail, setLookupEmail] = useState(''), [code, setCode] = useState(''), [found, setFound] = useState<Access[] | null>(null), [cooldown, setCooldown] = useState(0);
  const checkoutRef = useRef<HTMLDialogElement>(null);
  const accessRef = useRef<string | null>(null);
  const resultsRef = useRef<HTMLDialogElement>(null);
  const refundRef = useRef<HTMLDialogElement>(null);
  const [refundReason, setRefundReason] = useState('');
  const orderDialogRef = useRef<HTMLDialogElement>(null);
  const [qrFailed, setQrFailed] = useState(false);
  const [now, setNow] = useState(() => Date.now());
  const deadline = order && ['pending', 'review'].includes(order.payment_status)
    ? Date.parse(order.expires_at) + (order.payment_status === 'review' ? 86400000 : 0) : 0;
  const remaining = Math.max(0, Math.ceil((deadline - now) / 1000));
  const counting = remaining > 0;
  const ticking = counting || !!(order?.payment_status === 'review' && order.review_started_at);
  const urgency = !counting || remaining > 300 ? '' : remaining > 60 ? 'soon' : 'urgent';
  const [showWarning, setShowWarning] = useState(false);
  useEffect(() => {
    setShowWarning(urgency === 'urgent');
    if (urgency !== 'urgent') return;
    const timer = window.setTimeout(() => setShowWarning(false), 5000);
    return () => window.clearTimeout(timer);
  }, [urgency, deadline, order?.id]);
  useEffect(() => {
    if (!ticking) return;
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [deadline, ticking]);
  const countdown = duration(remaining);
  const waited = order?.payment_status === 'review' && order.review_started_at
    ? Math.max(0, Math.floor((now - Date.parse(order.review_started_at)) / 1000)) : null;
  const reservable = products.filter(p => p.stock === 0 && p.can_reserve);
  const loadingStock = loading && products.length === 0;
  const available = products.filter(p => p.stock > 0);
  const hasStock = available.length > 0;
  const canReserve = reservable.length > 0;
  const mixed = hasStock && canReserve;
  const headline = mixed ? '现货可购，缺货可预约' : hasStock ? '现货可购' : canReserve ? '缺货可免费预约' : products.length ? '正在补货中' : '美区数字兑换码';
  function faceOptions(items: Product[], reserve: boolean) {
    return <div className="reserve-options">{items.map(p =>
      <button key={p.id} className={reserve && mixed ? 'button reserve-secondary' : 'button primary'}
        aria-haspopup="dialog" aria-label={`${reserve ? '预约补货' : '立即购买'} ${p.name}`} onClick={() => selectProduct(p.id)}>
        ${p.face_usd} <ArrowRight size={15}/>
      </button>)}</div>;
  }
  const handledGift = useRef(false);
  useEffect(() => {
    if (handledGift.current || loading || productError) return;
    handledGift.current = true;
    const gift = new URLSearchParams(location.search).get('gift');
    if (!gift || location.hash) return;
    const item = products.find(p => p.id === gift);
    document.getElementById('shop')?.scrollIntoView({behavior: 'instant'});
    if (item && (item.stock > 0 || item.can_reserve)) selectProduct(item.id);
  }, [products, loading, productError]);
  const reservationsEnabled = products.some(p => p.can_reserve);
  function selectProduct(id: string) {
    setReserved(false);
    setSelected(id);
    setAgreed(false);
    setNotice('');
  }
  const [reserved, setReserved] = useState(false);
  const active = products.find(p => p.id === selected);
  const loadProducts = useCallback(async () => { setLoading(true); setProductError(''); try { setProducts(await api<Product[]>('/api/products')); } catch (e) { setProductError(message(e)); } finally { setLoading(false); } }, []);
  useEffect(() => { if (location.hash !== '#admin') void loadProducts(); }, [loadProducts]);
  useEffect(() => {
    // Remove credentials persisted by older versions on shared browsers.
    try { localStorage.removeItem('gc-order'); } catch { /* Storage may be unavailable. */ }
  }, []);
  const refresh = useCallback(async (access: Access, signal?: AbortSignal) => { try { const value = await api<Order>(`/api/orders/${encodeURIComponent(access.id)}`, undefined, access.access_token, signal); if (!signal?.aborted && accessRef.current === access.id) { setNow(Date.now()); setOrder(value); } } catch (e) { if (!signal?.aborted && accessRef.current === access.id) setNotice(message(e)); } }, []);
  useEffect(() => { if (current) void refresh(current); }, [current, refresh]);
  useAutoRefresh(!current && !selected && !busy && !loading, 8000, async signal => {
    try {
      const rows = await api<Product[]>('/api/products', undefined, undefined, signal);
      if (!signal.aborted) {
        setProducts(rows);
        setProductError('');
      }
    } catch (e) {
      if (!signal.aborted && !products.length) setProductError(message(e));
    }
  });
  useAutoRefresh(!!current && !busy, 5000, async signal => {
    if (current) await refresh(current, signal);
  });
  useEffect(() => { if (!cooldown) return; const id = setTimeout(() => setCooldown(cooldown - 1), 1000); return () => clearTimeout(id); }, [cooldown]);
  useEffect(() => {
    const dialog = checkoutRef.current;
    if (!selected || !dialog) return;
    const previousOverflow = document.body.style.overflow;
    dialog.showModal();
    document.body.style.overflow = 'hidden';
    return () => { dialog.close(); document.body.style.overflow = previousOverflow; };
  }, [selected]);
  useEffect(() => {
    const dialog = orderDialogRef.current;
    if (!current || !dialog) return;
    const previousOverflow = document.body.style.overflow;
    dialog.showModal();
    document.body.style.overflow = 'hidden';
    return () => { dialog.close(); document.body.style.overflow = previousOverflow; };
  }, [current]);
  useEffect(() => {
    const dialog = resultsRef.current;
    if (!found || !dialog) return;
    const previousOverflow = document.body.style.overflow;
    dialog.showModal();
    document.body.style.overflow = 'hidden';
    return () => { dialog.close(); document.body.style.overflow = previousOverflow; };
  }, [found]);
  function closeResults() {
    setFound(null);
    setLookupEmail('');
    setCode('');
  }
  function closeOrder() { if (busy === 'paid') return; accessRef.current = null; setCurrent(null); setOrder(null); if (!found) closeResults(); setEmail(''); setNotice(''); }
  async function run(key: string, action: () => Promise<void>) { setBusy(key); setNotice(''); try { await action(); } catch (e) { setNotice(message(e)); } finally { setBusy(''); } }
  function open(access: Access) { accessRef.current = access.id; setOrder(null); setQrFailed(false); setNotice(''); setCurrent(access); setCode(''); }
  const delivered = !!order?.cards?.length;
  const frozen = refundBlocked(order?.refund_status || "");
  const compact = frozen || delivered || order?.payment_status === 'review';
  const refreshButton = <button className="button secondary" disabled={!!busy} onClick={() => current && void run('refresh', () => refresh(current))}><RefreshCw size={15}/>刷新状态</button>;
  const lookupNote = <p className="field-note">关闭窗口后，可使用购买邮箱接收验证码，再次查询订单。</p>;
  return <><header className="store-header"><Brand/><nav>
      <a href="#shop">选购礼品卡</a><a href="#lookup">查询订单</a><ShareButton/><a className="nav-pill" href="#guide">购买指南 <ArrowRight size={15}/></a></nav></header>
    <main className="store-main"><section className="hero"><div className="hero-copy">
      <div className="eyebrow"><span/> APPLE GIFT CARD · US</div>
      <h1 className={mixed ? 'reserve-headline mixed-headline' : 'reserve-headline'}>Apple 美区礼品卡<br/>
        {loadingStock ? <span className="stock-skeleton stock-title" aria-hidden="true"/> : <span className="serif-word">{headline}</span>}
      </h1>
      {loadingStock ? <p role="status" aria-label="正在加载可选面额"><span className="stock-skeleton"/><br/><span className="stock-skeleton"/></p>
        : hasStock ? <p>微信扫码付款，人工核实后发卡。<br/>{canReserve ? '缺货面额可免费预约，到货后邮件通知。' : '选择现货面额，付款后可在订单中查看兑换码。'}</p>
        : canReserve ? <p>选好面额，留下邮箱，无需预付。<br/>补货进度和到货通知会发到你的邮箱。</p>
        : <p>{productError || '暂时没有可选面额，请稍后再来看看。'}</p>}
      {loadingStock || hasStock || canReserve ? <div className="reserve-picker" aria-busy={loadingStock}>
        {loadingStock && <div aria-hidden="true">
          <div className="reserve-label"><span className="stock-skeleton"/></div>
          <div className="reserve-options">{Array.from({length:6}, (_,i) =>
            <span key={i} className="button reserve-placeholder">{i < 4 ? '$00' : '$000'} <ArrowRight size={15}/></span>)}</div>
        </div>}
        {hasStock && <div>
          <div className="reserve-label"><Gift size={16}/>现货面额 · 立即选购</div>
          {faceOptions(available,false)}
        </div>}
        {canReserve && <div id="reserve">
          <div className="reserve-label"><Bell size={16}/>{mixed ? '缺货面额 · 免费预约' : '选择预约面额'}</div>
          {faceOptions(reservable,true)}
        </div>}
        <a className="text-button" href="#shop">查看全部礼品卡 <ArrowRight size={14}/></a>
      </div> : productError && <button className="button secondary" onClick={loadProducts}>重新加载</button>}
      <div className="hero-note"><ShieldCheck size={16}/> 兑换码交付 <i/> 微信付款 <i/> 人工核实</div></div><div className="card-scene" aria-label="Apple 美区礼品卡示意"><div className="orbit orbit-one"/><div className="orbit orbit-two"/><div className="floating-tag">{loadingStock ? <span className="stock-skeleton"/> : canReserve && !hasStock ? <><Bell size={16}/> 到货邮件提醒</> : <><Sparkles size={16}/> 美区数字礼品卡</>}</div><div className="gift-card"><div className="card-top"><span>Apple Gift Card</span></div><div className="card-art"><AppleMark size={96}/><span>更多灵感，<br/>即刻开启。</span></div><div className="card-bottom"><span>UNITED STATES</span><span>US · USD</span></div></div><div className="scene-caption"><span className="tiny-dot"/> 美区专用 · 数字兑换码</div></div></section>
    <section className="trust-strip"><div><ShieldCheck/><span><b>安全交付</b><small>核实到账后交付兑换码</small></span></div><div><CreditCard/><span><b>微信支付</b><small>按订单金额扫码付款</small></span></div><div><Mail/><span><b>邮箱查单</b><small>验证码验证，随时查看</small></span></div><div><PackageCheck/><span><b>订单可追踪</b><small>付款与发卡状态清晰可见</small></span></div></section>
    <section id="shop" className="shop-section"><div className="section-heading"><div><div className="eyebrow">CHOOSE YOUR GIFT</div><h2>心意，不止一种面额。</h2></div><span className="region">🇺🇸 美国地区 · USD</span></div><div className="shop-layout"><div><div className="product-grid" aria-label="礼品卡面额" aria-busy={loading}>{loading && products.length === 0 ? <><p className="product-loading" role="status">正在加载礼品卡…</p>{[1,2,3,4,5,6].map(n => <div key={n} className="product-skeleton" aria-hidden="true"><AppleMark/><span className="skeleton-face"/><span className="skeleton-name"/><span className="skeleton-price"/></div>)}</> : productError && products.length === 0 ? <div className="empty-state"><AppleMark size={42}/><h3>商品暂时无法加载</h3><p>{productError}</p><button className="button secondary" onClick={loadProducts}>重新加载</button></div> : products.length === 0 ? <div className="empty-state"><AppleMark size={42}/><h3>好礼正在准备中</h3><p>商品上架后会在这里展示，请稍后再来看看。</p></div> : products.map(p => <button key={p.id} className={`product-card ${selected === p.id ? 'selected' : ''}`} disabled={p.stock === 0 && !p.can_reserve} data-restock={p.stock === 0} onClick={() => selectProduct(p.id)} aria-haspopup="dialog"><span className="product-top"><AppleMark/><span className="stock">{p.stock > 0 ? `库存 ${p.stock} 张` : '补货中'}</span></span><span className="face"><small>$</small>{p.face_usd}</span><span className="product-name">{p.name}</span><span className="product-bottom"><b>¥ {money(p.price_cents)}</b>{p.stock === 0 && p.can_reserve ? <span className="restock-link">免费预约 <ArrowRight size={14}/></span> : <span className="selection-dot">{selected === p.id && <Check size={13}/>}</span>}</span></button>)}</div><div className="info-note"><ShieldCheck size={18}/><p>本店为第三方独立商店。礼品卡仅适用于美国地区账户，购买前请确认账户地区和兑换条件。</p></div></div></div></section>
    {selected && <dialog ref={checkoutRef} className="checkout-dialog" aria-labelledby="checkout-title" onCancel={e => { e.preventDefault(); if (busy !== 'create') setSelected(''); }} onClick={e => { if (e.target === e.currentTarget && busy !== 'create') setSelected(''); }}><div className="checkout"><div className="checkout-heading"><h3 id="checkout-title">{active?.stock === 0 ? '预约补货' : '创建订单'}</h3><button type="button" className="checkout-close" aria-label="关闭窗口" disabled={busy === 'create'} onClick={() => setSelected('')}><X size={20}/></button></div><div className="selected-summary"><AppleMark size={32}/><div><b>{active?.name || '选择左侧礼品卡'}</b><small>{active ? `$${active.face_usd} · 美区数字礼品卡` : '挑选适合你的面额'}</small></div>{active && <ShareButton product={active}/>}</div>{active?.stock === 0 ? reserved ? <div className="restock-success">
  <Check size={28}/><h3 role="status">已登记补货需求</h3>
  <p>商家补货后可通过邮箱联系你。收到通知后，请回到商品页下单。</p>
  <button className="button primary full" onClick={() => setSelected('')}>完成</button>
</div> : <form onSubmit={e => {
  e.preventDefault();
  const data = new FormData(e.currentTarget);
  void run('create', async () => {
    await api('/api/restock', { product_id: active.id, email: data.get('email'), quantity: Number(data.get('quantity')) });
    setReserved(true);
  });
}}>
  <label>联系邮箱<input autoFocus type="email" name="email" autoComplete="email" required maxLength={254} placeholder="you@example.com"/></label>
  <label>需求数量（张）<input type="number" name="quantity" required min={1} max={99} defaultValue={1}/></label>
  <p className="restock-note">预约免费，不锁定库存或价格。邮箱和需求将通过 Telegram 发给商家，用于补货联系。同一邮箱每款商品 24 小时内仅登记首次提交。</p>
  <button className="button primary full" disabled={!!busy}>{busy === 'create' ? '正在提交…' : '提交预约'}</button>
  {notice && <p className="checkout-error" role="alert">{notice}</p>}
</form> : <form onSubmit={e => { e.preventDefault(); if (!active || !agreed || active.stock < 1) return; void run('create', async () => { const access = await api<Access>('/api/orders', { product_id: active.id, email, quantity: 1 }); setSelected(''); open(access); void loadProducts(); }); }}><label>接收邮箱<input autoFocus type="email" placeholder="you@example.com" required maxLength={254} value={email} onChange={e => setEmail(e.target.value)}/></label>{active && <p className="field-note">当前可售库存 {active.stock} 张，每单限购 1 张。</p>}<div className="total-line"><span>订单合计</span><b>{active ? `¥ ${money(active.price_cents)}` : '—'}</b></div><label className="checkbox-label"><input type="checkbox" required checked={agreed} onChange={e => setAgreed(e.target.checked)}/><span>我已确认适用地区，并了解付款后需商家人工核实到账。</span></label><button className="button primary full" disabled={!active || active.stock < 1 || !!busy || !agreed}>{busy === 'create' ? '正在创建订单…' : '创建订单'}<ArrowRight size={17}/></button>{active && active.stock < 1 && <p className="field-note">商品补货中，请选择其他面额。</p>}{notice && <p className="checkout-error" role="alert">{notice}</p>}<p className="secure-note"><ShieldCheck size={13}/> 订单创建后，请在 30 分钟内付款</p></form>}</div></dialog>}
    {!selected && !current && notice && <div className="notice" role="status">{notice}<button aria-label="关闭提示" onClick={() => setNotice('')}>×</button></div>}
    {current && <dialog ref={orderDialogRef} className="order-dialog" aria-labelledby="order-title" onCancel={e => { e.preventDefault(); closeOrder(); }} onClick={e => { if (e.target === e.currentTarget) closeOrder(); }}><section className="order-panel">
      {showWarning && urgency === 'urgent' && <div className="deadline-popup">
        <div role="alert">
          {order?.payment_status === 'pending' ? '付款将在 1 分钟内截止，已付款请及时通知商家。' : '库存预留将在 1 分钟内结束，付款仍会核实，请勿重复付款。'}
          <button type="button" aria-label="关闭到期提醒" onClick={() => setShowWarning(false)}><X size={16}/></button>
        </div>
      </div>}
      {notice && <p className="order-notice" role="status">{notice}</p>}{order ? <><div className={compact ? 'order-layout compact-order' : 'order-layout'}><div className="order-summary"><div className="checkout-heading"><div><div className="eyebrow">YOUR ORDER</div><h2 id="order-title">你的订单</h2>{found && <button type="button" className="text-button" disabled={busy === 'paid'} onClick={closeOrder}><ArrowLeft size={15}/>返回订单列表</button>}</div><button type="button" autoFocus className="checkout-close" aria-label="关闭订单详情" disabled={busy === 'paid'} onClick={closeOrder}><X size={20}/></button></div><span className={`badge order-status ${order.payment_status} ${urgency}`}>{
  frozen ? refundLabel(order.refund_status) : order.payment_status === 'pending' ? (counting ? '待付款' : '已过期') :
  order.payment_status === 'review' ? '付款待核实' :
  order.delivery_status === 'pending' ? status(order.payment_status) : deliveryStatus(order.delivery_status)
}{counting && order.payment_status === 'pending' && <span style={{fontVariantNumeric: 'tabular-nums'}}>　付款剩余 {countdown}</span>}</span><dl className="order-details"><dt>订单号</dt><dd>{order.id}</dd><dt>商品</dt><dd>{order.product} × {order.quantity}</dd><dt>接收邮箱</dt><dd>{order.email}</dd><dt>{delivered ? '实付金额' : '应付金额'}</dt><dd><strong>¥ {money(order.amount_cents)}</strong></dd> {frozen ? null : order.payment_status === 'review' ? <><dt>库存预留</dt><dd>{counting ? `剩余 ${countdown}` : '预留期已结束'}</dd></> : !delivered && <><dt>付款截止</dt><dd>{date(order.expires_at)}（北京时间）</dd></>}</dl>
 {order.refund_status === 'rejected' && <p className="refund-note">退款未通过 · {order.refund_decision}</p>}
 {order.refund_status === 'none' && ['review','confirmed'].includes(order.payment_status) && (
 found ? <details className="refund-note"><summary>申请全额退款</summary>
 <form className="stack-form" onSubmit={e=>{
 e.preventDefault();
 const data=new FormData(e.currentTarget);
 const reason=[data.get('category'),String(data.get('detail')).trim()].filter(Boolean).join(' · ');
 setRefundReason(reason);
 refundRef.current?.showModal();
 }}>
 <select aria-label="退款原因" name="category" required defaultValue=""><option value="" disabled>选择退款原因</option><option>购买有误</option><option>兑换码无法使用</option><option>等待时间过长</option><option>其他</option></select>
 <input name="detail" aria-label="补充说明" maxLength={270} placeholder="补充说明（请勿填写卡密）"/>
 <button disabled={!!busy} aria-haspopup="dialog" className="button secondary">核对退款申请 ¥{money(order.amount_cents)}</button>
 </form>
 <dialog ref={refundRef} onCancel={e => e.stopPropagation()} className="checkout-dialog refund-dialog" aria-labelledby="refund-title"
   aria-describedby="refund-warning" onClick={e => {
     if (e.target === e.currentTarget) e.currentTarget.close();
   }}>
   <div className="refund-content">
     <h3 id="refund-title">确认申请全额退款？</h3>
     <dl>
       <dt>申请金额</dt><dd><strong>¥ {money(order.amount_cents)}</strong></dd>
       <dt>订单号</dt><dd>{order.id}</dd>
       <dt>退款原因</dt><dd>{refundReason}</dd>
     </dl>
     <p id="refund-warning"><b>每笔订单只能申请一次。</b><br/>审核期间将暂停发卡，你也将暂时无法查看兑换码。</p>
     <div className="refund-actions">
       <button type="button" className="button secondary" onClick={() => refundRef.current?.close()}>返回修改</button>
       <button type="button" className="button primary" disabled={!!busy} onClick={() => {
         refundRef.current?.close();
         void run('refund', async () => {
           await api('/api/orders/'+current.id+'/refund', {reason: refundReason}, current.access_token);
           await refresh(current);
         });
       }}>确认提交申请</button>
     </div>
   </div>
 </dialog></details> : <p className="refund-note">如需退款，请通过「查询订单」验证购买邮箱后申请。</p>)}
 {!compact && <>{refreshButton}{lookupNote}</>}</div><div className="payment-box">{frozen ? <><h3>{refundLabel(order.refund_status)}</h3><p>{order.refund_status==='refunded'?'请核对微信账单。':'已暂停发卡和兑换码查看，请勿重复付款。'}</p>{refreshButton}</> : order.payment_status === 'pending' && counting ? <><h3>微信扫码付款</h3>{!qrFailed && /^\/qr\/[A-Za-z0-9_-]+\.(jpg|jpeg|png|webp)$/.test(order.payment_qr) ? <img className="payment-qr" onError={() => setQrFailed(true)} src={order.payment_qr} alt="此订单的微信收款码"/> : <p>收款码暂不可用，请联系商家。</p>}<p>付款金额 ¥ {money(order.amount_cents)}<br/>付款时请备注以下订单号，核实后发卡。</p><div className="payment-order-number"><span>订单号 / 付款备注</span><code>{order.id}</code><button type="button" className="button secondary" disabled={!!busy} onClick={() => void run('copy-order', async () => { await navigator.clipboard.writeText(order.id); setNotice('订单号已复制，可粘贴到付款备注'); })}>{busy === 'copy-order' ? '正在复制…' : '复制订单号'}</button></div><button className="button primary" disabled={!!busy} onClick={() => current && void run('paid', async () => { await api(`/api/orders/${encodeURIComponent(current.id)}/paid-notice`, {}, current.access_token); await refresh(current); })}>{busy === 'paid' ? '正在提交…' : '我已付款，通知商家'}</button></> : order.cards?.length ? <><PackageCheck size={30}/><h3>兑换码已交付</h3>{order.cards.map((card, i) => <div className="code-row" key={i}><code>{card}</code><button className="text-button" onClick={() => void run('copy', async () => { await navigator.clipboard.writeText(card); setNotice('兑换码已复制'); })}>复制</button></div>)}{refreshButton}</> : order.payment_status === 'review' ? <div className="review-wait">
  <h3>付款核实中</h3>
  {waited !== null && <div className="elapsed">已等待 <strong>{duration(waited)}</strong></div>}
  {!counting || (waited !== null && waited >= 900)
    ? <p role="status">核实时间已超过预期，请提供订单号联系商家协助处理。</p>
    : <><p>预计 5～15 分钟内核实并发卡。</p>
      {waited !== null && waited >= 300 && <p role="status">核实时间较长，请耐心等待。</p>}</>}
  <p>确认到账后可在此查看兑换码。{order.mail_enabled && '兑换码也会发送至接收邮箱。'}请勿重复付款。</p>
  {refreshButton}
</div> : <><PackageCheck size={32}/><h3>{status(order.payment_status === 'pending' ? 'expired' : order.payment_status)}</h3><p>如有疑问，请联系商家核对订单。</p></>}</div></div>{compact && lookupNote}</> : <><div className="checkout-heading"><div><div className="eyebrow">YOUR ORDER</div><h2 id="order-title">你的订单</h2>{found && <button type="button" className="text-button" disabled={busy === 'paid'} onClick={closeOrder}><ArrowLeft size={15}/>返回订单列表</button>}</div><button type="button" autoFocus className="checkout-close" aria-label="关闭订单详情" disabled={busy === 'paid'} onClick={closeOrder}><X size={20}/></button></div><div className="order-loading" role="status">{notice ? <><p>暂时无法加载订单</p><button className="button secondary" disabled={!!busy} onClick={() => void run('refresh', () => refresh(current))}><RefreshCw size={15}/>重新加载</button></> : <><RefreshCw className="spin" size={24}/><p>正在加载订单…</p></>}</div></>}</section></dialog>}
    <section id="guide" className="guide-section"><div className="section-heading"><div><div className="eyebrow">SIMPLE AS ONE, TWO, THREE</div><h2>三步，开启更多精彩。</h2></div></div><div className="steps">{[{icon: Gift, title:'选择面额', text:'选择礼品卡面额，填写接收邮箱，每单购买 1 张。'}, {icon: CreditCard,title:'扫码付款',text:'按订单金额微信付款，提交付款通知，等待商家人工核实。'}, {icon: PackageCheck,title:'获取兑换码',text:'核实到账后，在订单详情中查看兑换码，也可使用邮箱查单。'}].map((step,i) => <div key={step.title}><span className="step-num">0{i+1}</span><step.icon size={26}/><h3>{step.title}</h3><p>{step.text}</p></div>)}</div></section>
    <section id="lookup" className="lookup-section"><div><div className="eyebrow">FIND YOUR ORDER</div><h2>你的心意，有迹可循。</h2><p>输入购买邮箱并获取验证码。<br/>验证通过后，仅可查看该邮箱的订单。</p></div><form className="lookup-form" onSubmit={e => { e.preventDefault(); void run('verify', async () => { setFound(null); setFound(await api<Access[]>('/api/order-access/verify', { email: lookupEmail, code })); setCode(''); }); }}><label>购买邮箱<input type="email" required placeholder="you@example.com" value={lookupEmail} disabled={!!busy} onChange={e => { setLookupEmail(e.target.value); setFound(null); setCode(''); }}/></label><label>邮箱验证码<div className="input-action"><input required pattern="[0-9]{6}" inputMode="numeric" maxLength={6} placeholder="6 位数字验证码" value={code} disabled={!!busy} onChange={e => { setCode(e.target.value); setFound(null); }}/><button type="button" disabled={!!busy || cooldown > 0} onClick={() => { if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(lookupEmail)) { setNotice('请先填写有效的购买邮箱'); return; } void run('send', async () => { setFound(null); await api('/api/order-access/send-code', { email: lookupEmail }); setCooldown(60); setNotice('验证码已发送，请检查邮箱'); }); }}>{cooldown ? `${cooldown}s 后重发` : '发送验证码'}</button></div></label><button className="button dark full" disabled={!!busy}><Search size={17}/>{busy === 'verify' ? '正在查询…' : '验证并查询订单'}</button></form></section>
    {found && <dialog ref={resultsRef} className="checkout-dialog results-dialog" aria-labelledby="results-title"
      onCancel={e => { e.preventDefault(); closeResults(); }}
      onClick={e => { if (e.target === e.currentTarget) closeResults(); }}>
      <section>
        <header className="checkout-heading">
          <div>
            <div className="eyebrow">MY ORDERS</div>
            <h2 id="results-title">我的订单 <span>{found.length}</span></h2>
          </div>
          <button type="button" className="checkout-close" aria-label="关闭订单列表" onClick={closeResults}><X size={19}/></button>
        </header>
        {found.length ? <>
          <p className="results-caption">按下单时间从新到旧排列{found.length === 100 ? '，仅显示最近 100 笔' : ''}</p>
          <ul className="found-orders">
            {found.map(access => <li key={access.id}>
              <button type="button" onClick={() => open(access)}>
                <span className="result-icon"><ReceiptText size={18}/></span>
                <span className="result-id"><small>订单号</small>{access.id}</span>
                <span className="result-link">查看详情 <ArrowRight size={15}/></span>
              </button>
            </li>)}
          </ul>
        </> : <div className="results-empty"><ReceiptText size={32}/><p>该邮箱暂无订单</p></div>}
      </section>
    </dialog>}
    <section className="faq"><h2>购买前的小提醒</h2>{[...(reservationsEnabled ? [['如何预约缺货的礼品卡？','缺货时，点击首页的预约面额或商品卡片上的「免费预约」，填写邮箱和数量即可。预约不锁定库存或价格，收到到货邮件后请回商城下单。']] : []),['礼品卡适用于哪些地区？','本店销售 Apple 美国地区礼品卡，请在购买前核实你的账户地区及官方兑换条件。'],['付款后多久可以收到兑换码？','提交付款通知后预计 5～15 分钟内完成核实并发卡。超过 15 分钟请提供订单号联系商家，请勿重复付款。'],['如何找回我的订单？','在本页输入购买邮箱，获取并填写邮箱验证码，验证通过后查看该邮箱的订单。']].map(([q,a]) => <details key={q}><summary>{q}<ChevronDown size={17}/></summary><p>{a}</p></details>)}</section></main><Footer/></>;
}
