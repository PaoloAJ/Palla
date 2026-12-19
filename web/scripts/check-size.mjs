// Fails the build when the client gallery entry grows past its gzip budget.
// Font files are separate assets and are not counted.
import { readFileSync } from 'node:fs'
import { gzipSync } from 'node:zlib'

const dist = new URL('../dist/', import.meta.url)
const budget = { js: 10240, css: 8192 }

const manifest = JSON.parse(readFileSync(new URL('.vite/manifest.json', dist), 'utf8'))
if (!manifest['src/client/main.ts']) {
  console.error('client entry src/client/main.ts missing from manifest')
  process.exit(1)
}

const gz = (file) => gzipSync(readFileSync(new URL(file, dist))).length

// The entry plus every chunk it imports, directly or not, loads on the page.
const chunks = []
const seen = new Set()
const walk = (key) => {
  if (seen.has(key)) return
  seen.add(key)
  const chunk = manifest[key]
  if (!chunk) {
    console.error(`manifest has no chunk ${key}`)
    process.exit(1)
  }
  chunks.push(chunk)
  for (const dep of chunk.imports ?? []) walk(dep)
}
walk('src/client/main.ts')

const css = new Set(chunks.flatMap((c) => c.css ?? []))
const size = {
  js: chunks.reduce((sum, c) => sum + gz(c.file), 0),
  css: [...css].reduce((sum, f) => sum + gz(f), 0),
}

for (const kind of ['js', 'css']) {
  if (size[kind] > budget[kind]) {
    console.error(`client bundle over budget: ${kind} ${size[kind]} > ${budget[kind]}`)
    process.exit(1)
  }
}
console.log(`client bundle: js ${size.js} / ${budget.js}, css ${size.css} / ${budget.css} bytes gzipped (${chunks.length} chunk${chunks.length === 1 ? '' : 's'})`)
