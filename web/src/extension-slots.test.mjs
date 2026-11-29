import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {slotFor,slotStatus,slotNotice,slotEvent,unknownSlot} from './extension-slots.ts';

const catalogue={name:'Catalogue',family:'Médias · catalogue',tag:'Catalogue',summary:'s',offer:'o',details:['d'],access:'a',selectLabel:'Utiliser pour le catalogue',selectedLabel:'Utilisé pour le catalogue',removeWarning:'w',notices:{disable:'Organisation désactivée.',default:'Catalogue mis à jour.'},refresh:'catalogue'};

test('texts come from the slot the server describes, whatever its name',()=>{
 for(const kind of ['catalogue-films','another-slot'])assert.equal(slotFor({[kind]:catalogue},kind),catalogue);
 // An undescribed slot is reported, never borrowed from another slot.
 assert.equal(slotFor({films:catalogue},'series'),unknownSlot);
 assert.equal(slotFor(undefined,'films'),unknownSlot);
 assert.equal(slotFor({},'constructor'),unknownSlot);
});

test('status, notices and refresh follow the declaration',()=>{
 assert.equal(slotStatus({enabled:true,selected:true},catalogue,false),'Utilisé pour le catalogue');
 assert.equal(slotStatus({enabled:true,selected:false},catalogue,false),'Actif · non sélectionné');
 assert.equal(slotStatus({enabled:true,selected:true},catalogue,true),'Suspendu');
 assert.equal(slotNotice(catalogue,'disable'),'Organisation désactivée.');
 assert.equal(slotNotice(catalogue,'enable'),'Catalogue mis à jour.');
 assert.match(slotNotice(unknownSlot,'enable'),/activé/);
 assert.equal(slotEvent(catalogue),'mosaune:catalogue-changed');
 assert.equal(slotEvent({...catalogue,refresh:'toString'}),'');
 assert.equal(slotEvent(unknownSlot),'');
});

test('recognition screens do not branch on slot names',()=>{
 for(const file of ['RecognitionPackages.svelte','RecognitionImport.svelte']){
  const source=readFileSync(new URL('./'+file,import.meta.url),'utf8');
  assert.doesNotMatch(source,/(kind|role|target)\s*[!=]==?\s*['"]|\.kind\.startsWith|isDetail|isCatalogue|radarr|sonarr/i,file);
 }
});
