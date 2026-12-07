// 小程序体验版上传脚本：由后端通过 stdin 传入参数，使用 miniprogram-ci 上传。
// 入参：{ appid, projectPath, privateKeyPath, version, desc }
// 输出：最后一行输出 {"ok":true} 或 {"ok":false,"error":"..."}。
import ci from 'miniprogram-ci'

function readStdin() {
  return new Promise((resolve, reject) => {
    let raw = ''
    process.stdin.setEncoding('utf8')
    process.stdin.on('data', (chunk) => {
      raw += chunk
    })
    process.stdin.on('end', () => resolve(raw))
    process.stdin.on('error', reject)
  })
}

async function main() {
  const input = JSON.parse(await readStdin())
  const { appid, projectPath, privateKeyPath, version, desc } = input
  if (!appid || !projectPath || !privateKeyPath || !version) {
    throw new Error('缺少上传参数（appid / projectPath / privateKeyPath / version）')
  }
  const project = new ci.Project({
    appid,
    type: 'miniProgram',
    projectPath,
    privateKeyPath,
    ignores: ['node_modules/**/*', '.git/**/*'],
  })
  await ci.upload({
    project,
    version,
    desc: desc || '',
    setting: { es6: true, minify: true, autoPrefixWXSS: true },
    onProgressUpdate: (task) => {
      const label = typeof task === 'string' ? task : task && task._msg
      if (label) process.stderr.write(`[upload] ${label}\n`)
    },
  })
  process.stdout.write(JSON.stringify({ ok: true }))
}

main().catch((err) => {
  const message = (err && (err.message || err.errMsg)) || String(err)
  process.stdout.write(JSON.stringify({ ok: false, error: message }))
})
