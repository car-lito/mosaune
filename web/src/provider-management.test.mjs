import test from 'node:test';
import assert from 'node:assert/strict';
import {providerStatus,providerRoute,providerPackageRoute,newProviderPackageRoute,providerSettingsView,outsideSettingsChange,arrivingSettings,attributionLogo,accessChoices,accessPatch,chooseAccess} from './provider-management.ts';
import {readFileSync} from 'node:fs';

test('attribution logos are declared by the provider and served locally',()=>{
 for(const id of ['tmdb','another-source'])assert.equal(attributionLogo({id,attributionLogo:'/source-logo.svg'}),'/source-logo.svg');
 // No logo is assumed from a provider name.
 assert.equal(attributionLogo({id:'tmdb'}),'');
 for(const bad of ['https://example.com/logo.svg','//example.com/logo.svg','/../logo.svg','/a/b.svg','/logo.gif','/Logo.svg','javascript:alert(1)'])assert.equal(attributionLogo({attributionLogo:bad}),'',bad);
 const app=readFileSync(new URL('./App.svelte',import.meta.url),'utf8');
 assert.doesNotMatch(app,/tmdb/i);
});

test('an outside settings change reloads a clean form but never overwrites unsaved edits',()=>{
 assert.equal(outsideSettingsChange({busy:false,dirty:false}),'reload');
 assert.equal(outsideSettingsChange({busy:false,dirty:true}),'warn');
 // The form that saved is busy and already reloaded its own state.
 // The form's own notice (it already reloaded) is ignored.
 assert.equal(outsideSettingsChange({busy:true,dirty:false,own:true}),'ignore');
 assert.equal(outsideSettingsChange({busy:false,dirty:true,own:true}),'ignore');
 // A notice from elsewhere while busy (an installation during a save) is
 // deferred, never dropped (#21).
 assert.equal(outsideSettingsChange({busy:true,dirty:true}),'defer');
 assert.equal(outsideSettingsChange({busy:true,dirty:false}),'defer');
});

test('edits typed while an automatic reload is in flight survive its response',()=>{
 assert.equal(arrivingSettings({automatic:true,dirty:false}),'apply');
 // Clean when the reload started, edited before it returned: keep the edits, warn.
 assert.equal(arrivingSettings({automatic:true,dirty:true}),'warn');
 // An explicit reload (button, own save, new owner) is the administrator's choice.
 assert.equal(arrivingSettings({automatic:false,dirty:true}),'apply');
 assert.equal(arrivingSettings({automatic:false,dirty:false}),'apply');
});

test('settings come only from the form a provider declares, whatever its name',()=>{
 for(const id of ['tmdb','another-source'])assert.deepEqual(providerSettingsView({id,configurationOwner:'example.settings',requiresCredential:true}),{kind:'declared',owner:'example.settings'});
 // No built-in TMDB guide or key field replaces a missing declaration.
 assert.deepEqual(providerSettingsView({id:'tmdb',requiresCredential:true}),{kind:'missing'});
 assert.deepEqual(providerSettingsView({id:'musicbrainz',requiresCredential:false}),{kind:'none'});
});

test('status distinguishes missing, paused, denied and unavailable providers',()=>{
 const base={enabled:true,available:true};
 for(const [patch,status] of [
  [{},'Actif'],[{enabled:false},'Désactivé'],[{available:false},'Indisponible'],
  [{runtime:{installed:false}},'Non installé'],[{runtime:{safeMode:true}},'Mode de secours'],
  [{runtime:{enabled:false}},'Module en pause'],[{runtime:{serviceAccess:false}},'Accès en ligne retiré'],[{runtime:{serviceAccess:false,sourceAccess:false}},'Accès en ligne retiré'],[{runtime:{serviceAccess:true,sourceAccess:false}},'Source en attente d’accord'],
 ])assert.equal(providerStatus({...base,...patch}),status);
 assert.equal(providerStatus({...base,enabled:false,runtime:{enabled:false}}),'Désactivé');
});
test('all provider actions address the selected adapter without interpreting path characters',()=>{
 assert.equal(providerRoute('another-source','state'),'metadata/providers/another-source/state');
 assert.equal(providerRoute('another-source','runtime'),'metadata/providers/another-source/runtime');
 assert.equal(providerPackageRoute('another-source','install'),'provider-packages/another-source/install');
 assert.equal(providerPackageRoute('a/b?c','rollback'),'provider-packages/a%2Fb%3Fc/rollback');
 assert.equal(providerPackageRoute('another-source'),'provider-packages/another-source');
 // A new provider is named by its own signed package, never by the client.
 assert.equal(newProviderPackageRoute('preview'),'provider-package-installs/preview');
 assert.equal(newProviderPackageRoute('install'),'provider-package-installs/install');
});

