'use client';

import { useEffect, useRef, useState } from 'react';
import { Pause, Play } from 'lucide-react';
import styles from './gift-carousel.module.css';

// Each artwork uses a window into the same 3:1 collection image.
const designs = [
  { name: '橙粉拼色', x: 87 },
  { name: '蓝色迷彩', x: 216 },
  { name: '红粉礼盒', x: 396 },
  { name: '彩色笔触', x: 581 },
  { name: '彩虹流纹', x: 710 },
];
const count = designs.length;

export function GiftCarousel() {
  const [current, setCurrent] = useState(2);
  const [playing, setPlaying] = useState(false);
  const [hover, setHover] = useState(false);
  const start = useRef(0);
  const swiped = useRef(false);

  useEffect(() => {
    const motion = matchMedia('(prefers-reduced-motion: reduce)');
    const sync = () => setPlaying(!motion.matches);
    sync();
    motion.addEventListener('change', sync);
    return () => motion.removeEventListener('change', sync);
  }, []);

  useEffect(() => {
    if (!playing || hover) return;
    const timer = window.setTimeout(() => setCurrent((current + 1) % count), 3500);
    return () => window.clearTimeout(timer);
  }, [playing, hover, current]);

  return <div className="gift-collection" role="region" aria-label="礼品卡图案轮播">
    <div className={styles.stage}
      onPointerEnter={e => { if (e.pointerType === 'mouse') setHover(true); }}
      onPointerLeave={() => setHover(false)}
      onPointerDown={e => { start.current = e.clientX; swiped.current = false; }}
      onPointerUp={e => {
        const dx = e.clientX - start.current;
        if (e.pointerType !== 'touch' || Math.abs(dx) < 32) return;
        swiped.current = true;
        setCurrent((current + (dx < 0 ? 1 : -1) + count) % count);
      }}>
      {designs.map(({name, x}, index) => {
        const slot = (index - current + count + 2) % count - 2;
        return <button key={name} type="button" aria-label={`展示${name}款`}
          aria-pressed={slot === 0} data-slot={slot} className={styles.card}
          onFocus={e => {if (e.currentTarget.matches(':focus-visible')) setPlaying(false);}}
          onClick={e => {if (!swiped.current || !e.detail) setCurrent(index);}}>
          <span className={styles.art}>
            <img src="/gift-collection.webp" fetchPriority="high" alt="" draggable={false}
              style={{left: `${50 - x / 112 * 100}%`}}/>
          </span>
        </button>;
      })}
    </div>
    <button type="button" className={styles.toggle} aria-label={playing ? '暂停轮播' : '播放轮播'}
      onClick={() => setPlaying(!playing)}>
      {playing ? <Pause size={14}/> : <Play size={14}/>}
    </button>
  </div>;
}
