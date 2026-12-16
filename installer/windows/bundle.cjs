// npm's global offline install needs every runtime dependency inside the tarball.
const fs = require('node:fs')
const pkg = JSON.parse(fs.readFileSync('package.json'))
const lock = JSON.parse(fs.readFileSync('package-lock.json'))
if (pkg.version !== process.argv[2] || pkg.version !== lock.version ||
    pkg.name !== lock.name) throw Error('Unexpected srt release')
pkg.bundleDependencies = Object.keys(pkg.dependencies)
delete pkg.scripts
delete pkg.devDependencies
fs.writeFileSync('package.json', JSON.stringify(pkg, null, 2))
