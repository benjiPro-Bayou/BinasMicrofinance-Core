// Draws the woven lines of the look as white pictures in assets/. The app gives them their color.
// As pictures they are much lighter for the phone than long drawn lines. Needs Playwright: node scripts/draw-lines.cjs
const path = require('path');
const { chromium } = require('playwright');

function waves(w, h, a0, a1, T, n = 13, step = 2) {
  let d = '';
  for (let q = 0; q < n; q++) {
    const ph = (q * Math.PI) / n;
    for (let x = 0; x <= w; x += step) {
      const A = a0 + (a1 - a0) * (0.5 - 0.5 * Math.cos(Math.PI * Math.min(1, (x / w) * 1.05)));
      const y = h * 0.44 + A * Math.sin((2 * Math.PI * x) / T + ph) * Math.cos(ph * 0.9);
      d += `${x ? 'L' : 'M'}${x} ${y.toFixed(2)}`;
    }
  }
  return `<svg xmlns="http://www.w3.org/2000/svg" width="100%" viewBox="0 0 ${w} ${h}"><defs><linearGradient id="g" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="${w}" y2="0"><stop offset=".12" stop-color="#fff" stop-opacity="0"/><stop offset=".72" stop-color="#fff"/></linearGradient></defs><path d="${d}" fill="none" stroke="url(#g)" stroke-width=".7"/></svg>`;
}
function rosette(points, turns) {
  let d = '';
  for (let q = 0; q < turns; q++) {
    const f = (q * 2 * Math.PI) / points / turns;
    for (let i = 0; i <= 720; i++) {
      const t = (i * 2 * Math.PI) / 720;
      const r = 100 * (0.74 + 0.25 * Math.cos(points * t + f * points));
      d += `${i ? 'L' : 'M'}${(100 + r * Math.cos(t)).toFixed(2)} ${(100 + r * Math.sin(t)).toFixed(2)}`;
    }
    d += 'Z';
  }
  return `<svg xmlns="http://www.w3.org/2000/svg" width="100%" viewBox="0 0 200 200"><path d="${d}" fill="none" stroke="#fff" stroke-width=".5"/></svg>`;
}
const PICTURES = [
  ['waves-hero', 1170, 750, waves(390, 250, 1, 80, 300)],
  ['waves-card', 816, 480, waves(272, 160, 6, 58, 210)],
  ['rosette', 1000, 1000, rosette(9, 7)],
  ['seal', 288, 288, rosette(12, 5)],
];
(async () => {
  const browser = await chromium.launch();
  for (const [name, width, height, svg] of PICTURES) {
    const page = await browser.newPage({ viewport: { width, height } });
    await page.setContent(`<style>body{margin:0}svg{display:block}</style>${svg}`);
    await page.screenshot({ path: path.join(__dirname, '../assets', `${name}.png`), omitBackground: true });
  }
  await browser.close();
})();
