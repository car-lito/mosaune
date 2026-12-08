export type DownloadForm={version:number;title:string;instructions:string[];fields:{binding:'url'|'key'|'profile'|'root'|'library';label:string;help?:string;placeholder?:string;maxLength?:number}[]};
export type DownloadConfig={id:string;kind:string;label?:string;url:string;key?:string;configured:boolean;enabled:boolean;profile:number;root:string;library:string;form?:DownloadForm;formRevision?:string;formError?:string};
export type DownloadOptions={profiles:{id:number;name:string}[];roots:{id:number;path:string}[]};
export type DownloadRequest={id:string;workId:string;title:string;kind:string;connector:string;season:number;state:string;message:string;created:number;updated:number;imported:number;total:number;local:number;progress:number;uncertain:boolean};
export const requestStates:Record<string,string>={waiting:'En attente',downloading:'En téléchargement',blocked:'À vérifier',imported:'Importé · dossier à vérifier',available:'Disponible',partial:'Partiellement disponible',unreachable:'Service inaccessible',uncertain:'Envoi à vérifier',missing:'Absent du service',paused:'Suivi en pause',unmonitored:'Surveillance désactivée'};
// Labels come from the media kind the server announces for a connector, never
// from the connector's name. An unknown kind is reported, not guessed.
export function connectorKindLabels(kind:string):{title:string;plural:string}|null{
 if(kind==='films')return {title:'Films',plural:'films'};
 if(kind==='series')return {title:'Séries',plural:'séries'};
 return null;
}
// The settings view carries display-only data (kind, form, formError). The
// server refuses unknown fields and decides the kind itself, so test and save
// send only the fields it accepts, listed explicitly.
export function connectorPayload(config:DownloadConfig,extra:{enabled?:boolean}={}){
 const {id,url,key,configured,enabled,profile,root,library,formRevision}=config;
 return {id,url,key,configured,enabled,profile,root,library,formRevision,...extra};
}
export async function acquisition<T>(token:string,path:string,method='GET',body?:unknown):Promise<T>{
 const controller=new AbortController();const timeout=setTimeout(()=>controller.abort(),120000);
 try {const r=await fetch('/api/v1/acquisition/'+path,{method,headers:{'Content-Type':'application/json','X-Mosaune-Token':token},body:body===undefined?undefined:JSON.stringify(body),signal:controller.signal});if(r.status===204)return undefined as T;const data=await r.json();if(!r.ok)throw new Error(data.error||'Opération indisponible.');return data;}
 catch(e){if(e instanceof DOMException&&e.name==='AbortError')throw new Error('Réponse trop lente. Consultez Demandes avant de réessayer : un envoi peut avoir été reçu.');throw e;}finally{clearTimeout(timeout);}
}
