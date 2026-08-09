import fs from 'node:fs'

const pkg = JSON.parse(fs.readFileSync(new URL('../package.json', import.meta.url), 'utf8'))
const lock = JSON.parse(fs.readFileSync(new URL('../package-lock.json', import.meta.url), 'utf8'))
const root = lock.packages?.['']
if (!root) throw new Error('package-lock.json is missing packages[""]')

function stable(value = {}) {
  return JSON.stringify(Object.fromEntries(Object.entries(value).sort(([a], [b]) => a.localeCompare(b))))
}

for (const field of ['name', 'version']) {
  if ((root[field] || '') !== (pkg[field] || '')) {
    throw new Error(`package-lock root ${field}=${JSON.stringify(root[field])} does not match package.json ${field}=${JSON.stringify(pkg[field])}`)
  }
}
for (const field of ['dependencies', 'devDependencies', 'optionalDependencies']) {
  if (stable(root[field]) !== stable(pkg[field])) {
    throw new Error(`package-lock root ${field} does not match package.json; regenerate the lockfile with the Dockerfile npm version`)
  }
}
for (const [field, dependencies] of [['dependencies', pkg.dependencies || {}], ['devDependencies', pkg.devDependencies || {}]]) {
  for (const [name, requested] of Object.entries(dependencies)) {
    const entry = lock.packages?.[`node_modules/${name}`]
    if (!entry) throw new Error(`package-lock is missing direct ${field} entry node_modules/${name}`)
    if (/^\d+\.\d+\.\d+(?:[-+].*)?$/.test(requested) && entry.version !== requested) {
      throw new Error(`package-lock ${name}@${entry.version} does not match exact requested version ${requested}`)
    }
  }
}
console.log('package.json and package-lock.json direct dependency metadata agree')
