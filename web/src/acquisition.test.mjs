import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {connectorKindLabels,connectorPayload} from './acquisition.ts';

// Exactly what the server accepts (server/acquisition.go input: arrConfig + formRevision).
const accepted=['configured','enabled','formRevision','id','key','library','profile','root','url'];

test('test and save send only the fields the server accepts',()=>{
 // A settings view as returned by GET acquisition/settings, with display-only data.
 const view={id:'radarr',kind:'films',url:'http://nas:7878',key:'',configured:true,enabled:false,profile:4,root:'/movies',library:'lib-1',form:{version:1,title:'Radarr',instructions:[],fields:[]},formRevision:'rev-1',formError:'old error'};
 const sent=JSON.parse(JSON.stringify(connectorPayload(view)));
 assert.deepEqual(Object.keys(sent).sort(),accepted);
 assert.equal(sent.formRevision,'rev-1');
 const saved=JSON.parse(JSON.stringify(connectorPayload(view,{enabled:true})));
 assert.equal(saved.enabled,true);
 for(const key of ['kind','form','formError'])assert.ok(!(key in saved),key);
});

test('connector labels follow the announced media kind, not the connector name',()=>{
 assert.deepEqual(connectorKindLabels('films'),{title:'Films',plural:'films'});
 assert.deepEqual(connectorKindLabels('series'),{title:'Séries',plural:'séries'});
 // An unknown kind is reported, never guessed as films or series.
 for(const kind of ['', 'music', 'radarr', 'sonarr'])assert.equal(connectorKindLabels(kind),null);
});

test('download settings screens do not name connectors',()=>{
 for(const file of ['DownloadConnector.svelte','DownloadSettings.svelte','ExtensionSettings.svelte']){
  const source=readFileSync(new URL('./'+file,import.meta.url),'utf8');
  assert.doesNotMatch(source,/radarr|sonarr/i,file);
 }
});
