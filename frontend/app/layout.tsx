import type { Metadata } from 'next';
import { aiShareCopy } from '@/lib/share-copy';
import './globals.css';
const title = 'GC · Apple 美区礼品卡';
const description = aiShareCopy + '微信付款，人工核实后发卡。';
export const metadata: Metadata = {
  title, description,
  icons: { icon: { url: '/icon.svg', sizes: 'any', type: 'image/svg+xml' }, apple: { url: '/apple-touch-icon.png', sizes: '180x180', type: 'image/png' } },
  metadataBase: new URL('https://gc.flftuu.com'),
  openGraph: { siteName: 'GC 礼品卡商城', title: '🎁 Apple 美区礼品卡', description, type: 'website', locale: 'zh_CN', images: ['/gc-share-gift.png'] },
  twitter: { card: 'summary_large_image', title, description, images: ['/gc-share-gift.png'] },
};
export default function Layout({ children }: Readonly<{ children: React.ReactNode }>) { return <html lang="zh-CN"><body>{children}</body></html>; }
