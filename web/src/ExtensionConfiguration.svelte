<script lang="ts">
 import {onMount} from 'svelte';
 import {accountRequest} from './accounts';
 import {outsideSettingsChange,arrivingSettings,PROVIDER_SETTINGS_EVENT,accessChoices as choicesFor,accessPatch,chooseAccess,sourceChoiceKey,type ModuleAccess} from './provider-management';
 export let id:string;export let token:string;export let refresh:()=>Promise<void>;
 type Field={id:string;label:string;type:'text'|'secret'|'boolean'|'select';help?:string;minLength?:number;maxLength?:number;options?:{value:string;label:string}[]};
 type Configuration={revision:number;schema:{version:number;title:string;description:string;instructions?:string[];links?:{label:string;url:string}[];fields:Field[]};values:Record<string,string|boolean>;secretsConfigured:Record<string,boolean>;services:{name:string;label:string;description:string}[];authorizationsManaged?:boolean};
 type Access=ModuleAccess;
 let access:Access|null=null;let accessChoices:Record<string,boolean>={};let accessError='';let accessMessage='';
 let config:Configuration|null=null;let values:Record<string,string|boolean>={};let busy=false;let error='';let message='';let clearing='';
 // dirty: unsaved settings values; accessDirty: unsaved access checkboxes.
 // Neither may be silently overwritten by an outside change (#21).
 // stale: settings or access changed elsewhere (other form, package
 // installation) since load. pending: a notice received while busy.
 let dirty=false;let accessDirty=false;let stale=false;let pending=false;let own=false;let mounted=false;let loadedId='';let generation=0;
 $: route='extensions/'+encodeURIComponent(id)+'/configuration';
 // Settings and access are read together, then applied together: a new
 // schema is never shown with the previous access, and a response for an
 // older load or another owner is discarded.
 // explicit: the administrator asked, everything is replaced. automatic: an
 // outside notice; any unsaved edit wins and the form only warns.
 // settings / access: after this form saved one part, only that part is read
 // again, so unsaved edits of the other part are kept.
 // A failure is discarded like a success when the load is no longer current:
 // only the current load may show an error (#21).
 async function load(kind:'explicit'|'automatic'|'settings'|'access'='explicit'){
  const request=++generation;const owner=id;const base=route;
  const current=()=>request===generation&&owner===id&&mounted;
  let next:Configuration|null=null;
  if(kind!=='access')try{next=await accountRequest(token,base);}catch(e){if(!current())return;throw e;}
  const managed=next?next.authorizationsManaged:config?.authorizationsManaged;
  let nextAccess:Access|null=null;let nextAccessError='';const readAccess=!!managed&&!(kind==='settings'&&accessDirty);
  if(readAccess)try{nextAccess=await accountRequest(token,'extensions/'+encodeURIComponent(owner)+'/authorizations');}catch(e){nextAccessError=e instanceof Error?e.message:'Accès indisponibles.';}
  if(!current())return;
  // Settings were read successfully: an error left by an earlier load is over.
  if(next)error='';
  if(arrivingSettings({automatic:kind==='automatic',dirty:dirty||accessDirty})==='warn'){stale=true;return;}
  if(next){config=next;values={...next.values};dirty=false;}
  if(kind!=='settings'&&kind!=='access')stale=false;
  if(readAccess){access=nextAccess;accessChoices=nextAccess?choicesFor(nextAccess):{};accessDirty=false;accessError=nextAccessError;}
  else if(next&&!next.authorizationsManaged){access=null;accessChoices={};accessDirty=false;}
 }
 function edit(field:string,value:string|boolean){values[field]=value;dirty=true;}
 function choose(key:string,value:boolean){accessChoices=access?chooseAccess(access,accessChoices,key,value):{...accessChoices,[key]:value};accessDirty=true;}
 // A new owner (other provider or package) gets a fresh form, never the old one.
 $: if(mounted&&id!==loadedId){loadedId=id;config=null;access=null;values={};accessChoices={};dirty=false;accessDirty=false;stale=false;clearing='';message='';error='';accessError='';accessMessage='';void load().catch(e=>error=e instanceof Error?e.message:'Réglages indisponibles.');}
 function outsideChange(){
  const action=outsideSettingsChange({busy,dirty:dirty||accessDirty,own});
  if(action==='defer')pending=true;
  else if(action==='warn')stale=true;
  else if(action==='reload')void load('automatic').catch(e=>error=e instanceof Error?e.message:'Réglages indisponibles.');
 }
 // Runs an operation of this form; a notice received meanwhile is handled
 // once it is done (reload if still clean, otherwise warn).
 async function exclusive(action:()=>Promise<void>){
  busy=true;pending=false;
  try{await action();}finally{busy=false;if(pending){pending=false;outsideChange();}}
 }
 function notifyOthers(){own=true;try{window.dispatchEvent(new Event(PROVIDER_SETTINGS_EVENT));}finally{own=false;}}
 // After a refusal (409: changed elsewhere), settings and access are read
 // again together; the explicit reload replaces the unsaved choices.
 async function reloadAccess(){if(busy)return;accessMessage='';await exclusive(async()=>{try{await load(dirty?'access':'explicit');}catch(e){accessError=e instanceof Error?e.message:'Accès indisponibles.';}});}
 async function saveAccess(){
  if(busy||!access)return;accessError='';accessMessage='';
  const current=access;
  const patch=accessPatch(current,accessChoices);const granted=patch.granted;
  await exclusive(async()=>{try{await accountRequest(token,'extensions/'+encodeURIComponent(id)+'/authorizations','PUT',patch);accessDirty=false;await load('access');notifyOthers();accessMessage=granted.length?'Autorisations enregistrées.':'Accès retiré. Les recherches en cours ont été arrêtées.';void refresh().catch(()=>{});}catch(e){accessError=e instanceof Error?e.message:'Autorisations non enregistrées.';}});
 }
 async function reload(){if(busy)return;error='';await exclusive(async()=>{try{await load();clearing='';message='Réglages actualisés.';}catch(e){error=e instanceof Error?e.message:'Actualisation impossible.';}});}
 onMount(()=>{mounted=true;window.addEventListener(PROVIDER_SETTINGS_EVENT,outsideChange);return()=>{mounted=false;generation++;window.removeEventListener(PROVIDER_SETTINGS_EVENT,outsideChange);};});
 async function save(clearSecrets:string[]=[]){
  if(busy||!config)return;error='';message='';
  const current=config;
  const changes:Record<string,string|boolean>={};
  if(!clearSecrets.length)for(const field of current.schema.fields){const value=values[field.id];if(value!==undefined&&(field.type!=='secret'||value!==''))changes[field.id]=value;}
  await exclusive(async()=>{try{
   await accountRequest(token,route,'PUT',{values:changes,clearSecrets,revision:current.revision});
   // Unsaved access choices stay as they are (load 'settings').
   values={};clearing='';await load('settings');notifyOthers();message=clearSecrets.length?'Clé retirée. Les fiches déjà enregistrées restent disponibles.':'Réglages enregistrés.';
   // Library refresh is independent: an unavailable listing must not turn a
   // successful credential save into a misleading save error.
   void refresh().catch(()=>{});
  }catch(e){error=e instanceof Error?e.message:'Enregistrement impossible.';}});
 }
