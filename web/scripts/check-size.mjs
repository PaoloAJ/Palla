// Fails the build when the client gallery entry grows past its gzip budget.
// Font files are separate assets and are not counted.
import { readFileSync } from 'node:fs'
import { gzipSync } from 'node:zlib'

const dist = new URL('../dist/', import.meta.url)
const budget = { js: 10240, css: 8192 }

const manifest = JSON.parse(readFileSync(new URL('.vite/manifest.json', dist), 'utf8'))
const entry = manifest['src/client/main.ts']
if (!entry) {
  console.error('client entry src/client/main.ts missing from manifest')
  process.exit(1)
}

const gz = (file) => gzipSync(readFileSync(new URL(file, dist))).length
const size = {
  js: gz(entry.file),
  css: (entry.css ?? []).reduce((sum, f) => sum + gz(f), 0),
}

for (const kind of ['js', 'css']) {
  if (size[kind] > budget[kind]) {
    console.error(`client bundle over budget: ${kind} ${size[kind]} > ${budget[kind]}`)
    process.exit(1)
  }
}
console.log(`client bundle: js ${size.js} / ${budget.js}, css ${size.css} / ${budget.css} bytes gzipped`)
