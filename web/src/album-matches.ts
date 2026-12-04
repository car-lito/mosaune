import type {Provider} from './types';

export type AlbumMatchMode='title'|'id'|'link';

export function albumMatchSources(providers:Provider[]):Provider[]{
 return providers.filter(p=>p.albumMatches&&p.kinds.includes('music')&&p.enabled&&p.configured&&p.available!==false&&albumMatchModes(p).length>0);
}
// Paths the server announces for this provider. An older server without the
// list offered all three.
export function albumMatchModes(p:Provider|undefined):AlbumMatchMode[]{
 if(!p)return [];
 return p.albumMatchModes??['title','id','link'];
}
export function albumMatchRoute(provider:string):string{return 'music/matches/'+encodeURIComponent(provider);}