import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const sourceRoot = path.join(frontendRoot, 'src')
const vueFiles = []
const jsFiles = [path.join(frontendRoot, 'vite.config.js')]

function walk(dir) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const item = path.join(dir, entry.name)
    if (entry.isDirectory()) walk(item)
    else if (entry.name.endsWith('.vue')) vueFiles.push(item)
    else if (entry.name.endsWith('.js')) jsFiles.push(item)
  }
}
walk(sourceRoot)

const errors = []
function parseJavaScript(source, label) {
  const temp = path.join(os.tmpdir(), `microgarden-${path.basename(label)}-${Math.random().toString(36).slice(2)}.mjs`)
  fs.writeFileSync(temp, source)
  try {
    execFileSync(process.execPath, ['--check', temp], { stdio: 'pipe' })
  } catch (error) {
    errors.push(`${label}: script parse failed\n${error.stderr?.toString() || error.message}`)
  } finally {
    fs.rmSync(temp, { force: true })
  }
}
function checkImports(source, filename) {
  for (const match of source.matchAll(/\b(?:import|export)\s+(?:[^'";]+?\s+from\s+)?['"]([^'"]+)['"]/g)) {
    const specifier = match[1]
    if (!specifier.startsWith('.')) continue
    const target = path.resolve(path.dirname(filename), specifier)
    if (!fs.existsSync(target)) errors.push(`${filename}: missing import ${specifier}`)
  }
}
function checkExpression(expression, label, statement = false) {
  const source = expression.trim()
  if (!source) return
  try {
    if (statement) new Function('ctx', `with(ctx){${source}}`)
    else new Function('ctx', `with(ctx){return (${source})}`)
  } catch (error) {
    errors.push(`${label}: ${error.message}\n  ${source}`)
  }
}

for (const file of jsFiles) {
  const source = fs.readFileSync(file, 'utf8')
  parseJavaScript(source, file)
  checkImports(source, file)
}

for (const file of vueFiles) {
  const source = fs.readFileSync(file, 'utf8')
  const script = source.match(/<script\s+setup(?:\s+[^>]*)?>([\s\S]*?)<\/script>/)?.[1] || ''
  parseJavaScript(script, file)
  checkImports(script, file)

  const template = source.match(/<template>([\s\S]*?)<\/template>/)?.[1] || ''
  for (const match of template.matchAll(/\{\{([\s\S]*?)\}\}/g)) checkExpression(match[1], `${file} interpolation`)
  for (const match of template.matchAll(/\s(?:v-if|v-else-if|:[\w-]+|v-bind:[\w-]+)="([^"]*)"/g)) checkExpression(match[1], `${file} binding`)
  for (const match of template.matchAll(/\sv-for="([^"]*)"/g)) {
    const parts = match[1].split(/\s+(?:in|of)\s+/)
    if (parts.length === 2) checkExpression(parts[1], `${file} v-for`)
    else errors.push(`${file}: invalid v-for ${match[1]}`)
  }
  for (const match of template.matchAll(/\s@[\w:-]+(?:\.[\w-]+)*="([^"]*)"/g)) checkExpression(match[1], `${file} event`, true)
  for (const match of template.matchAll(/\sv-model(?:\.[\w-]+)*="([^"]*)"/g)) checkExpression(`${match[1]} = ${match[1]}`, `${file} v-model`, true)
}

if (errors.length) {
  console.error(errors.join('\n\n'))
  process.exit(1)
}
console.log(`checked ${vueFiles.length} Vue components and ${jsFiles.length} JavaScript modules`)
