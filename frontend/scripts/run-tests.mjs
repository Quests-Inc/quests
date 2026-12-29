// Запускает тесты по группам; компонентные — каждый файл в своём процессе: `mock.module` в bun действует на весь процесс
// и просачивался бы из одного файла в другой (подмена API-клиента меняла бы поведение чужих тестов).
import { readdirSync } from 'node:fs'
import { join } from 'node:path'

const root = new URL('..', import.meta.url).pathname
const args = process.argv.slice(2)

const allGroups = [
  {
    name: 'unit',
    args: ['tests/unit'],
    perFile: false,
  },
  {
    name: 'components',
    args: ['--conditions', 'browser', '--preload', './tests/components/setup.ts'],
    dir: 'tests/components',
    perFile: true,
  },
  {
    name: 'security',
    args: ['--conditions', 'browser', '--preload', './tests/security/setup.ts'],
    dir: 'tests/security',
    perFile: true,
  },
]

function collectTests(relDir) {
  const out = []
  for (const entry of readdirSync(join(root, relDir), { withFileTypes: true })) {
    const rel = `${relDir}/${entry.name}`
    if (entry.isDirectory()) out.push(...collectTests(rel))
    else if (entry.name.endsWith('.test.ts') || entry.name.endsWith('.test.mjs')) out.push(rel)
  }
  return out.sort()
}

// Support passing either a group name ("unit" | "components" | "security") or explicit file paths.
let groups = allGroups
let explicitFiles = []
if (args.length === 1 && allGroups.some((g) => g.name === args[0])) {
  groups = allGroups.filter((g) => g.name === args[0])
} else if (args.length > 0 && args.every((a) => a.startsWith('tests/'))) {
  explicitFiles = args
  groups = []
} else if (args.length > 0) {
  console.error(`неизвестная группа тестов: ${args.join(' ')} (доступны: ${allGroups.map((g) => g.name).join(', ')})`)
  process.exit(1)
}

let failed = 0
let ran = 0

function runOne(label, bunArgs) {
  ran++
  const p = Bun.spawnSync(['bun', 'test', ...bunArgs], {
    cwd: root,
    stdout: 'pipe',
    stderr: 'pipe',
    timeout: 120_000,
    killSignal: 'SIGKILL',
  })
  const out = p.stdout.toString() + p.stderr.toString()
  if (p.exitCode !== 0) {
    failed++
    const hung = p.exitCode === null || p.signalCode === 'SIGKILL'
    console.error(
      `\n✗ ${label}${hung ? ' — ЗАВИС (больше 120 с: похоже на зацикленный эффект)' : ''}\n${out}`
    )
  } else {
    const m = /(\d+) pass/.exec(out)
    console.log(`✓ ${label} — ${m ? m[1] : '?'} pass`)
  }
}

for (const file of explicitFiles) {
  const g = allGroups.find((x) => x.dir && file.startsWith(`${x.dir}/`))
  runOne(file, g ? [...g.args, file] : [file])
}

for (const g of groups) {
  const targets = g.perFile ? collectTests(g.dir) : [null]
  if (g.perFile && targets.length === 0) {
    console.error(`в группе ${g.name} не найдено ни одного теста`)
    process.exit(1)
  }
  for (const target of targets) {
    const bunArgs = g.perFile ? [...g.args, target] : g.args
    runOne(`${g.name}${target ? ` · ${target.split('/').pop()}` : ''}`, bunArgs)
  }
}

if (ran === 0) {
  console.error('не запущено ни одного теста')
  process.exit(1)
}
if (failed) {
  console.error(`\nтестов-групп с ошибками: ${failed}`)
  process.exit(1)
}
