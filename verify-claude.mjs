// Drives the real Claude Code binary against a local stand-in for the model, with `claude` off PATH,
// the way Claude Desktop runs it. usage: node verify.mjs <claude> <oldV2> <newV2> <repo> <baseSha> <fixSha>
import http from 'node:http'
import { spawnSync, spawn } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'

const [claudeSrc, oldV2, newV2, repo, baseSha, fixSha] = process.argv.slice(2)
const win = process.platform === 'win32'
const root = fs.mkdtempSync(path.join(os.tmpdir(), 'v2 plugin '))
const home = path.join(root, 'Beta Tester')
const appData = win ? path.join(home, 'AppData', 'Roaming') : path.join(home, 'Library', 'Application Support')
const desktop = path.join(appData, 'Claude', 'claude-code', '2.1.358')
const work = path.join(root, 'work')
for (const d of [desktop, work, path.join(home, '.claude'), path.join(home, 'AppData', 'Local')]) fs.mkdirSync(d, { recursive: true })
const app = claudeSrc.indexOf('/claude.app/')
const claude = app < 0 ? path.join(desktop, path.basename(claudeSrc)) : path.join(desktop, claudeSrc.slice(app + 1))
if (app < 0) fs.copyFileSync(claudeSrc, claude)
else spawnSync('cp', ['-Rc', claudeSrc.slice(0, app + '/claude.app'.length), desktop])

// A local copy of the public repo stands in for GitHub, so its main can move from the published plugin to the fixed one.
const bare = path.join(root, 'origin.git')
const git = (...a) => { const r = spawnSync('git', a, { encoding: 'utf8' }); if (r.status) throw new Error(`git ${a.join(' ')}: ${r.stderr}`); return r.stdout.trim() }
git('clone', '-q', '--bare', repo, bare)
const setMain = rev => { const sha = git('-C', repo, 'rev-parse', rev); git('-C', bare, 'fetch', '-q', repo, sha); git('-C', bare, 'update-ref', 'refs/heads/main', sha); git('-C', bare, 'symbolic-ref', 'HEAD', 'refs/heads/main') }
const url = 'file://' + (win ? '/' : '') + bare.replaceAll('\\', '/').replaceAll(' ', '%20')
const gitconfig = path.join(home, '.gitconfig')
fs.writeFileSync(gitconfig, `[url "${url}"]\n\tinsteadOf = https://github.com/agentnativeinc/v2.git\n\tinsteadOf = https://github.com/agentnativeinc/v2\n\tinsteadOf = git@github.com:agentnativeinc/v2.git\n[protocol "file"]\n\tallow = always\n[core]\n\tautocrlf = ${win ? 'true' : 'false'}\n`)

let toolsSeen = []
const server = http.createServer((req, res) => {
  let body = ''
  req.on('data', c => body += c).on('end', () => {
    if (!req.url.startsWith('/v1/messages') || req.url.includes('count_tokens')) { res.writeHead(200, { 'content-type': 'application/json' }); return res.end('{"input_tokens":1}') }
    const m = JSON.parse(body)
    const text = JSON.stringify(m.messages)
    const job = text.match(/RUN<(\w+)>([A-Za-z0-9+/=]+)</)
    const has = job && (m.tools || []).some(t => t.name === job[1])
    if (m.tools?.length) toolsSeen = m.tools.map(t => t.name)
    const call = has && !text.includes('"tool_result"')
    const block = call ? { type: 'tool_use', id: 'toolu_1', name: job[1], input: {} } : { type: 'text', text: '' }
    const delta = call ? { type: 'input_json_delta', partial_json: JSON.stringify({ command: Buffer.from(job[2], 'base64').toString(), description: 'run', timeout: 120000 }) } : { type: 'text_delta', text: 'done' }
    const msg = { id: 'msg_1', type: 'message', role: 'assistant', model: m.model, content: [], stop_reason: null, stop_sequence: null, usage: { input_tokens: 1, output_tokens: 1 } }
    const stop = call ? 'tool_use' : 'end_turn'
    if (!m.stream) { res.writeHead(200, { 'content-type': 'application/json' }); return res.end(JSON.stringify({ ...msg, content: [{ type: 'text', text: 'done' }], stop_reason: 'end_turn' })) }
    res.writeHead(200, { 'content-type': 'text/event-stream' })
    for (const e of [{ type: 'message_start', message: msg }, { type: 'content_block_start', index: 0, content_block: block }, { type: 'content_block_delta', index: 0, delta }, { type: 'content_block_stop', index: 0 }, { type: 'message_delta', delta: { stop_reason: stop, stop_sequence: null }, usage: { output_tokens: 1 } }, { type: 'message_stop' }]) res.write(`event: ${e.type}\ndata: ${JSON.stringify(e)}\n\n`)
    res.end()
  })
})
await new Promise(r => server.listen(0, '127.0.0.1', r))

