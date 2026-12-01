import test from 'node:test';
import assert from 'node:assert/strict';
import {providerStatus,providerRoute,providerPackageRoute,newProviderPackageRoute,providerSettingsView,outsideSettingsChange,arrivingSettings,attributionLogo} from './provider-management.ts';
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
 assert.equal(outsideSettingsChange({busy:true,dirty:true}),'ignore');
 assert.equal(outsideSettingsChange({busy:true,dirty:false}),'ignore');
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
  [{runtime:{enabled:false}},'Module en pause'],[{runtime:{serviceAccess:false}},'Accès en ligne retiré'],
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
