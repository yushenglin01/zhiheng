'use strict'
const { build, Platform, Arch } = require('electron-builder')
const { Resvg } = require('@resvg/resvg-js')
const { createHash } = require('node:crypto')
const { execFileSync } = require('node:child_process')
const { mkdirSync, writeFileSync, readFileSync, copyFileSync, statSync, existsSync } = require('node:fs')
const { join, resolve, basename, dirname } = require('node:path')
const meta = require('../package.json')

const project = resolve(__dirname, '..')
const root = resolve(project, '..')
const dist = join(project, 'dist')
const assets = join(dist, 'icons')
const output = join(root, 'artifacts', 'desktop')
const available = ['darwin-arm64', 'darwin-amd64', 'windows-amd64']
const dirOnly = process.argv.includes('--dir')
const args = process.argv.slice(2).filter((arg) => arg !== '--dir')
const targets = args.length
  ? args
  : [
      process.platform === 'win32'
        ? 'windows-amd64'
        : 'darwin-' + (process.arch === 'arm64' ? 'arm64' : 'amd64'),
    ]
const electronVersion = meta.devDependencies.electron
const nsisVersion = '1.2.1'
const checksum = (file) => createHash('sha256').update(readFileSync(file)).digest('hex')

async function useNativeNsis() {
  // The .cmd wrapper re-parses quoted version strings and Unicode paths.
  // Resolve the pinned bundle, then let builder pass argv directly to its EXE.
  const { getMakeNsisPath } = require('app-builder-lib/out/toolsets/windows')
  const compiler = await getMakeNsisPath(nsisVersion)
  if (basename(compiler.path).toLowerCase() === 'makensis.cmd') {
    const dir = join(dirname(compiler.path), 'windows')
    process.env.ELECTRON_BUILDER_NSIS_DIR = dir
    process.env.ELECTRON_BUILDER_NSIS_RESOURCES_DIR ||= dir
  }
  const native = await getMakeNsisPath(nsisVersion)
  if (basename(native.path).toLowerCase() !== 'makensis.exe' || !statSync(native.path).isFile())
    throw new Error('未找到 Windows 原生 NSIS 编译器')
}

function createIcons() {
  mkdirSync(assets, { recursive: true })
  const svg = readFileSync(join(root, 'web/public/mark.svg'), 'utf8')
  function render(svg, width, name) {
    const png = new Resvg(svg, { fitTo: { mode: 'width', value: width } }).render().asPng()
    writeFileSync(join(assets, name), png)
  }
  render(svg, 64, 'tray.png')
  render(svg.replaceAll(/fill="#[0-9a-fA-F]+"/g, 'fill="#000000"'), 36, 'trayTemplate.png')
  const body = svg.slice(svg.indexOf('<path'), svg.indexOf('</svg>'))
  render(
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="1024" height="1024"><rect x="5" y="5" width="90" height="90" rx="21" fill="#fff" stroke="#e4e7fa" stroke-width=".7"/><g transform="translate(18 18) scale(1.6)">' +
      body +
      '</g></svg>',
    1024,
    'icon.png',
  )
}

function electronDist(platform, arch) {
  const dir = process.env.ZH_ELECTRON_CACHE
  if (!dir) return
  const name = 'electron-v' + electronVersion + '-' + platform + '-' + arch + '.zip'
  const file = resolve(dir, name)
  if (checksum(file) !== require('electron/checksums.json')[name])
    throw new Error('Electron 运行包校验失败 ' + name)
  return file
}

