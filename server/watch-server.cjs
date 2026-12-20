// 守护 server 进程，挂了就重启
// 直接用 PowerShell while 循环，每 3 秒检查一次
const { spawn } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');

const EXE = path.join(__dirname, 'bin', 'server.exe');
const OUT = path.join(__dirname, 'data', 'server.out.log');
const ERR = path.join(__dirname, 'data', 'server.err.log');

function log(msg) {
  const line = `[${new Date().toISOString()}] ${msg}\n`;
  fs.appendFileSync(path.join(__dirname, 'data', 'watcher.log'), line);
  console.log(msg);
}

let child = null;

function start() {
  log('STARTING server.exe');
  child = spawn(EXE, [], {
    cwd: path.join(__dirname, 'bin'),
    stdio: ['ignore', fs.openSync(OUT, 'a'), fs.openSync(ERR, 'a')],
    windowsHide: false,
    detached: false,
  });
  child.on('exit', (code, sig) => {
    log(`SERVER EXITED code=${code} signal=${sig}`);
    child = null;
    setTimeout(start, 1500);
  });
  child.on('error', (err) => {
    log(`SPAWN ERROR: ${err.message}`);
    child = null;
    setTimeout(start, 1500);
  });
  log(`PID=${child.pid}`);
}

start();

// 保活
setInterval(() => {}, 1 << 30);
