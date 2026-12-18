'use client';
import { useAutoRefresh } from '@/lib/use-auto-refresh';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Mail, Archive, ArrowLeft, Box, Check, ClipboardList, Eye, EyeOff, Gift, House, LayoutDashboard, LogOut, PackagePlus, RefreshCw, Search, ShieldCheck, Wallet, Upload, X } from 'lucide-react';
import { Refund, refundLabel, refundBlocked } from '@/lib/api';
import { Reservations } from './reservations';
import { AdminDialog } from './admin-dialog';
import { CardDialog } from './card-dialog';
import { ProductPicker } from './product-picker';
import { Brand } from '@/components/brand';
import { AdminOrder, AdminProduct, AdminSessionExpired, api, date, deliveryStatus, message, money, status } from '@/lib/api';
type Tab = 'refunds' | 'reservations' | 'orders' | 'products' | 'inventory' | 'stock';
const blank = { id: '', name: '', face_usd: '', price: '', payment_qr: '', active: true };
function OrderSummary({order}: {order: AdminOrder}) {
 return <div className="decision-summary">
   <strong>¥ {money(order.amount_cents)}</strong>
   <span>订单 {order.id}</span>
   <span>{order.email}</span>
 </div>;
}

function DeliveryState({ order }: { order: AdminOrder }) {
 const release = order.release_at;
 const [now, setNow] = useState(Date.now);
 const seconds = release ? Math.max(0, Math.ceil((Date.parse(release) - now) / 1000)) : 0;
 const ticking = seconds > 0;
 useEffect(() => {
  if (!ticking) return;
  const timer = window.setInterval(() => setNow(Date.now()), 1000);
  return () => window.clearInterval(timer);
 }, [ticking]);
 if (order.delivery_status !== 'pending' || release === undefined) {
  return <span className={`badge ${order.delivery_status}`}>{deliveryStatus(order.delivery_status)}</span>;
 }
 if (!release) return <span className="badge">兑换码已释放</span>;
 const left = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
  .slice(seconds >= 3600 ? 0 : 1).map(n => String(n).padStart(2, '0')).join(':');
 return <div className="card-hold">
  <span className={`badge ${seconds <= 60 ? 'rejected' : seconds <= 300 ? 'review' : 'pending'}`}>
   {ticking ? `锁定剩余 ${left}` : '已到期，等待释放'}
  </span>
  <small>预计释放（北京时间）</small>
  <time dateTime={release}>{date(release)}</time>
 </div>;
}

async function savePassword(id: string, password: string) {
 const Password = (window as Window & { PasswordCredential?: new (data: {id: string; password: string}) => Credential }).PasswordCredential;
 if (Password && navigator.credentials) await navigator.credentials.store(new Password({ id, password }));
}

function summarizeCodes(input: string) {
 const seen = new Map<string, number>();
 const rows = input.split('\n').flatMap((line, index) => {
  const code = line.replace(/\p{White_Space}/gu, '').replace(/[a-z]/g, letter => letter.toUpperCase());
  if (!code) return [];
  const valid = /^X[A-Z0-9]{15}$/.test(code);
  const first = seen.get(code);
  if (!first) seen.set(code, index + 1);
  const chars = Array.from(code);
  const suffix = chars.length >= 8 ? chars.slice(-4).join('') : '';
  return [{ code, valid, line: index + 1, first, length: chars.length, masked: '••••' + suffix }];
 });
 return { rows, invalid: rows.filter(row => !row.valid).length, unique: seen.size, duplicates: rows.length - seen.size };
}

