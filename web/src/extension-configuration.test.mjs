// Rendered ExtensionConfiguration form (#21): only the current owner and the
// current load may change what the form shows. Synthetic responses only.
import {after, afterEach, before, test} from 'node:test';
import assert from 'node:assert/strict';
import {deferred, renderEnvironment, response} from './render-harness.mjs';

let env, Config, mounted;
before(async () => { env = await renderEnvironment(); Config = await env.load('ExtensionConfiguration.svelte'); });
afterEach(() => { mounted?.destroy(); mounted = null; globalThis.fetch = async request => { throw new Error('Requête non prévue : ' + request); }; });
after(async () => { await env.close(); });

const configuration = (value, managed = false) => ({revision: 1, schema: {version: 1, title: 'Exemple', description: '', fields: [{id: 'language', type: 'text', label: 'Langue'}]}, values: {language: value}, secretsConfigured: {}, services: [{name: 'api', label: 'Service exemple', description: ''}], authorizationsManaged: managed});
const access = granted => ({revision: granted ? 2 : 1, requested: [{name: 'api', operations: ['search']}], granted: granted ? [{name: 'api', operations: ['search']}] : []});
const field = () => mounted.target.querySelector('input[type=text], input:not([type])');
const alert = () => [...mounted.target.querySelectorAll('[role=alert]')].map(node => node.textContent).join(' ');
const open = props => { mounted = env.mount(Config, {token: 'synthetique', refresh: async () => {}, ...props}); };

test('a late success for the previous owner does not replace the new owner', async () => {
  const old = deferred();
  globalThis.fetch = async url => String(url).includes('/ancien/') ? old.promise : response(configuration('nouveau'));
  open({id: 'ancien'});
  await env.settle();
  mounted.component.$set({id: 'nouveau'});
  await env.until(() => field()?.value === 'nouveau', 2000, 'nouveau propriétaire affiché');
  old.resolve(response(configuration('ancien')));
  await env.settle();
  assert.equal(field().value, 'nouveau');
});

test('a late failure for the previous owner is not shown on the new form', async () => {
  const old = deferred();
  globalThis.fetch = async url => String(url).includes('/ancien/') ? old.promise : response(configuration('nouveau'));
  open({id: 'ancien'});
  await env.settle();
  mounted.component.$set({id: 'nouveau'});
  await env.until(() => field()?.value === 'nouveau', 2000, 'nouveau propriétaire affiché');
  old.resolve(response({error: 'Ancien propriétaire indisponible'}, 409));
  await env.settle();
  assert.equal(alert(), '');
  assert.equal(field().value, 'nouveau');
});

test('a superseded failing reload is not shown after a newer successful one', async () => {
  let reads = 0;
  const slow = deferred();
  globalThis.fetch = async () => ++reads === 2 ? slow.promise : response(configuration(reads === 1 ? 'initial' : 'récent'));
  open({id: 'exemple'});
  await env.until(() => field()?.value === 'initial', 2000, 'premier chargement');
  window.dispatchEvent(new Event('mosaune-provider-settings'));
  await env.settle();
  window.dispatchEvent(new Event('mosaune-provider-settings'));
  await env.until(() => field()?.value === 'récent', 2000, 'second rechargement');
  slow.resolve(response({error: 'Ancien chargement en échec'}, 409));
  await env.settle();
  assert.equal(alert(), '');
  assert.equal(field().value, 'récent');
});

test('after an installation elsewhere, a clean form shows the new access state', async () => {
  let granted = false;
  globalThis.fetch = async url => String(url).endsWith('/authorizations') ? response(access(granted)) : response(configuration('fr', true));
  open({id: 'exemple'});
  const box = () => mounted.target.querySelector('input[type=checkbox]');
  await env.until(() => box() !== null, 2000, 'accès affichés');
  assert.equal(box().checked, false);
  granted = true;
  window.dispatchEvent(new Event('mosaune-provider-settings'));
  await env.until(() => box()?.checked === true, 2000, 'nouvel état des accès');
});

test('after an installation elsewhere, unsaved access choices are kept and flagged', async () => {
  let granted = false;
  globalThis.fetch = async url => String(url).endsWith('/authorizations') ? response(access(granted)) : response(configuration('fr', true));
  open({id: 'exemple'});
  const box = () => mounted.target.querySelector('input[type=checkbox]');
  await env.until(() => box() !== null, 2000, 'accès affichés');
  box().checked = true;
  box().dispatchEvent(new Event('change', {bubbles: true}));
  await env.settle();
  const warning = () => mounted.target.querySelector('.extension-warning[role=status]');
  assert.equal(warning(), null, 'pas d’avertissement avant le changement extérieur');
  granted = false;
  window.dispatchEvent(new Event('mosaune-provider-settings'));
  await env.settle();
  assert.equal(box().checked, true, 'le choix non enregistré reste affiché');
  assert.match(warning()?.textContent ?? '', /ont changé ailleurs/, 'avertissement de changement extérieur affiché');
  assert.ok(warning().querySelector('button'), 'bouton de rechargement proposé');
});
