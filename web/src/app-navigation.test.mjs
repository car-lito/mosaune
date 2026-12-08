// Rendered App navigation (#22): an address still being resolved must not
// replace a result chosen afterwards. Real App and search box, synthetic
// responses only.
import {after, before, test} from 'node:test';
import assert from 'node:assert/strict';
import {deferred, renderEnvironment, response} from './render-harness.mjs';

let env, App;
before(async () => { env = await renderEnvironment('http://mosaune.test/oeuvre/ancienne'); App = await env.load('App.svelte'); });
after(async () => { await env.close(); });

const user = {id: 'essai', name: 'Essai', admin: false, disabled: false, pending: false, kinds: ['films'], libraries: {}, theme: 'light'};
const entry = {id: 'nouveau', name: 'Nouveau film', filename: 'nouveau.mp4', libraryId: 'bibliotheque', kind: 'films', url: '/api/v1/media/nouveau', size: 1};
const work = {id: 'ancienne', kind: 'films', localIds: [], metadata: {title: 'Ancienne fiche', provider: 'exemple', providerId: 'ancienne'}};

test('a late work response does not replace the search result chosen afterwards', async () => {
  const late = deferred();
  let requested = false;
  globalThis.fetch = async url => {
    url = String(url);
    if (url === '/api/v1/status') return response({version: 'essai', stage: 'local-prototype', modules: [{id: 'video', name: 'Vidéo', kinds: ['films']}], token: 'synthetique', user});
    if (url === '/api/v1/library') return response({items: [entry], libraries: []});
    if (url === '/api/v1/discovery/works/ancienne') { requested = true; return late.promise; }
    if (url === '/api/v1/extensions/appearance') return response({selected: '', effective: '', stamp: '', safeMode: false});
    return response([]);
  };
  const app = env.mount(App, {user, onlogout: () => {}, sessionEnded: () => {}, accountChanged: () => {}});
  try {
    await env.until(() => requested, 2000, 'ancienne fiche demandée');
    const search = app.target.querySelector('.global-search input');
    assert.ok(search, 'champ de recherche affiché');
    search.value = 'Nouveau';
    search.dispatchEvent(new Event('input', {bubbles: true}));
    await env.until(() => app.target.querySelector('.search-result') !== null, 2000, 'résultat local affiché');
    app.target.querySelector('.search-result').click();
    await env.until(() => location.pathname === '/element/nouveau', 2000, 'adresse du résultat choisi');
    late.resolve(response({work}));
    await env.settle();
    assert.equal(location.pathname, '/element/nouveau');
    assert.ok(!app.target.textContent.includes('Ancienne fiche'), 'l’ancienne fiche n’est pas affichée');
  } finally {
    app.destroy();
  }
});
