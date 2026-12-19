'use client';

import { useEffect, useRef, useState } from 'react';
import { Download, Link2, Send, Share2, X } from 'lucide-react';
import { QRCodeCanvas } from 'qrcode.react';
import type { Product } from '@/lib/api';
import { aiShareCopy } from '@/lib/share-copy';

function shareURL(channel: string, product?: Product) {
  const url = new URL('/', location.origin);
  if (product) url.searchParams.set('gift', product.id);
  if (channel === 'telegram') return url.href;
  url.searchParams.set('utm_source', channel);
  url.searchParams.set('utm_medium', 'referral');
  url.searchParams.set('utm_campaign', 'gift_share');
  return url.href;
}

function telegramShareLink(text: string, product?: Product) {
  // Encode spaces as %20 so Telegram clients don't display literal plus signs.
  const url = encodeURIComponent(shareURL('telegram', product));
  return `https://t.me/share/url?url=${url}&text=${encodeURIComponent('🎁 ' + text)}`;
}

export function ShareButton({ product }: { product?: Product }) {
  const [open, setOpen] = useState(false);
  return <>
    <button type="button" className="share-trigger" title={product ? undefined : '分享商城'} aria-haspopup="dialog"
      aria-label={product ? '分享此面额' : '分享商城'} onClick={() => setOpen(true)}>
      <Share2 size={product ? 16 : 18} aria-hidden="true"/><span>{product ? '分享' : '分享商城'}</span>
    </button>
    {open && <ShareDialog product={product} close={() => setOpen(false)}/>}
  </>;
}

function ShareDialog({product, close}: {product?: Product; close: () => void}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const qr = useRef<HTMLCanvasElement>(null);
  const [showCopyText, setShowCopyText] = useState(false);
  const [selected, setSelected] = useState('copy');
  function action(name: string, run?: () => void) {
    return {
      className: selected === name ? 'button primary' : 'button secondary',
      onClick: () => {
        setSelected(name);
        run?.();
      },
    };
  }

  const [poster, setPoster] = useState<string | null>(null);
  const [status, setStatus] = useState('');
  const title = product ? `Apple 美区 $${product.face_usd} 礼品卡` : 'Apple 美区礼品卡';
  const text = `${title}\n${aiShareCopy}\n微信付款，人工核实后交付兑换码。`;
  const copyText = `${text}\n${shareURL('copy', product)}`;
  const telegram = telegramShareLink(text, product);

  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);

  useEffect(() => {
    const banner = new Image();
    banner.onload = () => {
      const canvas = document.createElement('canvas');
      canvas.width = 900;
      canvas.height = 1080;
      const ctx = canvas.getContext('2d');
      if (!ctx || !qr.current) return setPoster('');
      ctx.fillStyle = '#fafbf7';
      ctx.fillRect(0, 0, 900, 1080);
      ctx.drawImage(banner, 0, 0, 900, 210);
      ctx.textAlign = 'center';
      ctx.fillStyle = '#184936';
      ctx.font = 'bold 58px sans-serif';
      ctx.fillText(title, 450, 285, 820);
      ctx.font = 'bold 36px sans-serif';
      ctx.fillText('充值后可在 App 内订阅 ChatGPT Plus、Claude Pro', 450, 353, 830);
      ctx.fillStyle = '#53695f';
      ctx.font = '27px sans-serif';
      ctx.fillText('以 App 内付款选项为准 · 微信付款，人工核实后发卡', 450, 412, 830);
      ctx.imageSmoothingEnabled = false;
      ctx.drawImage(qr.current, 225, 445, 450, 450);
      ctx.font = 'bold 38px sans-serif';
      ctx.fillText('扫码查看价格和库存', 450, 955);
      ctx.fillStyle = '#53695f';
      ctx.font = '28px sans-serif';
      ctx.fillText(location.host + '  ·  第三方独立商店', 450, 1020, 830);
      try {
        setPoster(canvas.toDataURL('image/png'));
      } catch {
        setPoster('');
      }
    };
    banner.onerror = () => setPoster('');
    banner.src = '/gc-share.png';
    return () => { banner.onload = banner.onerror = null; };
  }, [title]);

  async function copy() {
    try {
      await navigator.clipboard.writeText(copyText);
      setShowCopyText(false);
      setStatus('文案和链接已复制，可以粘贴给好友。');
    } catch {
      setShowCopyText(true);
      setStatus('请长按或手动复制已选中的文案和链接。');
    }
  }

  async function share() {
    try {
      await navigator.share({title, text, url: shareURL('native', product)});
    } catch (error) {
      if (!(error instanceof DOMException && error.name === 'AbortError')) await copy();
    }
  }

  return <dialog ref={dialog} className="checkout-dialog share-dialog" aria-labelledby="share-title"
    onCancel={e => { e.stopPropagation(); close(); }} onClick={e => {if (e.target === e.currentTarget) close();}}>
    <section>
      <div className="checkout-heading">
        <h2 id="share-title">{product ? '分享这款礼品卡' : '分享商城给好友'}</h2>
        <button type="button" className="checkout-close" aria-label="关闭分享" onClick={close}><X size={18}/></button>
      </div>
      <QRCodeCanvas ref={qr} hidden value={shareURL('poster', product)} size={450} marginSize={4} level="M"/>
      {poster && <img className="share-poster" src={poster} alt={title + '。' + aiShareCopy + '扫码查看价格和库存'}/>}
      {poster === null && <div className="share-poster poster-loading" role="status">正在生成海报…</div>}
      <p>{poster === '' ? '海报加载失败，仍可复制文案和链接分享。' : '保存海报发到微信，好友扫码即可选购。'}</p>
      <div className="share-actions">
        <button type="button" {...action('copy', copy)}><Link2 size={16}/>复制文案和链接</button>
        {poster === null && <button type="button" className="button secondary" disabled><Download size={16}/>保存海报</button>}
        {poster && <a {...action('poster')} download="GC-礼品卡.png" href={poster}><Download size={16}/>保存海报</a>}
        {typeof navigator.share === 'function' && <button type="button" {...action('native', share)}><Share2 size={16}/>系统分享</button>}
        <a {...action('telegram')} href={telegram} target="_blank" rel="noopener noreferrer"><Send size={16}/>Telegram</a>
      </div>
      {showCopyText && <textarea aria-label="分享文案和链接" rows={7} readOnly autoFocus value={copyText} onFocus={e => e.target.select()}/>}
      <p role="status">{status || '仅分享公开页面，不包含订单或兑换码。'}</p>
    </section>
  </dialog>;
}