async function pack(target) {
  const [goos, goarch] = target.split('-')
  const mac = goos === 'darwin'
  const arch = goarch === 'amd64' ? 'x64' : 'arm64'
  const host = join(dist, 'host', target, 'zhiheng-host' + (mac ? '' : '.exe'))
  mkdirSync(join(dist, 'host', target), { recursive: true })
  execFileSync(
    'go',
    [
      'build',
      '-tags',
      'nomsgpack',
      '-trimpath',
      '-buildvcs=auto',
      '-ldflags=-s -w',
      '-o',
      host,
      './cmd/desktop',
    ],
    { cwd: root, env: { ...process.env, GOOS: goos, GOARCH: goarch, CGO_ENABLED: '0' }, stdio: 'inherit' },
  )
  const directory = join(dist, 'package', target)
  const name = 'Zhiheng-' + meta.version + '-' + (mac ? 'macOS-' : 'Windows-') + arch
  const config = {
    appId: 'com.zhiheng.desktop',
    productName: meta.productName,
    electronVersion,
    electronDist: electronDist(mac ? 'darwin' : 'win32', arch),
    directories: { output: directory, buildResources: assets },
    files: ['app/**', 'package.json'],
    asar: true,
    npmRebuild: false,
    extraResources: [
      { from: host, to: basename(host) },
      { from: join(root, 'web/public/mark.svg'), to: 'mark.svg' },
      ...['tray.png', 'trayTemplate.png'].map((file) => ({ from: join(assets, file), to: file })),
    ],
    electronFuses: {
      runAsNode: false,
      enableCookieEncryption: true,
      enableNodeOptionsEnvironmentVariable: false,
      enableNodeCliInspectArguments: false,
      onlyLoadAppFromAsar: true,
      enableEmbeddedAsarIntegrityValidation: true,
      grantFileProtocolExtraPrivileges: false,
    },
    compression: 'normal',
    publish: null,
    artifactName: name + '.${ext}',
    mac: {
      category: 'public.app-category.business',
      identity: '-',
      hardenedRuntime: false,
      notarize: false,
      icon: join(assets, 'icon.png'),
      electronLanguages: ['en', 'zh_CN', 'zh_TW'],
    },
    dmg: {
      title: '知衡 ' + meta.version + ' ' + arch,
      backgroundColor: '#f5f6ff',
      window: { width: 530, height: 315 },
      contents: [
        { x: 134, y: 148 },
        { x: 396, y: 148, type: 'link', path: '/Applications' },
      ],
    },
    win: {
      icon: join(assets, 'icon.png'),
      signExecutable: false,
      electronLanguages: ['en-US', 'zh-CN', 'zh-TW'],
    },
    nsis: {
      oneClick: false,
      allowElevation: false,
      perMachine: false,
      allowToChangeInstallationDirectory: true,
      shortcutName: '知衡',
      installerLanguages: ['zh_CN', 'en_US'],
      language: '2052',
      runAfterFinish: false,
    },
    toolsets: { nsis: nsisVersion },
  }
  if (!mac && !dirOnly && process.platform === 'win32') {
    await useNativeNsis()
    // This installer is per-user and never requests elevation.
    config.nsis.packElevateHelper = false
  }
  const kinds = dirOnly ? ['dir'] : mac ? ['dmg', 'zip'] : ['nsis', 'zip']
  const files = await build({
    projectDir: project,
    targets: (mac ? Platform.MAC : Platform.WINDOWS).createTarget(kinds, Arch[arch]),
    config,
    publish: 'never',
  })
  if (dirOnly) return
  for (const kind of kinds) {
    const artifact = name + '.' + (kind === 'nsis' ? 'exe' : kind)
    const source = files.find((file) => basename(file) === artifact)
    if (!source || !statSync(source).size) throw new Error('未找到安装包 ' + artifact)
    const file = join(output, artifact)
    copyFileSync(source, file)
    writeFileSync(file + '.sha256', checksum(file) + '  ' + artifact + '\n')
    console.log('已验证构建产物', artifact)
  }
}

async function main() {
  if (targets.some((t) => !available.includes(t))) throw new Error('选择 ' + available.join(' / '))
  if (targets.some((t) => t.startsWith('darwin-')) && process.platform !== 'darwin')
    throw new Error('macOS 包须在 Mac 构建')
  if (!existsSync(join(root, 'internal/ui/assets/index.html'))) throw new Error('请先运行 make ui')
  const go = readFileSync(join(root, 'internal/desktoprelease/package.go'), 'utf8')
  const lock = require('../package-lock.json')
  if (
    !go.split(/\r?\n/).includes('const Version = "' + meta.version + '"') ||
    lock.version !== meta.version ||
    lock.packages[''].version !== meta.version
  )
    throw new Error('桌面安装包、锁文件与更新程序的版本不一致')
  mkdirSync(output, { recursive: true })
  createIcons()
  for (const target of targets) await pack(target)
}
main().catch((err) => {
  console.error(err)
  process.exitCode = 1
  // Keep the failure status even when a packaging subprocess exits later.
  process.on('exit', () => (process.exitCode = 1))
})
