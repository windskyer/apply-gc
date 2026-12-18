// Run node scripts/share-card.mjs from frontend after changing the brand icons.
import { readFileSync } from 'node:fs';
import sharp from 'sharp';

const apple = readFileSync('public/apple-gift.svg', 'utf8')
  .replace('<svg ', '<svg x="56" y="49" width="104" height="126" ');
const gift = readFileSync('app/icon.svg', 'utf8')
  .replace('<svg ', '<svg x="558" y="72" width="80" height="80" ')
  .replace(/<rect width="64"[^>]+\/>/, '');
const card = `<svg xmlns="http://www.w3.org/2000/svg" width="1440" height="336" viewBox="0 0 960 224">
  <defs>
    <linearGradient id="forest" x2="100%" y2="100%">
      <stop stop-color="#245e47"/><stop offset="1" stop-color="#12352f"/>
    </linearGradient>
  </defs>
  <rect width="960" height="224" fill="url(#forest)"/>
  ${apple}
  ${gift}
  <path d="M518 74v76" stroke="white" opacity=".55"/>
  <g fill="white" font-family="Arial, sans-serif">
    <text x="192" y="120" font-size="62" font-weight="bold">GC</text>
    <text x="192" y="156" font-size="18" letter-spacing="4">GIFT CARDS</text>
    <text x="645" y="124" font-size="36" font-weight="bold">Apple Gift Card</text>
  </g>
</svg>`;
await sharp(Buffer.from(card)).png().toFile('public/gc-share-gift.png');
