import test from 'node:test';
import assert from 'node:assert/strict';
import {albumMatchSources,albumMatchRoute,albumMatchModes} from './album-matches.ts';

test('album sources require actual capability and availability, not a known name',()=>{
 const p={id:'alternative',albumMatches:true,kinds:['music'],enabled:true,configured:true,available:true};
 assert.deepEqual(albumMatchSources([p]),[p]);
 for(const patch of [{albumMatches:false},{kinds:['films']},{enabled:false},{configured:false},{available:false},{albumMatchModes:[]}])assert.deepEqual(albumMatchSources([{...p,...patch}]),[]);
 assert.deepEqual(albumMatchSources([{...p,id:'musicbrainz',albumMatches:undefined}]),[]);
 assert.deepEqual(albumMatchSources([p,{...p,id:'second'}]).map(p=>p.id),['alternative','second']);
 assert.equal(albumMatchRoute('alternative'),'music/matches/alternative');
 assert.equal(albumMatchRoute('unsafe/path'),'music/matches/unsafe%2Fpath');
});

test('the form offers only the matching paths the server announces',()=>{
 const p={id:'alternative',albumMatches:true,kinds:['music'],enabled:true,configured:true,available:true};
 assert.deepEqual(albumMatchModes(p),['title','id','link']);
 assert.deepEqual(albumMatchModes({...p,albumMatchModes:['id']}),['id']);
 assert.deepEqual(albumMatchModes({...p,albumMatchModes:['title','id']}),['title','id']);
 assert.deepEqual(albumMatchModes(undefined),[]);
});