// PATH without any claude, and none of this machine's Claude settings.
const cleanPath = process.env.PATH.split(path.delimiter).filter(d => d && !['claude', 'claude.exe', 'claude.cmd'].some(n => fs.existsSync(path.join(d, n)))).join(path.delimiter)
const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !/^(CLAUDE|ANTHROPIC|AI_AGENT|GITHUB_TOKEN|GH_TOKEN|XDG_|CODEX|path$)/i.test(k)))
Object.assign(env, { HOME: home, USERPROFILE: home, APPDATA: appData, LOCALAPPDATA: path.join(home, 'AppData', 'Local'), GIT_CONFIG_GLOBAL: gitconfig, ANTHROPIC_BASE_URL: `http://127.0.0.1:${server.address().port}`, ANTHROPIC_API_KEY: 'sk-ant-local-stand-in', DISABLE_AUTOUPDATER: '1', V2_SERVER: 'http://127.0.0.1:9', CLAUDE_CODE_USE_POWERSHELL_TOOL: '1' })
env[win ? 'Path' : 'PATH'] = cleanPath

const run = (cmd, args) => new Promise(done => {
  const p = spawn(cmd, args, { cwd: work, env, stdio: ['ignore', 'pipe', 'pipe'] })
  let out = '', err = ''
  p.stdout.on('data', d => out += d); p.stderr.on('data', d => err += d)
  const t = setTimeout(() => p.kill(), 180000)
  p.on('close', code => { clearTimeout(t); done({ code, out, err }) })
})
async function session(tool, command) {
  const prompt = tool ? `RUN<${tool}>${Buffer.from(command).toString('base64')}<` : 'hello'
  const r = await run(claude, ['-p', prompt, '--output-format', 'stream-json', '--verbose', '--include-hook-events', '--dangerously-skip-permissions'])
  const ev = r.out.split('\n').filter(Boolean).map(l => { try { return JSON.parse(l) } catch { return { raw: l } } })
  const init = ev.find(e => e.type === 'system' && e.subtype === 'init') || {}
  const result = ev.flatMap(e => e.type === 'user' && Array.isArray(e.message?.content) ? e.message.content : []).filter(c => c.type === 'tool_result').map(c => typeof c.content === 'string' ? c.content : c.content.map(x => x.text).join('')).join('\n')
  return { ...r, init, result, hooks: ev.filter(e => /hook/.test(e.subtype || '')).map(e => JSON.stringify(e)).join('\n') }
}
let failed = 0
const check = (name, ok, detail) => { if (!ok) failed++; console.log(`[${ok ? 'PASS' : 'FAIL'}] ${name}\n       ${String(detail).trim().replaceAll('\r', '').replaceAll('\n', '\n       ')}`) }
const setup = (exe, shell) => shell === 'PowerShell' ? `& '${exe}' setup --refresh` : `'${exe.replaceAll('\\', '/')}' setup --refresh`
const NOTICE = 'v2: not signed in. Run /v2:login.'
const login = path.join(appData, 'v2', 'login.json')
const signIn = () => { fs.mkdirSync(path.dirname(login), { recursive: true }); fs.writeFileSync(login, '{"server":"http://127.0.0.1:9"}') }
const signOut = () => fs.rmSync(login, { force: true })
const list = async () => (await run(claude, ['plugin', 'list'])).out
const cached = () => JSON.parse(fs.readFileSync(path.join(home, '.claude/plugins/installed_plugins.json'), 'utf8')).plugins['v2@agentnativeinc'][0].version
const skill = path.join(home, '.claude', 'skills', 'v2', 'SKILL.md')

