import {test} from 'node:test';import assert from 'node:assert/strict';
import {formatRoute,parseRoute,contentRoute,sameRoute} from './routes.ts';

const roundTrip=(route,path)=>{assert.equal(formatRoute(route),path);const url=new URL(path,'http://local');assert.deepEqual(parseRoute(url.pathname,url.search),route);};

test('main screens have readable stable addresses',()=>{
 for(const [screen,path] of [['home','/'],['films','/films'],['series','/series'],['music','/musique'],['watchlist','/ma-liste'],['favorites','/favoris'],['playlists','/playlists'],['requests','/demandes']])roundTrip({type:'screen',screen},path);
 assert.deepEqual(parseRoute('/films/'),{type:'screen',screen:'films'});
});

test('content and people use opaque identifiers only',()=>{
 roundTrip({type:'content',ref:'group',id:'K7Q2X'},'/fiche/K7Q2X');
 roundTrip({type:'content',ref:'item',id:'K7Q2X'},'/element/K7Q2X');
 roundTrip({type:'content',ref:'work',id:'a1b2c3'},'/oeuvre/a1b2c3');
 roundTrip({type:'person',provider:'tmdb',id:'287'},'/personne/tmdb/287');
 roundTrip({type:'page',owner:'atelier.salon',id:'salon'},'/pages/atelier.salon/salon');
 const artist={type:'artist',name:'Léa & Co / Live'};const path=formatRoute(artist);assert.ok(!path.slice(1).includes('/'));roundTrip(artist,path);
});

test('cards name their content by work, group, then item',()=>{
 assert.deepEqual(contentRoute({work:{id:'w'},group:{entries:[{id:'e'}]}}),{type:'content',ref:'work',id:'w'});
 assert.deepEqual(contentRoute({group:{entries:[{id:'e1'},{id:'e2'}]},entry:{id:'e2'}}),{type:'content',ref:'group',id:'e1'});
 assert.deepEqual(contentRoute({entry:{id:'t'}}),{type:'content',ref:'item',id:'t'});
 assert.equal(contentRoute({}),null);
});

test('settings sections and extension cards have their own address',()=>{
 for(const [section,path] of [['account','/reglages/compte'],['users','/reglages/utilisateurs'],['libraries','/reglages/bibliotheques'],['metadata','/reglages/metadonnees'],['downloads','/reglages/telechargements'],['server','/reglages/serveur']])roundTrip({type:'settings',section},path);
 roundTrip({type:'settings',section:'extension:atelier.salon/notes'},'/reglages/pages/atelier.salon/notes');
 const ext=(selected,tab='installed')=>({type:'settings',section:'extensions',extension:{tab,selected}});
 roundTrip(ext(''),'/reglages/extensions');
 roundTrip(ext('','available'),'/reglages/extensions/a-telecharger');
 roundTrip(ext('provider.tmdb'),'/reglages/extensions/fournisseurs/tmdb');
 roundTrip(ext('builtin.films'),'/reglages/extensions/familles/films');
 roundTrip(ext('recognition.films'),'/reglages/extensions/composants/films');
 roundTrip(ext('audio-tags'),'/reglages/extensions/informations-musicales');
 roundTrip(ext('atelier.ambre'),'/reglages/extensions/paquets/atelier.ambre');
 // A selected card wins over the catalogue tab, which only matters on the list.
 assert.equal(formatRoute(ext('provider.tmdb','available')),'/reglages/extensions/fournisseurs/tmdb');
 assert.deepEqual(parseRoute('/reglages'),{type:'settings',section:'account'});
 assert.ok(sameRoute(parseRoute('/reglages/'),{type:'settings',section:'account'}));
});

test('unknown or unsafe addresses never become a screen',()=>{
 for(const path of ['/inconnu','/films/extra','/fiche','/fiche/a/b','/fiche/..','/fiche/%2Fetc','/fiche/%E0%A4%A','/personne/tmdb','/reglages/compte/x','/reglages/extensions/fournisseurs','/reglages/extensions/autre/x','/reglages/pages/a','//fiche/x','/oeuvre/'+'a'.repeat(201)])
  assert.equal(parseRoute(path).type,'unknown',path);
 assert.equal(parseRoute('/artiste').type,'unknown');
 assert.deepEqual(parseRoute('/inconnu','?x=1'),{type:'unknown',path:'/inconnu?x=1'});
 assert.equal(formatRoute(parseRoute('/inconnu','?x=1')),'/inconnu?x=1');
});
