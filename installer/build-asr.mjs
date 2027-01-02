// Build a standalone native helper. The upstream archive includes over a GB of unrelated models.
import {execFileSync} from 'node:child_process'
import {createHash} from 'node:crypto'
import {copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync} from 'node:fs'
import {join, resolve} from 'node:path'

const revision = '82df8aaa266baacd80f54f80459028dd24e55b31'
const digest = '3da3b4be84613ac806fccf72de932822c12010caa12cec86159f5a12e8558ec3'
const files = 'compat context fbank ffi file kernels lib lid/ffi lid/gemm lid/mod model no_std_runtime onnx par pool session text tinypar vad zapformer'.split(' ')
const bin = resolve(process.argv[2] || '.theora/bin'), licenses = resolve(process.argv[3] || '.theora/licenses')
const win = process.platform === 'win32'
const program = join(bin, win ? 'theora-asr.exe' : 'theora-asr')
mkdirSync(bin, {recursive:true})
mkdirSync(licenses, {recursive:true})
const work = mkdtempSync(resolve('.theora/asr-build-'))
try {
  mkdirSync(join(work, 'src/lid'), {recursive:true})
  const hash = createHash('sha256')
  for (const file of ['LICENSE', ...files.map(name => `src/${name}.rs`)]) {
    const data = execFileSync('curl', ['-fsSL', '--retry', '3', '--proto', '=https', `https://raw.githubusercontent.com/dkaraush/tinyasr/${revision}/${file}`])
    hash.update(file+'\0').update(data).update('\0')
    writeFileSync(join(work, file), data)
  }
  if (hash.digest('hex') !== digest) throw Error('TinyASR source SHA-256 mismatch')
  const flags = ['--edition=2024','-O','-Cpanic=abort', ...(win ? ['-Ctarget-feature=+crt-static'] : [])]
  const lib = join(work, 'libtinyasr.rlib')
  execFileSync('rustc', [...flags, '--crate-name=tinyasr', '--crate-type=rlib', '--cfg', 'feature="std"', join(work, 'src/lib.rs'), '-o', lib], {stdio:'inherit'})
  execFileSync('rustc', [...flags, '--extern', `tinyasr=${lib}`, 'installer/recognize.rs', '-o', program], {stdio:'inherit'})
  copyFileSync(join(work,'LICENSE'), join(licenses, 'TinyASR.txt'))
} finally {
  rmSync(work, {recursive:true,force:true})
}
