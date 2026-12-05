// Guards the first-load split: page chunks and chart.js stay out of the entry
// graph, and every routed screen loads on demand. Run after `vite build`; it
// reads the manifest that build writes.
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const manifestPath = join(root, 'dist', '.vite', 'manifest.json')

const MIN_PAGE_CHUNKS = 10
// Chart.js keeps this property name through minification, so its presence marks
// the chunks that carry the library. Rollup inlines Chart.js into the MyHours
// chunk, so the manifest alone cannot show where it landed.
const CHART_MARKER = '_chartjs'

const failures = []
function fail(message) {
  failures.push(message)
}

let manifest
try {
  manifest = JSON.parse(readFileSync(manifestPath, 'utf8'))
} catch (error) {
  console.error(`check-bundle: cannot read ${manifestPath}: ${error.message}`)
  process.exit(1)
}

// The Go shell renders dist/index.html as an html/template. Vite must keep the
// actions in the build, or the embedded binary would ship them as literal text.
const indexHTML = readFileSync(join(root, 'dist', 'index.html'), 'utf8')
for (const action of ['{{.Origin}}', '{{.Head}}', '{{.Bootstrap}}']) {
  if (!indexHTML.includes(action)) fail(`dist/index.html is missing the ${action} template action`)
}

// Manifest keys are either a source path (page chunks) or the emitted file name
// (shared chunks); resolve both.
const byKey = new Map(Object.entries(manifest))
const byFile = new Map(Object.values(manifest).map((chunk) => [chunk.file, chunk]))
function chunkFor(ref) {
  return byKey.get(ref) ?? byFile.get(ref)
}

const entry = Object.values(manifest).find(
  (chunk) => chunk.isEntry && (chunk.src === 'index.html' || chunk.src?.endsWith('src/main.ts')),
)
if (!entry) {
  console.error('check-bundle: no entry chunk in the manifest')
  process.exit(1)
}

// Every chunk reachable from `start` by following the named edges. Edges name a
// manifest key, so they are resolved through chunkFor().
function reachable(start, edges) {
  const found = new Map([[start.file, start]])
  const queue = [start]
  while (queue.length > 0) {
    const chunk = queue.pop()
    for (const edge of edges) {
      for (const ref of chunk[edge] ?? []) {
        const next = chunkFor(ref)
        if (!next || found.has(next.file)) continue
        found.set(next.file, next)
        queue.push(next)
      }
    }
  }
  return [...found.values()]
}

const sizeOf = (chunk) => readFileSync(join(root, 'dist', chunk.file), 'utf8')

const initialChunks = reachable(entry, ['imports'])
for (const chunk of initialChunks) {
  const src = chunk.src ?? chunk.file
  if (src.includes('pages/') || src.includes('chart.js')) {
    fail(`${src} is in the initial bundle; it must load on demand`)
  }
  if (sizeOf(chunk).includes(CHART_MARKER)) {
    fail(`${chunk.file} carries chart.js in the initial bundle`)
  }
}

// Everything the router can reach after a dynamic import, plus whatever those
// chunks import statically.
const dynamicChunks = reachable(entry, ['dynamicImports', 'imports']).filter(
  (chunk) => chunk.file !== entry.file && !initialChunks.some((initial) => initial.file === chunk.file),
)
const pageChunks = dynamicChunks.filter((chunk) => chunk.src?.includes('pages/'))
if (pageChunks.length < MIN_PAGE_CHUNKS) {
  fail(`expected at least ${MIN_PAGE_CHUNKS} page chunks, found ${pageChunks.length}`)
}

const myHours = dynamicChunks.find((chunk) => chunk.src?.includes('pages/MyHours.svelte'))
if (!myHours) {
  fail('MyHours is not a dynamic chunk')
} else if (!sizeOf(myHours).includes(CHART_MARKER)) {
  fail(`${myHours.file} does not carry chart.js`)
}

if (failures.length > 0) {
  for (const message of failures) console.error(`check-bundle: ${message}`)
  process.exit(1)
}

const initialJS = initialChunks
  .map((chunk) => `${chunk.file.replace(/^assets\//, '')} ${Math.round(sizeOf(chunk).length / 1024)} kB`)
  .join(', ')
console.log(`check-bundle: ok — ${pageChunks.length} page chunks load on demand; initial JS: ${initialJS}`)