</script>
<section class="extension-configuration" aria-busy={busy}>
 {#if config}
  <h3>{config.schema.title}</h3><p>{config.schema.description}</p>
  {#if config.schema.instructions?.length}<ol>{#each config.schema.instructions as line}<li>{line}</li>{/each}</ol>{/if}
  {#if config.schema.links?.length}<div class="extension-actions">{#each config.schema.links as link}<a class="text-action" href={link.url} target="_blank" rel="noreferrer">{link.label} ↗</a>{/each}</div>{/if}
  {#if stale}<div class="extension-warning" role="status"><p>Ces réglages ont changé ailleurs depuis l’ouverture du formulaire. Rechargez-les avant d’enregistrer : vos modifications non enregistrées seront perdues.</p><div class="extension-actions"><button type="button" class="secondary" disabled={busy} onclick={reload}>Recharger les réglages</button></div></div>{/if}
  {#if !config.schema.fields.length}<p role="status">Aucun réglage à renseigner pour ce module.</p>{:else}
  <form onsubmit={e=>{e.preventDefault();void save();}}>
   {#each config.schema.fields as field (field.id)}
    <div class="extension-config-field">
     {#if field.type==='boolean'}
      <label class="extension-config-check"><input type="checkbox" checked={values[field.id]===true} onchange={e=>edit(field.id,e.currentTarget.checked)} disabled={busy}/>{field.label}</label>
     {:else if field.type==='select'}
      <label>{field.label}<select value={String(values[field.id]??'')} onchange={e=>edit(field.id,e.currentTarget.value)} disabled={busy}><option value="" disabled>Choisir…</option>{#each field.options??[] as option}<option value={option.value}>{option.label}</option>{/each}</select></label>
     {:else}
      <label>{field.label}<input type={field.type==='secret'?'password':'text'} autocomplete="off" value={String(values[field.id]??'')} oninput={e=>edit(field.id,e.currentTarget.value)} minlength={field.minLength} maxlength={field.maxLength} disabled={busy} placeholder={field.type==='secret'&&config.secretsConfigured[field.id]?'Laisser vide pour conserver la clé':''}/></label>
     {/if}
     {#if field.help}<small>{field.help}</small>{/if}
     {#if field.type==='secret'}<div class="extension-actions"><span class="extension-tag">{config.secretsConfigured[field.id]?'Clé enregistrée':'Non connecté'}</span>{#if config.secretsConfigured[field.id]}<button type="button" class="text-action" disabled={busy} onclick={()=>clearing=field.id}>Retirer la clé</button>{/if}</div>{/if}
     {#if clearing===field.id}<div class="extension-warning"><p>Retirer cette clé du serveur ? Le fournisseur ne pourra plus récupérer de nouvelles informations tant qu’une clé n’aura pas été enregistrée.</p><div class="extension-actions"><button type="button" class="secondary" disabled={busy} onclick={()=>save([field.id])}>Confirmer le retrait</button><button type="button" class="text-action" disabled={busy} onclick={()=>clearing=''}>Annuler</button></div></div>{/if}
    </div>
   {/each}
   <button class="secondary" disabled={busy}>{busy?'Enregistrement…':'Enregistrer les réglages'}</button>
  </form>{/if}
  {#if config.services.length}<div class="extension-access"><h3>Accès du module</h3>{#each config.services as service}<strong>{service.label}</strong><p>{service.description}</p>{/each}
   {#if config.authorizationsManaged}
    {#if access}<form onsubmit={e=>{e.preventDefault();void saveAccess();}}>
     {#each access.requested as service}{#each service.operations as op}
      <label class="extension-config-check"><input type="checkbox" checked={accessChoices[service.name+'/'+op]??false} onchange={e=>choose(service.name+'/'+op,e.currentTarget.checked)} disabled={busy}/>Autoriser : {config.services.find(s=>s.name===service.name)?.label??service.name}{service.operations.length>1?' · '+op:''}</label>
     {/each}{/each}
     {#if access.sources?.length}
      {@const switchOn=access.requested.some(s=>s.operations.some(op=>accessChoices[s.name+'/'+op]))}
      <fieldset class="extension-sources" disabled={busy||!switchOn}>
       <legend>Sources consultées</legend>
       {#each access.sources as source (source.id)}
        <label class="extension-config-check"><input type="checkbox" checked={switchOn&&(accessChoices[sourceChoiceKey(source.id)]??false)} onchange={e=>choose(sourceChoiceKey(source.id),e.currentTarget.checked)}/>{source.id} : {source.destinations.join(', ')}</label>
       {/each}
       <small>Une source sans accord n’est jamais contactée ; les autres continuent de fonctionner.</small>
      </fieldset>
     {/if}
     <p>Une mise à jour ne peut pas s’accorder de nouveaux accès. Ce choix s’applique à tous les comptes sur ce serveur.</p>
     <button class="secondary" disabled={busy}>Enregistrer les accès</button>
    </form>{/if}
    {#if accessError}<p class="form-error" role="alert">{accessError}</p><button class="secondary" type="button" disabled={busy} onclick={reloadAccess}>Recharger les accès</button>{/if}
    {#if accessMessage}<p class="extension-notice" role="status">{accessMessage}</p>{/if}
   {/if}
  </div>{/if}
 {:else if !error}<p role="status">Chargement des réglages…</p>{/if}
 {#if error}<p class="form-error" role="alert">{error}</p><button type="button" class="secondary" disabled={busy} onclick={reload}>Recharger les réglages</button>{/if}
 {#if message}<p class="extension-notice" role="status">{message}</p>{/if}
</section>
