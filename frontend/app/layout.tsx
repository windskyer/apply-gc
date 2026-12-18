import type { Metadata } from 'next';
import './globals.css';
const title = 'GC · Apple 美区礼品卡';
const description = '查看礼品卡面额、价格和库存。微信付款，人工核实后交付兑换码。';
export const metadata: Metadata = {
  title, description,
  icons: { icon: { url: '/icon.svg', sizes: 'any', type: 'image/svg+xml' }, apple: { url: '/apple-touch-icon.png', sizes: '180x180', type: 'image/png' } },
  metadataBase: new URL('https://gc.flftuu.com'),
  openGraph: { siteName: 'GC 礼品卡商城', title: '🎁 Apple 美区礼品卡', description: '查看面额、价格与库存 · 微信付款，人工核实后发卡。', type: 'website', locale: 'zh_CN', images: ['/gc-share-gift.png'] },
  twitter: { card: 'summary_large_image', title, description, images: ['/gc-share-gift.png'] },
};
export default function Layout({ children }: Readonly<{ children: React.ReactNode }>) { return <html lang="zh-CN"><body>{children}</body></html>; }
