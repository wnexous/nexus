// Installs Google's agy, the newest there is, as its own installer does
// (antigravity.google/cli/install.sh): the manifest of the platform names the
// archive and its SHA-512, which is checked before the command is taken out.
// Run at the build: node install-agy.mjs <manifest.json> <folder>.
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { chmodSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

const [manifest, folder] = process.argv.slice(2)
const { version, url, sha512 } = JSON.parse(readFileSync(manifest, 'utf8'))
if (!url || !sha512) throw new Error('the manifest names no archive')
const response = await fetch(url)
if (!response.ok) throw new Error(`downloading agy ${version}: ${response.status}`)
const archive = Buffer.from(await response.arrayBuffer())
if (createHash('sha512').update(archive).digest('hex') !== sha512) throw new Error(`agy ${version}: the archive isn't the one the manifest names`)
mkdirSync(folder, { recursive: true })
const file = join(folder, 'agy.tar.gz')
writeFileSync(file, archive)
execFileSync('tar', ['-xzf', file, '-C', folder, 'antigravity'])
execFileSync('mv', [join(folder, 'antigravity'), join(folder, 'agy')])
execFileSync('rm', [file])
chmodSync(join(folder, 'agy'), 0o755)
console.log(`agy ${version} installed in ${folder}`)
