import { readFileSync } from 'node:fs';
import sharp from 'sharp';

// Safari supplies the corner mask. Render the full background from the vector.
const source = readFileSync('app/icon.svg', 'utf8')
  .replace('<svg ', '<svg width="180" height="180" ')
  .replace(' rx="16"', '');
await sharp(Buffer.from(source), { density: 288 })
  .resize(180, 180)
  .removeAlpha()
  .png()
  .toFile('public/apple-touch-icon.png');
