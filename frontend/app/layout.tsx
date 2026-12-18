import type { Metadata } from 'next';
import './globals.css';
const title = 'GC · Apple 美区礼品卡';
const description = '查看礼品卡面额、价格和库存。微信付款，人工核实后交付兑换码。';
export const metadata: Metadata = {
  title, description,
  metadataBase: new URL('https://gc.flftuu.com'),
  openGraph: { title, description, type: 'website', locale: 'zh_CN', images: ['/gc-share.png'] },
  twitter: { card: 'summary_large_image', title, description, images: ['/gc-share.png'] },
};
export default function Layout({ children }: Readonly<{ children: React.ReactNode }>) { return <html lang="zh-CN"><body>{children}</body></html>; }
