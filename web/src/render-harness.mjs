// Test support for rendered-component tests (not shipped with the interface).
// It compiles the real Svelte components and TypeScript modules of web/src
// into a temporary folder, then runs them in a Happy DOM window. Responses are
// synthetic and supplied by each test; no server, catalogue or network is used.
// Happy DOM approximates a browser: it does not prove native browser behaviour.
import {mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {dirname, join} from 'node:path';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {createRequire} from 'node:module';
import {Window} from 'happy-dom';

const source = dirname(fileURLToPath(import.meta.url));
const require = createRequire(import.meta.url);
const {compile} = require('svelte/compiler');
const ts = require('typescript');
const svelteRoot = dirname(require.resolve('svelte/package.json'));
const svelteExports = JSON.parse(readFileSync(join(svelteRoot, 'package.json'), 'utf8')).exports;

// Bare imports resolve to the browser build of Svelte, as Vite does.
function bare(specifier) {
  if (specifier !== 'svelte' && !specifier.startsWith('svelte/')) throw new Error('Import non prévu dans un composant : ' + specifier);
  const entry = svelteExports['.' + specifier.slice('svelte'.length)];
  const target = typeof entry === 'string' ? entry : entry?.browser ?? entry?.default;
  if (!target) throw new Error('Export Svelte introuvable : ' + specifier);
  return pathToFileURL(join(svelteRoot, target)).href;
}

function link(code) {
  return code
    .replace(/import\s+['"]\.[^'"]+\.css['"];?/g, '')
    .replace(/(from\s+|import\s*\(\s*|import\s+)(['"])([^'"]+)\2/g, (all, prefix, quote, file) => {
      if (!file.startsWith('.')) return prefix + quote + bare(file) + quote;
      const resolved = file.endsWith('.svelte') ? file + '.js' : file.endsWith('.ts') ? file.slice(0, -3) + '.js' : /\.[a-z]+$/.test(file) ? file : file + '.js';
      return prefix + quote + resolved + quote;
    });
}

const globals = ['window', 'document', 'navigator', 'location', 'history', 'localStorage', 'sessionStorage',
  'Node', 'Element', 'HTMLElement', 'HTMLInputElement', 'HTMLFormElement', 'HTMLButtonElement', 'HTMLSelectElement',
  'HTMLOptionElement', 'HTMLMediaElement', 'HTMLTemplateElement', 'SVGElement', 'Document', 'DocumentFragment', 'ShadowRoot',
  'Text', 'Comment', 'Event', 'CustomEvent', 'MouseEvent', 'KeyboardEvent', 'InputEvent', 'FocusEvent', 'MutationObserver',
  'ResizeObserver', 'IntersectionObserver', 'DOMParser'];

// Opens a window at `url`, compiles web/src and returns helpers. Call close()
// at the end: it unregisters globals, stops the window and removes the folder.
export async function renderEnvironment(url = 'http://mosaune.test/') {
  const out = mkdtempSync(join(tmpdir(), 'mosaune-ui-'));
  for (const name of readdirSync(source)) {
    if (!/\.(svelte|ts)$/.test(name) || name.endsWith('.d.ts')) continue;
    const text = readFileSync(join(source, name), 'utf8');
    const code = name.endsWith('.svelte')
      ? compile(text, {filename: join(source, name), generate: 'client', compatibility: {componentApi: 4}}).js.code
      : ts.transpileModule(text, {compilerOptions: {target: ts.ScriptTarget.ESNext, module: ts.ModuleKind.ESNext, verbatimModuleSyntax: false}}).outputText;
    writeFileSync(join(out, name.endsWith('.svelte') ? name + '.js' : name.slice(0, -3) + '.js'), link(code));
  }
  const win = new Window({url});
  const saved = new Map();
  const define = (key, value) => {
    saved.set(key, Object.getOwnPropertyDescriptor(globalThis, key));
    Object.defineProperty(globalThis, key, {value, writable: true, configurable: true});
  };
  for (const key of globals) if (win[key] !== undefined) define(key, key === 'window' ? win : win[key]);
  for (const key of ['getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame', 'matchMedia', 'scrollTo']) define(key, win[key].bind(win));
  define('fetch', async request => { throw new Error('Requête non prévue par le test : ' + request); });
  const {flushSync, tick} = await import(bare('svelte'));
  const settle = async () => { for (let i = 0; i < 12; i++) { await Promise.resolve(); flushSync(); await tick(); } };
  return {
    window: win,
    settle,
    // Waits at most `ms` for a condition, settling Svelte between checks.
    async until(condition, ms = 2000, label = 'condition') {
      const end = Date.now() + ms;
      for (;;) {
        await settle();
        if (condition()) return;
        if (Date.now() > end) throw new Error('Délai dépassé : ' + label);
        await new Promise(resolve => setTimeout(resolve, 10));
      }
    },
    load: name => import(pathToFileURL(join(out, name + '.js')).href).then(module => module.default),
    mount(Component, props) {
      const target = document.createElement('main');
      document.body.append(target);
      const component = new Component({target, props});
      return {target, component, destroy() { component.$destroy(); target.remove(); }};
    },
    async close() {
      await win.happyDOM.abort();
      await win.happyDOM.close();
      for (const [key, descriptor] of saved) {
        if (descriptor) Object.defineProperty(globalThis, key, descriptor);
        else delete globalThis[key];
      }
      rmSync(out, {recursive: true, force: true});
    },
  };
}

export const response = (data, status = 200) => ({ok: status >= 200 && status < 300, status, json: async () => data});
export function deferred() {
  let resolve;
  const promise = new Promise(r => { resolve = r; });
  return {promise, resolve};
}
