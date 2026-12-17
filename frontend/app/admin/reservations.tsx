import { useEffect, useState } from 'react';
import { Mail, X } from 'lucide-react';
import { AdminSessionExpired, api, date, message } from '@/lib/api';
import { useAutoRefresh } from '@/lib/use-auto-refresh';

const stages = {new:'待跟进', sourcing:'补货中', available:'已到货', cancelled:'已取消'};
type Stage = keyof typeof stages;
type Row = {
 id:number; product:string; quantity:number; email:string; created:string; available:number;
 revision:number; stage:Stage; eta:string; note:string; updated:string|null; sent:string|null; attempts:number;
};
type Result = {items:Row[]; more:boolean; mail:boolean};

export function Reservations({refresh, onExpired}:{refresh:number; onExpired:()=>void}) {
 const [query,setQuery]=useState(''), [stage,setStage]=useState(''), [page,setPage]=useState(0);
 const [result,setResult]=useState<Result|null>(null), [error,setError]=useState('');
 const [editing,setEditing]=useState<Row|null>(null), [version,setVersion]=useState(0);
 const params=new URLSearchParams({q:query.trim(),stage,page:String(page)}).toString();
 async function load(signal:AbortSignal) {
  try {
   const data=await api<Result>('/api/admin/reservations?'+params,undefined,undefined,signal);
   if (!signal.aborted) {setResult(data);setError('');}
  } catch(e) {
   if(signal.aborted)return;
   if(e instanceof AdminSessionExpired)onExpired();
   setError(message(e));
  }
 }
 useEffect(()=>{
  const controller=new AbortController();
  setResult(null);
  const timer=setTimeout(()=>void load(controller.signal),200);
  return ()=>{clearTimeout(timer);controller.abort();};
 },[params,refresh,version]);
 useAutoRefresh(!editing && !!result,8000,load);
 return <section className="admin-panel">
  <div className="table-toolbar"><h2>补货预约</h2><div>
   <input aria-label="搜索预约" placeholder="预约编号 / 邮箱 / 商品" value={query} onChange={e=>{setQuery(e.target.value);setPage(0)}}/>
   <select aria-label="预约状态" value={stage} onChange={e=>{setStage(e.target.value);setPage(0)}}><option value="">全部状态</option>
    {Object.entries(stages).map(([key,label])=><option key={key} value={key}>{label}</option>)}
   </select>
  </div></div>
  {error && <p className="padded danger" role="alert">{error}</p>}
  {result && !result.mail && <p className="padded danger">邮件服务尚未配置，暂时无法发送进度。</p>}
  {!result && !error && <p className="padded">加载中…</p>}
  {result && <>
  {result.items.length ? <div className="table-scroll"><table className="reservation-table">
   <thead><tr>{['预约 / 登记时间','商品需求','联系邮箱','预约进度','进度邮件','操作'].map(label=><th key={label}>{label}</th>)}</tr></thead>
   <tbody>{result.items.map(r=><tr key={r.id}>
    <td><b>R{r.id}</b><small>{date(r.created)}</small></td>
    <td>{r.product} × {r.quantity} 张<small>当前可售 {r.available} 张</small></td>
    <td>{r.email}</td>
    <td><span className={'badge '+({new:'review',sourcing:'pending',available:'confirmed',cancelled:''}[r.stage])}>{stages[r.stage]}</span>
    {r.eta && <small>预计 {r.eta.replace('T',' ')}（北京）</small>}{r.updated && <small>更新于 {date(r.updated)}</small>}</td>
    <td>{!r.revision?'尚未更新':r.sent?'已发送':r.attempts>=6?'发送失败':r.attempts?'重试中':'排队中'}{r.sent && <small>{date(r.sent)}</small>}</td>
    <td><button className="text-button" onClick={()=>setEditing(r)}><Mail size={15}/>更新进度</button></td>
   </tr>)}</tbody>
  </table></div>:<p className="padded muted">暂无匹配的预约</p>}
  <div className="table-toolbar"><button className="text-button" disabled={!page} onClick={()=>setPage(page-1)}>上一页</button>第 {page+1} 页<button className="text-button" disabled={!result.more} onClick={()=>setPage(page+1)}>下一页</button></div>
  </>}
  {editing && <ProgressForm row={editing} enabled={!!result?.mail} close={()=>setEditing(null)} expired={onExpired} saved={()=>{setEditing(null);setVersion(v=>v+1)}}/>}
 </section>;
}

function ProgressForm({row,enabled,close,saved,expired}:{row:Row;enabled:boolean;close:()=>void;saved:()=>void;expired:()=>void}) {
 const [stage,setStage]=useState<Stage>(row.stage==='new'?'sourcing':row.stage);
 const [eta,setEta]=useState(row.eta), [note,setNote]=useState(row.note);
 const [busy,setBusy]=useState(false), [error,setError]=useState('');
 const estimate=stage==='sourcing'?eta:'';
 const same=stage===row.stage && estimate===row.eta && note.trim()===row.note;
 const blocked=same && (!!row.sent || row.attempts<6);
 const noStock=stage==='available' && !row.available;
 return <div className="modal-backdrop" onKeyDown={e=>{if(e.key==='Escape'&&!busy)close()}}>
 <form role="dialog" aria-modal="true" aria-labelledby="progress-title" className="modal stack-form progress-form" onSubmit={async e=>{
  e.preventDefault();
  if(busy||blocked||noStock||!enabled)return;
  setBusy(true);
  try{
   await api('/api/admin/reservations/'+row.id,{revision:row.revision,stage,eta:estimate,note:note.trim()});
   saved();
  }catch(e){if(e instanceof AdminSessionExpired)expired();setError(message(e));setBusy(false)}
 }}>
  <button type="button" className="modal-close text-button" aria-label="关闭" disabled={busy} onClick={close}><X size={20}/></button>
  <h2 id="progress-title">更新预约 · R{row.id}</h2>
  <div>{row.product} × {row.quantity} 张<br/><small>收件人　{row.email}</small></div>
  <label>通知进度<select autoFocus value={stage} onChange={e=>{setStage(e.target.value as Stage);setNote('');setError('')}}>
   <option value="sourcing">补货中</option><option value="available">已到货</option><option value="cancelled">已取消</option>
  </select></label>
  {stage==='sourcing' && <label>预计到货时间（北京时间，选填）<input type="datetime-local" value={eta} onChange={e=>setEta(e.target.value)}/></label>}
  <label>给客户的留言（选填）<textarea rows={3} maxLength={300} value={note} onChange={e=>setNote(e.target.value)} placeholder="例如补货安排、购买方式或取消原因"/></label>
  <div className="order-notice">{noStock?'商品暂无可售库存，请先上架并补货。':blocked?'该进度已提交。修改进度或留言后可再次通知。':stage==='available'?'邮件将提醒客户回商城下单，库存和价格以购买时为准。':stage==='cancelled'?'邮件将通知客户本次预约已取消。':'邮件将告知客户正在补货，预计时间可能调整。'}</div>
  {error && <div className="danger" role="alert">{error}</div>}
  <button className="button primary" disabled={busy||blocked||noStock||!enabled}><Mail size={16}/>{busy?'提交中…':same?'重新发送邮件':'保存并发送邮件'}</button>
 </form></div>
}