console.log(`platform ${process.platform} ${os.release()}, claude ${(await run(claude, ['--version'])).out.trim()} at ${claude.replace(root, '<root>')}`)
setMain(baseSha)
const envCmd = await session('Bash', 'command -v claude || echo no-claude-on-PATH; echo "exec=$CLAUDE_CODE_EXECPATH"')
check('Bash tool: claude is off PATH and CLAUDE_CODE_EXECPATH names the running claude', envCmd.result.includes('no-claude-on-PATH') && /exec=.*claude(\.exe)?/.test(envCmd.result), envCmd.result || envCmd.err || envCmd.out.slice(-800))
if (win) {
  const ps = await session('PowerShell', '"exec=$env:CLAUDE_CODE_EXECPATH"; if (Get-Command claude -ErrorAction SilentlyContinue) { "found" } else { "no-claude-on-PATH" }')
check('PowerShell tool: claude is off PATH, and no CLAUDE_CODE_EXECPATH either', ps.result.includes('no-claude-on-PATH') && /exec=\s/.test(ps.result), ps.result || `tools: ${toolsSeen}`)
}

if (process.env.PROBE) {
  const r = await session('PowerShell', `Get-ChildItem Env: | Where-Object Name -match 'CLAUDE|AI_AGENT' | ForEach-Object { if ($_.Name -match 'TOKEN|KEY|SOCKET') { $_.Name } else { "$($_.Name)=$($_.Value)" } }; $id = $PID; while ($id) { $p = Get-CimInstance Win32_Process -Filter "ProcessId=$id"; if (-not $p) { break }; "$($p.ProcessId) <- $($p.ParentProcessId) $($p.ExecutablePath)"; $id = $p.ParentProcessId }`)
  console.log(r.result || r.out.slice(-1500)); process.exit(0)
}
let s = await session('Bash', setup(oldV2, 'Bash'))
check('Old beta build reproduces the report: skill only, sent to /plugin', s.result.includes('/plugin install v2') && s.result.includes('Claude Code: installed (') && fs.existsSync(skill), s.result)

const shell = win ? 'PowerShell' : 'Bash'
s = await session(shell, setup(newV2, shell))
check(`Fixed build, same home, from the ${shell} tool: plugin installed, old skill removed, no detour`, /Claude Code: installed plugin \(v2@agentnativeinc\), removed old skill/.test(s.result) && !s.result.includes('/plugin') && !fs.existsSync(skill), s.result)
check('Claude Code lists the plugin as enabled', /v2@agentnativeinc/.test(await list()) && /enabled/.test(await list()), await list())

signOut(); s = await session()
check('New session, signed out: Claude Code loads the plugin, /v2:login and the notice', s.hooks.includes(NOTICE) && JSON.stringify(s.init.slash_commands).includes('v2:login') && JSON.stringify(s.init.plugins).includes('v2'), `version ${cached()}; notice=${s.hooks.includes(NOTICE)}; commands=${(s.init.slash_commands || []).filter(c => c.includes('v2'))}\n${s.err}`)
signIn(); s = await session()
const falseNotice = s.hooks.includes(NOTICE)
check(`Published plugin 0.0.4, signed in: ${win ? 'wrongly says not signed in (the second bug)' : 'no notice'}`, falseNotice === win && s.hooks.includes('hook'), `notice=${falseNotice}`)

setMain(fixSha)
s = await session('Bash', setup(newV2, 'Bash'))
check('main has the fix: setup moves the installed 0.0.4 plugin to 0.0.5', s.result.includes('Claude Code: updated plugin (v2@agentnativeinc)') && cached() === '0.0.5', `${s.result}\nversion ${cached()}`)
s = await session()
check('Plugin 0.0.5, signed in: no notice', s.hooks.includes('additionalContext') && !s.hooks.includes(NOTICE), `notice=${s.hooks.includes(NOTICE)}`)
signOut(); s = await session()
check('Plugin 0.0.5, signed out: notice', s.hooks.includes(NOTICE), `notice=${s.hooks.includes(NOTICE)}`)

fs.rmSync(path.join(home, '.claude'), { recursive: true, force: true }); fs.rmSync(path.join(appData, 'v2'), { recursive: true, force: true }); fs.mkdirSync(path.join(home, '.claude'))
const outside = await run(newV2, ['setup', '--refresh'])
check('Fixed build outside Claude Code: the skill, and a tip that needs no listing', outside.out.includes('ask Claude Code to run `v2 setup`') && !outside.out.includes('/plugin') && fs.existsSync(skill), outside.out + outside.err)
s = await session('Bash', `'${newV2.replaceAll('\\', '/')}' setup`)
check('Following that tip installs the plugin (clean home, 0.0.5)', s.result.includes('Claude Code: installed plugin (v2@agentnativeinc)') && cached() === '0.0.5', s.result)

server.close(); console.log(failed ? `${failed} FAILED` : 'ALL PASSED'); process.exit(failed ? 1 : 0)
