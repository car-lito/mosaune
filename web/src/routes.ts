// Browser addresses, contract version 1 (docs/architecture/ADDRESSES.md).
// Addresses carry only identifiers the API already exposes: no file path,
// account name, key or catalogue title. Parsing never trusts the address:
// unknown forms become {type:'unknown'} and the screen says so.
export const ADDRESS_VERSION=1;
export type Screen='home'|'films'|'series'|'music'|'watchlist'|'favorites'|'playlists'|'requests';
export type ExtensionView={tab:'installed'|'available';selected:string};
export type Route=
 |{type:'screen';screen:Screen}
 |{type:'content';ref:'group'|'item'|'work';id:string}
 |{type:'person';provider:string;id:string}
 |{type:'artist';name:string}
 |{type:'page';owner:string;id:string}
 |{type:'settings';section:string;extension?:ExtensionView}
 |{type:'unknown';path:string};

const screens:Record<Screen,string>={home:'',films:'films',series:'series',music:'musique',watchlist:'ma-liste',favorites:'favoris',playlists:'playlists',requests:'demandes'};
const contents={group:'fiche',item:'element',work:'oeuvre'} as const;
const sections:Record<string,string>={account:'compte',users:'utilisateurs',libraries:'bibliotheques',metadata:'metadonnees',downloads:'telechargements',server:'serveur',extensions:'extensions'};
const extensionKinds:Record<string,string>={'provider.':'fournisseurs','builtin.':'familles','recognition.':'composants'};
// Opaque identifiers: letters, digits and a few separators, never a slash.
const opaque=/^[A-Za-z0-9][A-Za-z0-9._:~-]{0,199}$/;
const find=<T extends string>(table:Record<T,string>,value:string)=>(Object.keys(table) as T[]).find(k=>table[k]===value);
const enc=encodeURIComponent;

export function formatRoute(route:Route):string{
 switch(route.type){
 case 'screen':return '/'+screens[route.screen];
 case 'content':return `/${contents[route.ref]}/${enc(route.id)}`;
 case 'person':return `/personne/${enc(route.provider)}/${enc(route.id)}`;
 case 'artist':return '/artiste?'+new URLSearchParams({nom:route.name});
 case 'page':return `/pages/${enc(route.owner)}/${enc(route.id)}`;
 case 'unknown':return route.path;
 case 'settings':{
  if(route.section.startsWith('extension:')){const [owner,...id]=route.section.slice(10).split('/');return `/reglages/pages/${enc(owner)}/${enc(id.join('/'))}`;}
  const base='/reglages/'+(sections[route.section]??enc(route.section));
  if(route.section!=='extensions'||!route.extension)return base;
  const {selected,tab}=route.extension;
  if(!selected)return tab==='available'?base+'/a-telecharger':base;
  if(selected==='audio-tags')return base+'/informations-musicales';
  const prefix=Object.keys(extensionKinds).find(p=>selected.startsWith(p));
  return prefix?`${base}/${extensionKinds[prefix]}/${enc(selected.slice(prefix.length))}`:`${base}/paquets/${enc(selected)}`;
 }}
}

export function parseRoute(pathname:string,search=''):Route{
 const unknown:Route={type:'unknown',path:pathname+search};
 let parts:string[];
 try{parts=pathname.replace(/\/+$/,'').split('/').slice(1).map(decodeURIComponent);}catch{return unknown;}
 if(!parts.length||parts.length===1&&parts[0]==='')return {type:'screen',screen:'home'};
 if(parts.some(p=>!p))return unknown;
 const valid=(...ids:string[])=>ids.every(id=>opaque.test(id));
 const [head,...rest]=parts;
 const screen=find(screens,head);
 if(screen&&screen!=='home'&&!rest.length)return {type:'screen',screen};
 const ref=find(contents,head);
 if(ref&&rest.length===1&&valid(rest[0]))return {type:'content',ref,id:rest[0]};
 if(head==='personne'&&rest.length===2&&valid(...rest))return {type:'person',provider:rest[0],id:rest[1]};
 if(head==='artiste'&&!rest.length){const name=new URLSearchParams(search).get('nom')?.trim();return name&&name.length<=300?{type:'artist',name}:unknown;}
 if(head==='pages'&&rest.length===2&&valid(...rest))return {type:'page',owner:rest[0],id:rest[1]};
 if(head!=='reglages')return unknown;
 if(!rest.length)return {type:'settings',section:'account'};
 const [name,...tail]=rest;
 if(name==='pages')return tail.length===2&&valid(...tail)?{type:'settings',section:`extension:${tail[0]}/${tail[1]}`}:unknown;
 const section=find(sections,name)??(valid(name)&&!Object.keys(sections).includes(name)?name:undefined);
 if(!section)return unknown;
 if(section!=='extensions')return tail.length?unknown:{type:'settings',section};
 const extension=(selected:string,tab:'installed'|'available'='installed'):Route=>({type:'settings',section,extension:{tab,selected}});
 if(!tail.length)return extension('');
 if(tail.length===1&&tail[0]==='a-telecharger')return extension('','available');
 if(tail.length===1&&tail[0]==='informations-musicales')return extension('audio-tags');
 if(tail.length!==2||!valid(tail[1]))return unknown;
 if(tail[0]==='paquets')return extension(tail[1]);
 const prefix=Object.keys(extensionKinds).find(p=>extensionKinds[p]===tail[0]);
 return prefix?extension(prefix+tail[1]):unknown;
}

export const sameRoute=(a:Route,b:Route)=>formatRoute(a)===formatRoute(b);
// A card names its content by the most stable identifier it carries.
export function contentRoute(card:{work?:{id:string};group?:{entries:{id:string}[]};entry?:{id:string}}):Route|null{
 if(card.work)return {type:'content',ref:'work',id:card.work.id};
 const first=card.group?.entries[0];
 if(first)return {type:'content',ref:'group',id:first.id};
 if(card.entry)return {type:'content',ref:'item',id:card.entry.id};
 return null;
}
