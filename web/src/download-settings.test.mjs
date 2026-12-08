// Rendered download settings (E3 lot 4b): the screen shows the connectors the
// server lists for the active request component, under their declared label,
// and reports a refused second active connector. Synthetic responses only.
import {after, afterEach, before, test} from 'node:test';
import assert from 'node:assert/strict';
import {renderEnvironment, response} from './render-harness.mjs';

let env, Settings, mounted;
before(async () => { env = await renderEnvironment(); Settings = await env.load('DownloadSettings.svelte'); });
afterEach(() => { mounted?.destroy(); mounted = null; globalThis.fetch = async request => { throw new Error('Requête non prévue : ' + request); }; });
after(async () => { await env.close(); });

const form = {version: 1, title: 'Formulaire du composant', instructions: [], fields: [
  {binding: 'url', label: 'Adresse'}, {binding: 'key', label: 'Clé API'},
  {binding: 'profile', label: 'Profil'}, {binding: 'root', label: 'Destination'}, {binding: 'library', label: 'Dossier Mosaune'}]};
const declared = {id: 'exempl', label: 'Exempl', kind: 'films', url: 'http://exempl.invalid', configured: false, enabled: false, profile: 1, root: '/films', library: 'lib-films', form, formRevision: 'rev-1'};
const libraries = [{id: 'lib-films', name: 'Films', kind: 'films'}];
const button = text => [...mounted.target.querySelectorAll('button')].find(node => node.textContent.trim() === text);
const alert = () => [...mounted.target.querySelectorAll('[role=alert]')].map(node => node.textContent).join(' ');

test('declared connectors are shown under their declared label and kind', async () => {
  globalThis.fetch = async () => response([declared]);
  mounted = env.mount(Settings, {token: 'synthetique', libraries, refresh: async () => {}});
  await env.until(() => mounted.target.querySelector('.download-connector h3'), 2000, 'carte du connecteur');
  assert.match(mounted.target.querySelector('.download-connector h3').textContent, /^Exempl\s*·\s*Films$/);
});

test('without an active request component the screen says so', async () => {
  globalThis.fetch = async () => response([]);
  mounted = env.mount(Settings, {token: 'synthetique', libraries, refresh: async () => {}});
  await env.until(() => mounted.target.querySelector('[role=status]'), 2000, 'message affiché');
  assert.match(mounted.target.querySelector('[role=status]').textContent, /Aucun connecteur disponible/);
  assert.equal(mounted.target.querySelector('.download-connector'), null);
});

test('a refused second active connector is reported and display fields are not sent', async () => {
  const sent = [];
  globalThis.fetch = async (url, init = {}) => {
    const path = String(url).replace('/api/v1/acquisition/', '');
    if (init.body) sent.push({path, method: init.method, body: JSON.parse(init.body)});
    if (path === 'settings' && (init.method ?? 'GET') === 'GET') return response([declared]);
    if (path === 'test') return response({config: {...declared, configured: true}, options: {profiles: [{id: 1, name: 'HD'}], roots: [{id: 1, path: '/films'}]}});
    if (path === 'settings' && init.method === 'PUT') return response({error: '« Radarr » sert déjà ce type de média. Mettez-le en pause avant d’activer ce connecteur.'}, 409);
    throw new Error('Requête non prévue : ' + path);
  };
  mounted = env.mount(Settings, {token: 'synthetique', libraries, refresh: async () => {}});
  await env.until(() => button('Tester la connexion'), 2000, 'bouton de test');
  button('Tester la connexion').click();
  await env.until(() => button('Enregistrer et activer') && !button('Enregistrer et activer').disabled, 2000, 'enregistrement possible');
  button('Enregistrer et activer').click();
  await env.until(() => alert().includes('sert déjà'), 2000, 'refus affiché');
  assert.match(alert(), /« Radarr » sert déjà ce type de média/);
  assert.equal(mounted.target.querySelector('.download-badge').textContent.trim(), 'À configurer / en pause');
  assert.deepEqual(sent.map(r => r.method + ' ' + r.path), ['POST test', 'PUT settings']);
  for (const request of sent) {
    assert.equal(request.body.id, 'exempl');
    for (const key of ['label', 'kind', 'form', 'formError']) assert.ok(!(key in request.body), key);
  }
});
