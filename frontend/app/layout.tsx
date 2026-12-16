import type { Metadata } from 'next';
import './globals.css';
export const metadata: Metadata = { title: 'GC · Apple 美区礼品卡', description: '选择 Apple 美区礼品卡，微信付款，人工核实后交付兑换码。' };
export default function Layout({ children }: Readonly<{ children: React.ReactNode }>) { return <html lang="zh-CN"><body>{children}</body></html>; }