// #19: the screens render the facts of real previews (the server test checks
// the same cases): activation, previous package and consent are separate.
test('provider package previews announce the activation and consent the server reports',async()=>{
 const {providerPackagePreviewText}=await import('./provider-management.ts');
 const {cases}=JSON.parse(readFileSync(new URL('./provider-package-previews.json',import.meta.url),'utf8'));
 const migration=providerPackagePreviewText(cases['bundled-migration-active']);
 assert.match(migration.activation,/restera actif/);
 assert.doesNotMatch(migration.activation,/désactivé/);
 assert.match(migration.consent,/accès en ligne qui n’est pas encore autorisé/);
 assert.equal(migration.restore,'');
 const paused=providerPackagePreviewText(cases['bundled-migration-paused']);
 assert.match(paused.activation,/installé désactivé/);
 assert.notEqual(paused.consent,'');
 const update=providerPackagePreviewText(cases['update-active']);
 assert.match(update.activation,/actif et le restera/);
 assert.match(update.restore,/restauration/);
 assert.notEqual(update.consent,'');
 const fresh=providerPackagePreviewText(cases['new-provider']);
 assert.match(fresh.activation,/installé désactivé/);
 assert.notEqual(fresh.consent,'');
 // No consent asked: no warning. Unknown activation: no state promised.
 assert.equal(providerPackagePreviewText({previousVersion:'1.0.0',consentNeeded:false,activeAfterInstall:false}).consent,'');
 // Per-source consent (E3 lot 3): an update names the sources that will wait
 // and says that the others keep working.
 const source=providerPackagePreviewText(cases['update-new-source']).consent;
 assert.match(source,/la source réseau « miroir »/);assert.match(source,/les autres sources continuent de fonctionner/);assert.doesNotMatch(source,/sans consultation en ligne/);
 assert.match(providerPackagePreviewText({previousVersion:'1.0.0',consentNeeded:true,pendingSources:['a','b']}).consent,/les sources réseau « a », « b », pas encore autorisées/);
 assert.doesNotMatch(providerPackagePreviewText({}).activation,/désactivé|actif/);
 // Both screens use this presentation, with no provider name.
 for(const screen of ['ExtensionRepositoryStore.svelte','ProviderPackageImport.svelte']){
  const source=readFileSync(new URL('./'+screen,import.meta.url),'utf8');
  assert.match(source,/providerPackagePreviewText\(/,screen);
  assert.doesNotMatch(source,/previousVersion\?'[^']*désactivé|:'Le fournisseur sera installé désactivé|:'Le paquet sera installé désactivé\. Vous pourrez ensuite/,screen);
  assert.doesNotMatch(source,/musicbrainz/i,screen);
 }
});

// Per-source consent (E3 lot 3): the saved request lists exactly the chosen
// sources, none without the module switch, and only fields the server accepts.
test('access requests list the chosen sources explicitly',()=>{
 const http={name:'metadata.http.v1',operations:['get']};
 const access={revision:7,requested:[http],granted:[http],sources:[{id:'catalogue',destinations:['https://a.invalid'],granted:true},{id:'images',destinations:['https://b.invalid'],granted:false}]};
 const choices=accessChoices(access);
 assert.deepEqual(choices,{'metadata.http.v1/get':true,'source:catalogue':true,'source:images':false});
 assert.deepEqual(accessPatch(access,choices),{revision:7,granted:[http],sources:['catalogue']});
 assert.deepEqual(Object.keys(accessPatch(access,choices)).sort(),['granted','revision','sources']);
 // Without the module switch, no source is granted, whatever was checked.
 assert.deepEqual(accessPatch(access,{...choices,'metadata.http.v1/get':false}),{revision:7,granted:[],sources:[]});
 // An adapter without declared sources sends no sources field.
 const legacy={revision:2,requested:[http],granted:[]};
 assert.deepEqual(accessPatch(legacy,accessChoices(legacy)),{revision:2,granted:[]});
 // Turning the switch on with no source chosen proposes every source; a
 // choice already made is kept, and unchecking a source stays unchecked.
 const none={...access,granted:[],sources:access.sources.map(s=>({...s,granted:false}))};
 const on=chooseAccess(none,accessChoices(none),'metadata.http.v1/get',true);
 assert.equal(on['source:catalogue'],true);assert.equal(on['source:images'],true);
 const kept=chooseAccess(access,{...choices,'metadata.http.v1/get':false},'metadata.http.v1/get',true);
 assert.equal(kept['source:images'],false);
 assert.equal(chooseAccess(access,choices,'source:catalogue',false)['source:catalogue'],false);
});