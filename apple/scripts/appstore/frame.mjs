// Frames the raw captures for the App Store: a headline and a line under
// it, the screenshot in a plain device outline, on Correspondent's indigo
// (night shots on the Night desk ink). Output is the raw capture's native
// size, sRGB PNG without alpha.
//
//   node scripts/appstore/frame.mjs <raw dir> <out dir>
//
// <raw dir> holds iphone/, ipad/ and mac/ from capture.sh and
// capture-mac.sh. Renders with playwright-core (from ui/node_modules) and
// the installed Google Chrome; flattens with ImageMagick.
import { createRequire } from 'node:module'
import { execFileSync } from 'node:child_process'
import { existsSync, mkdirSync, readFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const repo = resolve(here, '../../..')
const { chromium } = createRequire(join(repo, 'ui/package.json'))('playwright-core')
const [raw, out] = process.argv.slice(2).map((p) => resolve(p))
if (!raw || !out) throw new Error('usage: frame.mjs <raw dir> <out dir>')

const shots = [
  ['iphone/01-unread', 'Every feed, newest first.', 'Articles arrive at the top, with the time they came in.'],
  ['iphone/02-article', 'Reading, without the clutter.', 'Clean text, set in Newsreader, with the pictures that belong.'],
  ['iphone/03-feeds', 'Your sources, in folders.', 'Unread counts at a glance. Quiet and failing feeds stand out.'],
  ['iphone/04-subscriptions', 'Keep your feeds healthy.', 'See which feeds are failing, paused or gone quiet, and how often each one posts.'],
  ['iphone/05-night', 'Easy on the eyes at night.', 'Day, evening and night themes, or let them follow the sun.'],
  ['iphone/06-settings', 'Make it yours.', 'Themes, reading size and app icons, on your own server.'],
  ['iphone/07-folder', 'One folder, one list.', 'Open a folder or a single feed, and switch between unread and all.'],
  ['iphone/08-search', 'Find anything you’ve read.', 'Search the full text of articles as you type, or jump to any feed.'],
  ['ipad/01-ipad', 'A desk for your reading.', 'Folders, articles and the story itself, side by side.'],
  ['ipad/02-ipad-night', 'Easy on the eyes at night.', 'Day, evening and night themes, or let them follow the sun.'],
  ['mac/01-mac', 'At home on the Mac.', 'Three columns, keyboard shortcuts, and Emacs keys if you like them.'],
  ['mac/02-mac-night', 'Easy on the eyes at night.', 'Day, evening and night themes, or let them follow the sun.'],
]

// CSS layout per device, in CSS pixels; the page renders at the capture's
// own scale, so the output is the capture's size.
const devices = {
  iphone: { scale: 3, width: 320, bezel: 10, radius: 62, top: 236, head: 36, sub: 17 },
  ipad: { scale: 2, width: 800, bezel: 16, radius: 46, top: 250, head: 58, sub: 24 },
  mac: { width: 1120, bezel: 0, radius: 12, top: 178, head: 46, sub: 20 },
}

const font = (f) => pathToFileURL(join(repo, 'ui/public/fonts', f)).href
const page = (img, w, h, d, head, sub, night) => `<!doctype html><meta charset="utf-8"><style>
@font-face { font-family: Newsreader; src: url(${font('Newsreader.ttf')}); font-weight: 200 800; }
@font-face { font-family: Schibsted; src: url(${font('SchibstedGrotesk.ttf')}); font-weight: 400 900; }
* { margin: 0; box-sizing: border-box; }
html, body { width: ${w}px; height: ${h}px; overflow: hidden; }
body { background: ${night ? '#141a25' : '#2742c7'}; color: ${night ? '#e3e7ef' : '#fff'};
  text-align: center; -webkit-font-smoothing: antialiased; }
.text { position: absolute; top: 0; left: 0; right: 0; height: ${d.top}px; display: flex; flex-direction: column;
  justify-content: center; align-items: center; padding: 0 ${Math.round(w * 0.08)}px; gap: ${Math.round(d.sub * 0.6)}px; }
h1 { font: 600 ${d.head}px/1.08 Newsreader, serif; letter-spacing: -0.01em; text-wrap: balance; }
p { font: 400 ${d.sub}px/1.4 Schibsted, sans-serif; opacity: ${night ? 0.72 : 0.84}; max-width: 30em; text-wrap: balance; }
.device { position: absolute; top: ${d.top}px; left: ${(w - d.width) / 2}px; width: ${d.width}px; padding: ${d.bezel}px;
  border-radius: ${d.radius}px; background: #11151f; box-shadow: 0 ${d.width / 30}px ${d.width / 12}px rgb(0 0 0 / ${night ? 0.5 : 0.28}); }
.device.window { padding: 0; background: none; box-shadow: none; filter: drop-shadow(0 18px 40px rgb(0 0 0 / ${night ? 0.6 : 0.32})); }
img { display: block; width: 100%; border-radius: ${Math.max(d.radius - d.bezel, 0)}px; }
.window img { border-radius: ${d.radius}px; }
</style><div class="text"><h1>${head}</h1><p>${sub}</p></div>
<div class="device${d.bezel ? '' : ' window'}"><img src="${img}"></div>`

mkdirSync(out, { recursive: true })
const browser = await chromium.launch({ channel: 'chrome' })
for (const [name, head, sub] of shots) {
  const file = join(raw, `${name}.png`)
  if (!existsSync(file)) { console.log(`skip ${name}: no capture`); continue }
  const kind = name.split('/')[0]
  const size = execFileSync('sips', ['-g', 'pixelWidth', '-g', 'pixelHeight', file]).toString()
  const [pw, ph] = [/pixelWidth: (\d+)/, /pixelHeight: (\d+)/].map((r) => Number(size.match(r)[1]))
  // The Mac window comes at the display's scale: 1440 points wide.
  const d = { ...devices[kind], scale: devices[kind].scale ?? pw / 1440 }
  const [w, h] = kind === 'mac' ? [1440, 900] : [pw / d.scale, ph / d.scale]
  const ctx = await browser.newContext({ viewport: { width: w, height: h }, deviceScaleFactor: d.scale })
  const tab = await ctx.newPage()
  const img = `data:image/png;base64,${readFileSync(file).toString('base64')}`
  await tab.setContent(page(img, w, h, d, head, sub, /night/.test(name)))
  await tab.evaluate(() => document.fonts.ready)
  const png = await tab.screenshot({ type: 'png' })
  await ctx.close()
  const dest = join(out, `${name.replace('/', '-')}.png`)
  execFileSync('magick', ['png:-', '-background', 'white', '-alpha', 'remove', '-alpha', 'off', '-colorspace', 'sRGB', `PNG24:${dest}`], { input: png })
  console.log(dest.slice(out.length + 1), `${w * d.scale}x${h * d.scale}`)
}
await browser.close()
