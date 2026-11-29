import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {connectorKindLabels} from './acquisition.ts';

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