export default function Admin() {
 const [reservationRefresh,refreshReservations]=useState(0);
 const qrFile = useRef<HTMLInputElement>(null);
 const [uploading, setUploading] = useState(false);
 const [username, setUsername] = useState('');
 const [loggedIn, setLoggedIn] = useState(false), [checking, setChecking] = useState(true);
 const [showPassword, setShowPassword] = useState(false);
 const [remember, setRemember] = useState(false), [credential, setCredential] = useState(''), [tab, setTab] = useState<Tab>('orders');
 const [decision, setDecision] = useState<{order: Refund; action: 'approved' | 'rejected' | 'refunded'; reference: string} | null>(null);
 const [reason, setReason] = useState('');
 const [refunds,setRefunds]=useState<Refund[]>([]);
 const [orders, setOrders] = useState<AdminOrder[]>([]), [products, setProducts] = useState<AdminProduct[]>([]), [product, setProduct] = useState(blank);
 const [busy, setBusy] = useState(false), [notice, setNotice] = useState(''), [query, setQuery] = useState(''), [filter, setFilter] = useState('all'), [inventoryProduct, setInventoryProduct] = useState(''), [codes, setCodes] = useState('');
 useEffect(() => {
  if (!loggedIn || !notice) return;
  const timeout = window.setTimeout(() => setNotice(''), 3000);
  return () => window.clearTimeout(timeout);
 }, [loggedIn, notice]);
 const [cardProduct, setCardProduct] = useState<AdminProduct | null>(null);
 const [deleteTarget, setDeleteTarget] = useState<AdminOrder | null>(null);
 const [review, setReview] = useState<{order: AdminOrder; action: 'mail' | 'confirm' | 'reject'} | null>(null);
 const [includeArchived, setIncludeArchived] = useState(false);
 async function load(signal?: AbortSignal, history = includeArchived) {
  const [rows, ps, rs] = await Promise.all([
   api<AdminOrder[]>(history ? '/api/admin/orders?include_archived=1' : '/api/admin/orders', undefined, undefined, signal),
   api<AdminProduct[]>('/api/admin/products', undefined, undefined, signal),
   api<Refund[]>('/api/admin/refunds',undefined,undefined,signal),
  ]);
  if (!signal?.aborted) {
   setOrders(rows); setRefunds(rs);
   setProducts(ps);
  }
 }
 useAutoRefresh(loggedIn && !busy && !review && !deleteTarget && !decision, 8000, async signal => {
  try {
   await load(signal);
  } catch (e) {
   if (signal.aborted) return;
   if (e instanceof AdminSessionExpired) resetAdmin();
   setNotice(message(e));
  }
 });
 async function run(action: () => Promise<void>) { setBusy(true); setNotice(''); try { await action(); } catch (e) { if (e instanceof AdminSessionExpired) resetAdmin(); setNotice(message(e)); } finally { setBusy(false); } }
 useEffect(() => {
  let active = true;
  async function restore() {
   try {
    const session = await api<{authenticated: boolean}>('/api/admin/session');
    if (active && session.authenticated) {
     await load();
     if (active) setLoggedIn(true);
    }
   } catch (e) {
    if (active) setNotice(message(e));
   } finally {
    if (active) setChecking(false);
   }
  }
  void restore();
  return () => { active = false; };
 }, []);
 function logout() {
  void run(async () => {
   await api('/api/admin/logout', {});
   resetAdmin();
  });
 }
 const resetAdmin = useCallback(() => { setDecision(null); setCardProduct(null); setLoggedIn(false); setIncludeArchived(false); setRemember(false); setTab('orders'); setQuery(''); setFilter('all'); setInventoryProduct(''); setCredential(''); setOrders([]); setProducts([]); setCodes(''); setProduct(blank); setReview(null); setDeleteTarget(null); setNotice(''); }, []);
 const visible = orders.filter(o => (filter === 'all' || o.payment_status === filter) && `${o.id} ${o.email}`.toLowerCase().includes(query.toLowerCase()));
 function uploadQR(file: File) {
  if (!['image/png', 'image/jpeg'].includes(file.type)) {
   setNotice('请选择 PNG 或 JPG 图片');
   return;
  }
  if (file.size > 1024 * 1024) {
   setNotice('图片不能超过 1 MB');
   return;
  }
  setUploading(true);
  void run(async () => {
   const { path } = await api<{path: string}>('/api/admin/payment-qr', file);
   setProduct(previous => ({...previous, payment_qr: path}));
   setNotice('收款码已上传，请核对预览并保存商品');
  }).finally(() => setUploading(false));
 }
 function editProduct(p: AdminProduct) { setProduct({id:p.id,name:p.name,face_usd:String(p.face_usd),price:(p.price_cents/100).toFixed(2),payment_qr:p.payment_qr,active:p.active}); setTab('products'); }
 const inventoryTotals = products.reduce((sum,p) => ({available:sum.available+p.stock,reserved:sum.reserved+p.reserved,delivered:sum.delivered+p.delivered,total:sum.total+p.total}),{available:0,reserved:0,delivered:0,total:0});
 const reviewCount = orders.filter(o => o.payment_status === 'review').length;
 const batch = useMemo(() => summarizeCodes(codes), [codes]);
 const canImport = batch.rows.length > 0 && batch.rows.length <= 1000 && !batch.invalid && !batch.duplicates;
 const selectedProduct = products.find(p => p.id === inventoryProduct);
 if (checking) return <main className="admin-login"><p role="status">正在检查登录状态…</p></main>;
 if (!loggedIn) return (
  <main className="admin-login">
   <section className="login-card">
    <div className="login-heading">
     <Brand/>
     <a className="login-home" href="/"><House size={16} aria-hidden="true"/>返回首页</a>
    </div>
    <div className="eyebrow">WELCOME BACK</div>
    <h1>欢迎回到 GC 工作台</h1>
    <p>输入管理员邮箱和密码，管理商品、库存和订单。</p>
    <form method="post" autoComplete="on" onSubmit={e => {
     e.preventDefault();
     if (busy) return;
     void run(async () => {
      setShowPassword(false);
      const account = username.trim().toLowerCase();
      await api('/api/admin/login', { username: account, password: credential, remember });
      setCredential('');
      await load();
      setLoggedIn(true);
      setUsername('');
      if (remember) void savePassword(account, credential).catch(() => {
       setNotice('已登录，浏览器未能保存密码。');
      });
     });
    }}>
    <label>管理员邮箱<input type="email" required pattern=".+@.+[.].+" autoComplete="username" name="username" placeholder="输入管理员邮箱" value={username} readOnly={busy} onChange={e => { setUsername(e.target.value); setNotice(''); }}/></label>
    <label htmlFor="admin-password">管理员密码</label>
    <div className="password-field">
     <input id="admin-password" type={showPassword ? 'text' : 'password'} required autoComplete="current-password" name="password" placeholder="输入管理员密码（至少 8 位）" value={credential} readOnly={busy} onChange={e => { setCredential(e.target.value); setNotice(''); }}/>
     <button type="button" className="password-toggle" disabled={busy}
      aria-label={showPassword ? '隐藏密码' : '显示密码'}
      onClick={() => setShowPassword(visible => !visible)}>
      {showPassword ? <EyeOff size={18}/> : <Eye size={18}/>}
     </button>
    </div>
    <label className="remember-login">
     <input type="checkbox" checked={remember} disabled={busy} onChange={e => setRemember(e.target.checked)}/>
     保存密码并保持登录 7 天
    </label>
    {notice && <p className="login-error" role="alert">{notice}</p>}
    <button type="submit" className="button primary full" disabled={busy}>{busy ? '正在验证…' : '进入工作台'}</button>
    </form>
    <p className="secure-note"><ShieldCheck size={14}/> 密码由浏览器管理，请仅在个人设备上保存</p>
    </section>
  </main>
 );
 return <div className="admin-shell"><aside className="sidebar"><Brand/><span className="sidebar-caption">商家工作台</span><nav>{[{id:'orders',label:'订单管理',icon:ClipboardList},{id:'refunds',label:'退款管理',icon:Wallet},{id:'reservations',label:'预约管理',icon:Mail},{id:'products',label:'商品设置',icon:Gift},{id:'inventory',label:'库存导入',icon:PackagePlus},{id:'stock',label:'库存概览',icon:Box}].map(item => <button key={item.id} className={tab === item.id ? 'active' : ''} onClick={() => setTab(item.id as Tab)}><item.icon size={19}/>{item.label}{item.id==='refunds' && refunds.some(f=>['pending','approved'].includes(f.Status)) && <span className="nav-count">{refunds.filter(f=>['pending','approved'].includes(f.Status)).length}</span>}{item.id === 'orders' && reviewCount > 0 && <span className="nav-count">{reviewCount}</span>}</button>)}</nav><div className="sidebar-bottom"><ShieldCheck size={20}/><p>操作完成后请退出<br/>以结束当前会话</p><a href="/"><ArrowLeft size={15}/>返回商城</a></div></aside><div className="admin-content"><header className="admin-header"><span><LayoutDashboard size={17}/> 工作台 <span className="muted">/</span> {({refunds:'退款管理',reservations:'预约管理',orders:'订单管理',products:'商品设置',inventory:'库存导入',stock:'库存概览'})[tab]}</span><div><span className="connection online">已验证身份</span><button className="text-button" disabled={busy} onClick={logout}><LogOut size={15}/>退出</button></div></header><main className="admin-main"><div className="section-heading"><div><div className="eyebrow">GC MERCHANT CONSOLE</div><h1>{({refunds:'全额退款',reservations:'补货预约',orders:'每一笔订单，清晰掌握。',products:'让好礼，准备就绪。',inventory:'为下一份心意备货。',stock:'每种库存，一目了然。'})[tab]}</h1><p className="muted">{({refunds:'核对原交易和卡密状态，通过后在微信人工退款，再登记流水号。',reservations:'查看客户需求，更新补货进度并通过邮件通知客户。',orders:'核对实际到账后，确认收款并交付兑换码。',products:'按商品设置面额、售价与专属收款码。',inventory:'兑换码一行一个，整批加密导入。',stock:'按商品查看可售、锁定和已发库存，及时补货。'})[tab]}</p></div><button className="button secondary" disabled={busy} onClick={() => tab === 'reservations' ? refreshReservations(v=>v+1) : void run(() => load())}><RefreshCw size={16} className={busy ? 'spin' : ''}/>刷新数据</button></div>{tab === 'orders' && <div className="stat-grid"><div><span>最近订单 <ClipboardList size={17}/></span><b>{orders.length}</b><small>{includeArchived ? '最近 200 笔，含归档' : '最近 200 笔，不含归档'}</small></div><div><span>待人工核实 <Wallet size={17}/></span><b className="amber">{reviewCount}</b><small>请先核对微信收款记录</small></div><div><span>近期已交付订单 <Check size={17}/></span><b>{orders.filter(o => o.delivery_status === 'delivered').length}</b><small>当前列表内，最近 200 笔订单</small></div><div><span>在售商品 <Box size={17}/></span><b>{products.filter(p => p.active).length}</b><small>共 {products.length} 类商品，含已下架</small></div></div>}
 {tab === 'refunds' && <section className="admin-panel padded">
 {!refunds.length && <p>暂无退款申请</p>}
 {refunds.map(f=>{
 function submit(action: 'approved' | 'rejected' | 'refunded', reference = '') {
   setNotice('');
   setReason('');
   setDecision({order: f, action, reference});
 }
 return <article className="refund-row" key={f.ID+f.Status}>
 <div><strong>{f.ID} · ¥{money(f.Amount)}</strong>　<span className="badge">{refundLabel(f.Status)}</span>
 <p className="muted">{f.Email} · {f.Delivery==='delivered'?'已发卡':'未发卡'} · {date(f.Created)}</p>
 <p>{f.Reason}</p>{f.Decision && <p>驳回原因 · {f.Decision}</p>}{f.Reference && <p>微信退款流水号 · {f.Reference}</p>}</div>
 {f.Status==='pending' && <div><button className="button dark" disabled={busy} onClick={()=>submit('approved')}>核实并同意</button>
 <button className="button secondary" disabled={busy} onClick={()=>submit('rejected')}>驳回</button></div>}
 {f.Status==='approved' && <form className="stack-form" onSubmit={e=>{e.preventDefault();submit('refunded',String(new FormData(e.currentTarget).get('reference')).trim())}}>
 <input name="reference" required pattern="[a-zA-Z0-9_\-]{6,64}" aria-label="微信退款流水号" placeholder="微信退款流水号"/>
 <button className="button dark" disabled={busy}>登记已退款</button></form>}
 </article>
 })}
 </section>}
 {tab === 'reservations' && <Reservations refresh={reservationRefresh} onExpired={resetAdmin}/>}
 {tab === 'stock' && <section className="inventory-overview" aria-labelledby="inventory-overview-title"><div className="stat-grid inventory-stats"><div><span>可售库存 <Box size={17}/></span><b>{inventoryTotals.available}<em>张</em></b><small>含已下架商品的未分配库存</small></div><div><span>锁定库存 <Wallet size={17}/></span><b className="amber">{inventoryTotals.reserved}<em>张</em></b><small>订单占用，尚未发卡</small></div><div><span>累计已发 <Check size={17}/></span><b>{inventoryTotals.delivered}<em>张</em></b><small>已交付客户的兑换码</small></div><div><span>当前记录 <PackagePlus size={17}/></span><b>{inventoryTotals.total}<em>张</em></b><small>可售 + 锁定 + 已发</small></div></div><div className="admin-panel"><div className="table-toolbar"><div><h2 id="inventory-overview-title">各类型库存 <span>{products.length}</span></h2></div><span className="inventory-hint">点击商品行查看兑换码 · 包含已下架商品</span></div><div className="table-scroll"><table className="stock-table"><thead><tr><th>商品 / 面额</th><th>状态</th><th>售价</th><th>可售</th><th>锁定</th><th>已发</th><th>当前记录</th><th>收款码</th><th>操作</th></tr></thead><tbody>{products.map(p => <tr key={p.id} className="stock-row" onClick={() => { if (!busy) setCardProduct(p); }}><td data-field="title"><b>{p.name}</b><small>{p.id} · ${p.face_usd}</small></td><td data-field="state"><span className={`badge ${p.active ? 'confirmed' : ''}`}>{p.active ? '已上架' : '已下架'}</span></td><td data-field="price" data-label="售价">¥ {money(p.price_cents)}</td><td data-field="available" data-label="可售"><strong className={p.stock === 0 ? 'danger' : ''}>{p.stock} 张</strong>{p.stock === 0 && <small>缺货</small>}</td><td data-field="reserved" data-label="锁定">{p.reserved} 张</td><td data-field="delivered" data-label="已发">{p.delivered} 张</td><td data-field="total" data-label="当前记录">{p.total} 张</td><td data-field="qr" data-label="收款码"><span className={`badge ${p.payment_qr ? 'confirmed' : 'rejected'}`}>{p.payment_qr ? '已配置' : '未配置'}</span></td><td data-field="actions" onClick={e => e.stopPropagation()}><div className="row-actions"><button className="text-button" disabled={busy} onClick={() => setCardProduct(p)}>兑换码</button><button className="text-button" disabled={busy} onClick={() => editProduct(p)}>编辑</button><button className="text-button" disabled={busy} onClick={() => {setInventoryProduct(p.id);setTab('inventory');}}>补货</button></div></td></tr>)}</tbody></table>{products.length === 0 && <div className="empty-state"><Gift/><p>暂无商品，请先到商品设置添加。</p></div>}</div><p className="inventory-legend">可售：未分配兑换码；锁定：已被订单占用但尚未发卡；已发：已交付兑换码。订单过期或审核拒绝后，锁定库存会释放。</p></div></section>}
 {tab === 'orders' && <section className="admin-panel"><div className="table-toolbar"><h2>最近订单 <span>{visible.length}</span></h2><div className="order-filters">
 <label className="archive-filter"><input type="checkbox" checked={includeArchived} disabled={busy} onChange={e => {
  const enabled = e.target.checked;
  void run(async () => {
   await load(undefined, enabled);
   setIncludeArchived(enabled);
  });
 }}/>含归档</label>
 <label className="search-field"><Search size={16}/><input aria-label="搜索订单或邮箱" placeholder="搜索订单号 / 邮箱" value={query} onChange={e => setQuery(e.target.value)}/></label><select aria-label="按付款状态筛选" value={filter} onChange={e => setFilter(e.target.value)}>{['all','review','pending','confirmed','rejected','expired'].map(s => <option key={s} value={s}>{s === 'all' ? '全部状态' : status(s)}</option>)}</select></div></div><div className="table-scroll"><table className="orders-table"><thead><tr><th>订单 / 创建时间</th><th>购买邮箱</th><th>金额</th><th>付款状态</th><th>交付状态</th><th>发卡邮件</th><th>操作</th></tr></thead><tbody>{visible.map(o => <tr key={o.id}><td data-field="title"><b className="mono">{o.id}</b> {o.archived && <span className="badge">已归档</span>}<small>{date(o.created_at)}</small></td><td data-field="email" data-label="购买邮箱">{o.email}</td><td data-field="price" className="nowrap">¥ {money(o.amount_cents)}</td><td data-field="payment" data-label="付款状态"><span className={`badge ${o.payment_status}`}>{status(o.payment_status)}</span></td><td data-field="delivery" data-label="交付状态">{refundBlocked(o.refund_status)?refundLabel(o.refund_status):<DeliveryState order={o}/>}</td><td data-field="mail" data-label="发卡邮件"><span className={`badge ${o.mail_status === 'sent' ? 'confirmed' : o.mail_status === 'retrying' || o.mail_status === 'unconfigured' ? 'rejected' : ''}`}>{({sent:'已提交',queued:'等待发送',retrying:'发送失败，待重试',not_queued:'尚未发送',not_ready:'待确认收款',unconfigured:'邮件服务未配置'})[o.mail_status] || '尚未发送'}</span></td><td data-field="actions"><div className="row-actions">{refundBlocked(o.refund_status)?<button className="text-button" onClick={()=>setTab('refunds')}>查看退款</button>:<>{o.payment_status === 'confirmed' && o.delivery_status === 'delivered' && <button disabled={busy} className="text-button" onClick={() => { setNotice(''); setReview({order: o, action: 'mail'}); }}>{o.mail_status === 'sent' ? '重发邮件' : '发送邮件'}</button>}{o.payment_status === 'review' && <><button disabled={busy} className="text-button" onClick={() => { setNotice(''); setReview({order: o, action: 'confirm'}); }}>确认收款</button><button disabled={busy} className="text-button danger" onClick={() => { setNotice(''); setReview({order: o, action: 'reject'}); }}>未收到款</button></>}{!o.archived && <button disabled={busy || !['confirmed','rejected','expired'].includes(o.payment_status)} title={['confirmed','rejected','expired'].includes(o.payment_status) ? '从默认列表归档' : '请先处理订单后再归档'} className="text-button danger" onClick={() => { setNotice(''); setDeleteTarget(o); }}><Archive size={14}/>归档</button>}</>}</div></td></tr>)}</tbody></table>{!visible.length && <div className="empty-state"><ClipboardList/><h3>{orders.length ? '没有匹配的订单' : '还没有订单'}</h3><p>{orders.length ? '试试其他关键词或付款状态。' : '买家创建订单后，会在这里展示。'}</p></div>}</div></section>}
 {tab === 'products' && <div className="admin-form-grid"><section className="admin-panel padded"><h2>{product.id ? '商品配置' : '添加商品'}</h2><p className="field-note">相同商品 ID 会更新已有商品，包括已下架商品。</p><form className="stack-form" onSubmit={e => { e.preventDefault(); void run(async () => { await api('/api/admin/products', { id:product.id,name:product.name,face_usd:Number(product.face_usd),price_cents:Math.round(Number(product.price)*100),active:product.active,payment_qr:product.payment_qr }); await load(); setNotice('商品已保存'); }); }}><label>商品 ID<input required placeholder="例如 us25" value={product.id} onChange={e => setProduct({...product,id:e.target.value})}/></label><label>商品名称<input required placeholder="Apple 美区 $25 礼品卡" value={product.name} onChange={e => setProduct({...product,name:e.target.value})}/></label><div className="two-fields"><label>美元面额（USD）<input required type="number" min="1" step="1" value={product.face_usd} onChange={e => setProduct({...product,face_usd:e.target.value})}/></label><label>人民币售价（元）<input required type="number" min="0.01" step="0.01" max="1000000" value={product.price} onChange={e => setProduct({...product,price:e.target.value})}/></label></div>
 <div className="qr-field">
  <label htmlFor="payment-qr">商品收款码路径</label>
  <div className="qr-path">
   <input id="payment-qr" readOnly={uploading} required placeholder="/qr/us25.png" pattern="/qr/[A-Za-z0-9_\-]+\.(jpg|jpeg|png|webp)" value={product.payment_qr} onChange={e => setProduct({...product,payment_qr:e.target.value})}/>
   <button type="button" disabled={busy} onClick={() => qrFile.current?.click()}>
    <Upload size={16}/>{uploading ? '上传中…' : '上传图片'}
   </button>
  </div>
  <input hidden ref={qrFile} type="file" aria-label="选择收款码图片" accept="image/png,image/jpeg" onChange={e => {
   const file = e.target.files?.[0];
   e.target.value = '';
   if (file) uploadQR(file);
  }}/>
  <p>支持 PNG、JPG，最大 1 MB。也可手动填写 /qr/ 路径。</p>
  {/^\/qr\/[A-Za-z0-9_-]+\.(png|jpe?g|webp)$/.test(product.payment_qr) &&
   <a href={product.payment_qr} target="_blank" rel="noopener noreferrer">
    <img src={product.payment_qr} alt="收款码预览"/>查看原图
   </a>}
 </div><label className="checkbox-label"><input type="checkbox" checked={product.active} onChange={e => setProduct({...product,active:e.target.checked})}/>上架商品</label><div className="row-actions"><button className="button primary" disabled={busy}>保存商品</button><button type="button" className="button secondary" disabled={busy} onClick={() => setProduct(blank)}>清空表单</button></div></form></section><section className="admin-panel padded"><h2>全部商品</h2><p className="field-note">点击商品编辑，库存来自未分配的兑换码。</p>{products.length ? products.map(p => <button key={p.id} className="admin-product" onClick={() => setProduct({id:p.id,name:p.name,face_usd:String(p.face_usd),price:(p.price_cents/100).toFixed(2),payment_qr:p.payment_qr,active:p.active})}><span className="mini-gift"><Gift size={21}/></span><span><b>{p.name}</b><small>{p.id} · ${p.face_usd} · 可售 {p.stock} / 锁定 {p.reserved} / 已发 {p.delivered} · {p.active ? '已上架' : '已下架'}</small></span><strong>¥ {money(p.price_cents)}</strong></button>) : <div className="empty-state"><Gift/><p>暂无在售商品，请先添加。</p></div>}</section></div>}
 {tab === 'inventory' && <div className="admin-form-grid"><section className="admin-panel padded"><h2>批量导入兑换码</h2><form className="stack-form" onSubmit={e => { e.preventDefault(); if (busy || !canImport) return; void run(async () => { const result = await api<{imported:number}>('/api/admin/cards',{product_id:inventoryProduct,codes:batch.rows.map(row => row.code)}); setCodes(''); await load(); setNotice(`成功导入 ${result.imported} 张兑换码`); }); }}><ProductPicker products={products} value={inventoryProduct} onChange={setInventoryProduct}/><label>兑换码<textarea rows={10} required placeholder={'每行一个兑换码（X 开头，共 16 位）\nX7K9M2NP4Q8R5T6V\nX3AB8C9D2E5F7G6H'} value={codes} onChange={e => setCodes(e.target.value)}/></label>{selectedProduct && <p className="field-note">所选商品：{selectedProduct.name} · 当前可售 {selectedProduct.stock} 张</p>}
 <p className="field-note">每行一个，以 X 开头，共 16 位英文字母或数字。自动去除空白并转为大写，每批最多 1,000 条。</p>
 <button className="button primary" disabled={busy || !canImport}><PackagePlus size={17}/>加密导入库存</button></form></section><div className="inventory-side"><section className="inventory-help"><ShieldCheck size={36}/><h2>妥善保管每一份心意</h2><p>兑换码由服务端加密保存。重复兑换码或不存在的商品会导致整批导入失败，请修正后重新提交。</p><p>导入后，可前往“库存概览”查看各商品的可售数量和当前记录数量。</p></section>
 <section className="admin-panel padded code-summary">
  <h2>兑换码信息</h2>
  <dl aria-live="polite">
   <div><dt>本批输入</dt><dd>{batch.rows.length}</dd></div>
   <div><dt>不重复的码</dt><dd>{batch.unique}</dd></div>
   <div><dt>重复行</dt><dd className={batch.duplicates ? 'amber' : ''}>{batch.duplicates}</dd></div>
  </dl>
  {!batch.rows.length ? <p>输入兑换码后，这里会显示脱敏预览和字符数。</p> : <>
   {batch.rows.length > 1000 && <p className="amber">本批超过 1,000 条，请分批导入。</p>}
   {batch.invalid > 0 && <p className="amber" role="alert">有 {batch.invalid} 行格式错误，请按下方行号修正。</p>}
   {batch.duplicates > 0 && <p className="amber">请删除本批中的重复行后再导入。</p>}
   <ul aria-label="兑换码脱敏预览">
    {batch.rows.map(row => <li key={row.line}>
     <span>第 {row.line} 行</span>
     <code>{row.masked}</code>
     <span>{row.length} 位</span>
     {!row.valid && <span className="amber">格式错误</span>}
     {row.first && <span className="amber">与第 {row.first} 行重复</span>}
    </li>)}
   </ul>
   <p>仅检查格式和本批重复。提交时核对库存，无法判断兑换码是否已兑换。</p>
  </>}
 </section>
 </div></div>}
 {notice && !decision && !review && !deleteTarget && <div className="notice" role="status">{notice}<button aria-label="关闭提示" onClick={() => setNotice('')}>×</button></div>}</main></div>{cardProduct && <CardDialog product={cardProduct} close={() => setCardProduct(null)} expired={resetAdmin} refreshStock={load}/>}
 {decision && <AdminDialog titleId="decision-title" busy={busy} close={() => setDecision(null)}>
   <form className="modal stack-form" onSubmit={event => {
     event.preventDefault();
     const {order, action, reference} = decision;
     if (busy || (action === 'rejected' && !reason.trim())) return;
     void run(async () => {
       await api('/api/admin/refunds/' + order.ID, {action, detail: action === 'rejected' ? reason.trim() : reference});
       setDecision(null);
       await load();
       setNotice({approved: '已同意申请，请在微信退款后登记流水号', rejected: '已驳回退款申请', refunded: '退款结果已登记'}[action]);
     });
   }}>
     <button type="button" className="modal-close text-button" aria-label="关闭" disabled={busy} onClick={() => setDecision(null)}><X size={20}/></button>
     <h2 id="decision-title">{{approved: '同意全额退款？', rejected: '驳回退款申请？', refunded: '登记退款结果？'}[decision.action]}</h2>
     <div className="decision-summary">
       <strong>¥ {money(decision.order.Amount)}</strong>
       订单 {decision.order.ID} · {decision.order.Delivery === 'delivered' ? '已发卡' : '未发卡'}
       <span>{decision.order.Email}</span>
       <span>买家说明　{decision.order.Reason}</span>
     </div>
     {decision.action === 'rejected' ?
       <label>驳回原因 · 将通过邮件发送给买家
         <textarea required rows={3} maxLength={300} disabled={busy} value={reason} onChange={e => setReason(e.target.value)} placeholder="说明驳回原因及后续处理方式（最多 300 字）"/>
         驳回后将恢复正常订单处理。
       </label> : decision.action === 'approved' ?
       <p>请确认微信已收款，已发出的兑换码已核查且可作废。同意后仍需在微信手动退款，并回到这里登记流水号。</p> :
       <p>微信退款流水号 <strong>{decision.reference}</strong><br/>请确认微信已退款成功。此操作仅登记结果并通知买家。</p>}
     {notice && <p role="alert">{notice}</p>}
     <div className="row-actions">
       <button type="button" className="button secondary" disabled={busy} onClick={() => setDecision(null)}>返回核对</button>
       <button className="button primary" disabled={busy || (decision.action === 'rejected' && !reason.trim())}>
         {busy ? '正在提交…' : {approved: '确认同意', rejected: '确认驳回', refunded: '确认登记'}[decision.action]}
       </button>
     </div>
   </form>
 </AdminDialog>}
 {deleteTarget && <AdminDialog titleId="delete-order-title" busy={busy} close={()=>setDeleteTarget(null)}><section className="modal"><button className="modal-close text-button" aria-label="关闭" disabled={busy} onClick={() => setDeleteTarget(null)}><X size={20}/></button><Archive size={30}/><h2 id="delete-order-title">归档这笔订单？</h2><OrderSummary order={deleteTarget}/><p>归档后，勾选「含归档」仍可查看这笔订单。买家查单和已交付的兑换码不受影响。</p>{notice && <p role="alert">{notice}</p>}<div className="row-actions"><button autoFocus className="button secondary" disabled={busy} onClick={() => setDeleteTarget(null)}>取消</button><button className="button primary" disabled={busy} onClick={() => void run(async () => { await api(`/api/admin/orders/${encodeURIComponent(deleteTarget.id)}/delete`,{}); setDeleteTarget(null); await load(); setNotice('订单已归档'); })}>{busy ? '正在归档…' : '确认归档'}</button></div></section></AdminDialog>}{review && <AdminDialog titleId="review-title" busy={busy} close={()=>setReview(null)}><section className="modal"><button className="modal-close text-button" aria-label="关闭" disabled={busy} onClick={() => setReview(null)}><X size={20}/></button><ShieldCheck size={30}/><h2 id="review-title">{review.action === 'mail' ? '发送礼品卡到客户邮箱？' : review.action === 'confirm' ? '确认实际到账并发卡？' : '确认未收到付款？'}</h2><OrderSummary order={review.order}/><p>{review.action === 'mail' ? '将本订单已分配的礼品卡兑换码发送到购买邮箱。重发可能使客户再次收到相同的兑换码。' : review.action === 'confirm' ? '请核对微信到账金额和备注中的订单号。确认后将立即发卡。' : '请再次核对微信收款记录。确认未收款后将释放库存，不会发卡。'}</p>{notice && <p role="alert">{notice}</p>}<div className="row-actions"><button className="button secondary" disabled={busy} autoFocus onClick={() => setReview(null)}>返回核对</button><button className="button primary" disabled={busy} onClick={() => void run(async () => { if (review.action === 'mail') { await api(`/api/admin/orders/${encodeURIComponent(review.order.id)}/send-mail`,{}); } else { await api('/api/admin/review',{order_id:review.order.id,action:review.action,actor:0}); } setReview(null); await load(); setNotice(review.action === 'mail' ? '发卡邮件已加入发送队列，请刷新查看状态' : '审核结果已提交'); })}>{busy ? '正在提交…' : review.action === 'mail' ? '确认发送' : review.action === 'confirm' ? '确认收款并发卡' : '确认未收款'}</button></div></section></AdminDialog>}</div>;
}
