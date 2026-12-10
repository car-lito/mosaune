// Construit le laboratoire d'extensions (extension-kit/cmd/lab) depuis une
// copie neuve du dépôt (#31) : d'abord les programmes WASI qu'il embarque
// (modules officiels déclarés dans modules/bundled.go, fournisseur TMDB et
// démonstration), puis les exécutables Windows amd64, Linux amd64 et
// Linux arm64, sans CGO, dans build/. Enfin, le laboratoire de la machine
// courante exécute un court scénario parallèle pour vérifier qu'il fonctionne.
//
// Usage : node scripts/build-lab.mjs [--no-run]
// La variable MOSAUNE_GO peut désigner un Go précis.
import { spawnSync } from 'node:child_process';
import { mkdirSync } from 'node:fs';
import { resolve, dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { buildBundledWasm } from './build-bundled-wasm.mjs';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const kit = join(root, 'extension-kit');
const go = process.env.MOSAUNE_GO || 'go';
const args = process.argv.slice(2);
if (args.some(arg => arg !== '--no-run')) {
  console.error('Usage : node scripts/build-lab.mjs [--no-run]');
  process.exit(2);
}
const env = { ...process.env, CGO_ENABLED: '0', GOTELEMETRY: 'off', GOOS: '', GOARCH: '' };

function run(command, commandArgs, extra = {}) {
  console.log(`> extension-kit : ${command === go ? 'go' : command} ${commandArgs.join(' ')}`);
  const result = spawnSync(command, commandArgs, { cwd: kit, env: { ...env, ...extra }, stdio: 'inherit', windowsHide: true });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(`La commande a échoué (${result.status ?? result.signal}).`);
}
function wasm(output, source) {
  run(go, ['build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', output, source], { GOOS: 'wasip1', GOARCH: 'wasm' });
}
function host() {
  const result = spawnSync(go, ['env', 'GOOS', 'GOARCH'], { cwd: kit, env, encoding: 'utf8', windowsHide: true });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error('Go est introuvable ou inutilisable.');
  const [os, arch] = result.stdout.trim().split(/\s+/);
  return { os, arch };
}

try {
  const current = host();
  // 1. Programmes embarqués : la liste vient de modules/bundled.go, comme
  // pour le serveur, afin qu'un module ajouté ne puisse pas être oublié.
  buildBundledWasm(wasm);
  wasm('examples/demo/provider.wasm', './examples/demo/source');
  // 2. Exécutables du laboratoire.
  mkdirSync(join(root, 'build'), { recursive: true });
  const outputs = {};
  for (const [os, arch, suffix] of [['windows', 'amd64', '.exe'], ['linux', 'amd64', ''], ['linux', 'arm64', '']]) {
    const output = `../build/mosaune-extension-lab-${os}-${arch}${suffix}`;
    run(go, ['build', '-trimpath', '-buildvcs=false', '-ldflags=-s -w', '-o', output, './cmd/lab'], { GOOS: os, GOARCH: arch });
    outputs[`${os}/${arch}`] = output;
  }
  // 3. Court essai du scénario parallèle sur la machine courante. Les
  // mesures de référence se font sur le Pi (lot 5c), pas ici.
  const local = outputs[`${current.os}/${current.arch}`];
  if (args.includes('--no-run')) {
    console.log('Essai du laboratoire non demandé.');
  } else if (!local) {
    console.log(`Aucun laboratoire construit pour ${current.os}/${current.arch} : essai non exécuté.`);
  } else {
    run(resolve(kit, local), ['-parallel', '-engines', '1', '-calls', '2']);
  }
  console.log('Laboratoire construit dans build/ (Windows amd64, Linux amd64, Linux arm64).');
} catch (error) {
  console.error(error.message);
  process.exitCode = 1;
}
