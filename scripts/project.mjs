// Entrée commune aux postes de développement et à GitHub Actions.
// Les commandes sont bornées : aucun serveur personnel n'est lancé ou arrêté.
import { spawnSync } from 'node:child_process';
import { closeSync, mkdirSync, openSync, readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { resolve, dirname, relative, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createHash } from 'node:crypto';
import { buildNotices } from './build-notices.mjs';
import { buildRecognitionRepository } from './build-recognition-repository.mjs';
import { buildBundledWasm } from './build-bundled-wasm.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const go = process.env.MOSAUNE_GO || 'go';
const env = { ...process.env, CGO_ENABLED: '0', GOTELEMETRY: 'off', GOOS: '', GOARCH: '' };
const mode = process.argv[2];
if (!['check', 'build', 'ci'].includes(mode)) {
  console.error('Usage : node scripts/project.mjs check|build|ci');
  process.exit(2);
}
function run(command, args, directory = root, extra = {}) {
  console.log(`\n> ${relative(root, directory) || '.'} : ${command === go ? 'go' : 'node'} ${args.join(' ')}`);
  const result = spawnSync(command, args, { cwd: directory, env: { ...env, ...extra }, stdio: 'inherit', windowsHide: true });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(`La commande a échoué (${result.status ?? result.signal}).`);
}
// With MOSAUNE_TEST_LOG=<folder>, the Go suites run verbosely (each test with
// its duration) into <folder>/go-test-<suite>.log; the console keeps the
// package summary, plus the end of the log on failure.
function goTest(directory, timeout) {
  const args = ['test', '-timeout', timeout, './...'];
  const folder = process.env.MOSAUNE_TEST_LOG;
  if (!folder) return run(go, args, directory);
  const logs = resolve(root, folder);
  mkdirSync(logs, { recursive: true });
  const file = join(logs, `go-test-${relative(root, directory) || 'root'}.log`);
  console.log(`\n> ${relative(root, directory) || '.'} : go test -v -timeout ${timeout} ./... (journal : ${relative(root, file)})`);
  const out = openSync(file, 'w');
  const result = spawnSync(go, ['test', '-v', '-timeout', timeout, './...'], { cwd: directory, env, stdio: ['ignore', out, out], windowsHide: true });
  closeSync(out);
  const lines = readFileSync(file, 'utf8').split(/\r?\n/);
  for (const line of lines) if (/^(ok|FAIL|\?|--- FAIL|panic:)\s/.test(line)) console.log(line);
  if (result.error) throw result.error;
  if (result.status !== 0) {
    console.log(lines.slice(-80).join('\n'));
    throw new Error(`La commande a échoué (${result.status ?? result.signal}).`);
  }
}
const kit = join(root, 'extension-kit');
function wasm(output, source) {
  run(go, ['build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', output, source], kit, { GOOS: 'wasip1', GOARCH: 'wasm' });
}
try {
  run(process.execPath, ['scripts/check-repository.mjs']);
  buildBundledWasm(wasm);
  wasm('examples/recognition/module.wasm', './examples/recognition/source');
  wasm('examples/audiotags/module.wasm', './examples/audiotags/source');
  wasm('examples/detailexperience/module.wasm', './examples/detailexperience/source');
  wasm('examples/detailheader/module.wasm', './examples/detailheader/source');
  wasm('examples/detailsections/module.wasm', './examples/detailsections/source');
  wasm('examples/detaillist/module.wasm', './examples/detaillist/source');
  wasm('examples/catalogue/module.wasm', './examples/catalogue/source');
  mkdirSync(join(root, 'build'), { recursive: true });
  run(go, ['run', './cmd/package-module', 'examples/detailexperience/extension.json', 'examples/detailexperience/module.wasm', '../build/example-detailexperience.mosaune.zip'], kit);
  run(go, ['run', './cmd/package-module', 'examples/detailheader/extension.json', 'examples/detailheader/module.wasm', '../build/example-detailheader.mosaune.zip'], kit);
  run(go, ['run', './cmd/package-module', 'examples/detailsections/extension.json', 'examples/detailsections/module.wasm', '../build/example-detailsections.mosaune.zip'], kit);
  run(go, ['run', './cmd/package-module', 'examples/detaillist/extension.json', 'examples/detaillist/module.wasm', '../build/example-detaillist.mosaune.zip'], kit);
  run(go, ['run', './cmd/package-module', 'examples/recognition/extension.json', 'examples/recognition/module.wasm', '../build/example-recognition.mosaune.zip'], kit);
  run(go, ['run', './cmd/package-module', 'examples/catalogue/extension.json', 'examples/catalogue/module.wasm', '../build/example-catalogue.mosaune.zip'], kit);
  buildRecognitionRepository(root, go, env);
  buildRecognitionRepository(root, go, env, "audiotags");
  // Le serveur embarque l'interface : elle est nécessaire même pour les tests Go.
  run(process.execPath, ['node_modules/vite/bin/vite.js', 'build']);
  if (mode !== 'build') {
    wasm('examples/demo/provider.wasm', './examples/demo/source');
    wasm('runtime/testdata/probe.wasm', './runtime/testdata/probe');
    // Version 1 recognizer fixture for compatibility tests (never shipped).
    wasm('capabilities/recognition/v1/testdata/legacy.wasm', './capabilities/recognition/v1/testdata/legacy');
    // E3 demonstration provider, two releases for update and rollback tests.
    // module-autre announces another provider identity (module collision tests).
    for (const [name, flags] of [['1.0.0', '-X main.buildVersion=1.0.0'], ['1.1.0', '-X main.buildVersion=1.1.0'], ['autre', '-X main.providerID=autre']]) run(go, ['build', '-trimpath', '-buildvcs=false', `-ldflags=-s -w ${flags}`, '-o', `examples/provider/module-${name}.wasm`, './examples/provider/source'], kit, { GOOS: 'wasip1', GOARCH: 'wasm' });
    // E3 lot 4c example request component (connector "cinedemo"), built apart
    // from the bundled one and signed by the server tests with a test key.
    wasm('examples/acquisition-connector/module.wasm', './examples/acquisition-connector/source');
    // E3 lot 2c music demonstration provider, two releases.
    for (const name of ['1.0.0', '1.1.0']) run(go, ['build', '-trimpath', '-buildvcs=false', `-ldflags=-s -w -X main.buildVersion=${name}`, '-o', `examples/music-provider/module-${name}.wasm`, './examples/music-provider/source'], kit, { GOOS: 'wasip1', GOARCH: 'wasm' });
    // TMDB module ported to the generic adapter: under an isolated test identity,
    // and as releases 0.9.0–0.9.2 for the packaging and migration tests.
    for (const [name, flags] of [['essai', '-X main.providerID=tmdb-essai'], ['0.9.0', '-X main.buildVersion=0.9.0'], ['0.9.1', '-X main.buildVersion=0.9.1'], ['0.9.2', '-X main.buildVersion=0.9.2']]) run(go, ['build', '-trimpath', '-buildvcs=false', `-ldflags=-s -w ${flags}`, '-o', `providers/tmdb/module-${name}.wasm`, './providers/tmdb/source'], kit, { GOOS: 'wasip1', GOARCH: 'wasm' });
    // MusicBrainz module ported to the generic adapter (E3 lot 2c): under an
    // isolated test identity for the comparison with the current adapter, and
    // under the official identity (1.0.0) for the migration tests.
    for (const [name, flags] of [['essai', '-X main.providerID=musicbrainz-essai'], ['1.0.0', '-X main.buildVersion=1.0.0']]) run(go, ['build', '-trimpath', '-buildvcs=false', `-ldflags=-s -w ${flags}`, '-o', `providers/musicbrainz/module-${name}.wasm`, './providers/musicbrainz/source'], kit, { GOOS: 'wasip1', GOARCH: 'wasm' });
    run(process.execPath, ['node_modules/svelte-check/bin/svelte-check', '--tsconfig', './tsconfig.json']);
    const tests = readdirSync(join(root, 'web/src')).filter(name => name.endsWith('.test.mjs')).sort().map(name => `web/src/${name}`);
    run(process.execPath, ['--test', ...tests]);
    for (const directory of [kit, root]) {
      // The server suite creates many durable SQLite catalogues and compiles WASM
      // modules; Windows runners vary (about 16 min locally, close to 30 min on
      // GitHub, #18). This is a test-suite allowance only: no product or
      // extension execution-time limit depends on it.
      goTest(directory, directory === root ? '60m' : '5m');
      run(go, ['vet', './...'], directory);
    }
  }
  if (mode !== 'check') {
    const { version } = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8'));
    const serverVersion = readFileSync(join(root, 'server/main.go'), 'utf8').match(/const version = "([^"]+)"/)?.[1];
    if (version !== serverVersion) throw new Error('La version du serveur et celle du paquet ne correspondent pas.');
    mkdirSync(join(root, 'build'), { recursive: true });
    const checksums = [];
    for (const [os, arch, suffix] of [['windows', 'amd64', '.exe'], ['linux', 'amd64', ''], ['linux', 'arm64', '']]) {
      const name = `mosaune-${version}-${os}-${arch}${suffix}`;
      run(go, ['build', '-trimpath', '-ldflags=-s -w', '-o', `build/${name}`, './server'], root, { GOOS: os, GOARCH: arch });
      const hash = createHash('sha256').update(readFileSync(join(root, 'build', name))).digest('hex');
      checksums.push(`${hash}  ${name}`);
    }
    writeFileSync(join(root, 'build', `mosaune-${version}-SHA256SUMS.txt`), `${checksums.join('\n')}\n`);
    buildNotices(root, go, env);
  }
} catch (error) {
  console.error(error.message);
  process.exitCode = 1;
}
