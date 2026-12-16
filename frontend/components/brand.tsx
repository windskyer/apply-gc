import { ArrowUpRight, Gift } from 'lucide-react';
export function Brand() { return <a className="brand" href="/"><span className="brand-mark"><Gift size={23}/></span><span>GC<span className="brand-sub">GIFT CARDS</span></span></a>; }
export function Footer() { return <footer><Brand/><span>Apple 美区礼品卡 · 第三方独立商店</span><a href="/admin.html">商家管理 <ArrowUpRight size={14}/></a></footer>; }
