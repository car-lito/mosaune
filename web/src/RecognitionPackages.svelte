<script lang="ts">
 import {onMount} from 'svelte';
 import {accountRequest} from './accounts';
 import ExtensionCard from './ExtensionCard.svelte';
 import {slotFor,slotStatus,slotNotice,slotEvent,type Slot} from './extension-slots';
 export let token:string;
 export let tab:'installed'|'available'='installed';
 export let detail='';
 export let filter='';
 export let refreshKey=0;
 export let excludeIds:string[]=[];export let hideFactory=false;export let slots:string[]=[];
 export let select:(kind:string)=>void;
 type Package={kind:string;id:string;version:string;installed:boolean;enabled:boolean;name:string;publisher:string;factory:boolean;selected:boolean;previousVersion:string};
 // Slot texts are served with the list: this screen does not know slot names.
 let packages:Package[]=[];let presentations:Record<string,Slot>={};let revision=0;let safeMode=false;let busy=false;let error='';let notice='';let confirming=false;
 let lastRefresh=refreshKey;
 $: if(refreshKey!==lastRefresh){lastRefresh=refreshKey;void load().catch(e=>error=e.message);}
 $: current=packages.find(p=>p.id===detail||p.factory&&p.kind===detail);
 $: currentSlot=current?slotFor(presentations,current.kind):undefined;
 $: visible=packages.filter(p=>!excludeIds.includes(p.id)&&(!hideFactory||!p.factory)&&(!slots.length||slots.includes(p.kind))&&p.installed===(tab==='installed')&&(p.name+' '+slotFor(presentations,p.kind).name).toLocaleLowerCase().includes(filter.toLocaleLowerCase()));
 async function load(){const result=await accountRequest(token,'recognition-packages');packages=result.packages;presentations=result.presentations??{};revision=result.revision;safeMode=result.safeMode;}
 onMount(()=>{void load().catch(e=>error=e.message);const focus=()=>{if(!busy)void load().catch(e=>error=e.message)};window.addEventListener('focus',focus);return()=>window.removeEventListener('focus',focus)});
 async function change(p:Package,operation:string){
  if(busy)return;busy=true;error='';notice='';
  const slot=slotFor(presentations,p.kind);
  try{
   await accountRequest(token,'recognition-packages/'+encodeURIComponent(p.id),'POST',{operation,revision});confirming=false;await load();
   notice=slotNotice(slot,operation);
   const event=slotEvent(slot);if(event)window.dispatchEvent(new Event(event));
   if(operation==='remove'&&!p.factory)select('');
  }catch(e){error=e instanceof Error?e.message:'Modification indisponible.';try{await load()}catch{}}finally{busy=false}
 }
</script>
{#if error}<p class="form-error" role="alert">{error}</p>{/if}
{#if notice}<p class="extension-notice" role="status">{notice}</p>{/if}
{#if detail}
 {#if current&&currentSlot}
  <article class="extension-detail"><div class="extension-card-body">
   <h3>{current.name}</h3>
   <span class="extension-tag">{currentSlot.tag} · {current.version} · {current.installed?slotStatus(current,currentSlot,safeMode):'Non installé'}</span>
   <p>{current.factory?'Fourni avec Mosaune':'Module externe · éditeur déclaré : '+current.publisher+' (non vérifié)'}</p>
   {#if currentSlot.unused}<p class="extension-warning" role="note">{currentSlot.unused}</p>{/if}
   {#each currentSlot.details as line}<p>{line}</p>{/each}
   <div class="extension-actions">
    {#if current.installed}
     <button class="secondary" disabled={busy||safeMode&&!current.enabled} onclick={()=>current&&change(current,current.enabled?'disable':'enable')}>{current.enabled?'Désactiver':'Activer'}</button>
     {#if !current.selected}<button class="secondary" disabled={busy||safeMode||!current.enabled} onclick={()=>current&&change(current,'select')}>{currentSlot.selectLabel}</button>{/if}
     {#if current.previousVersion}<button class="secondary" disabled={busy||safeMode} onclick={()=>current&&change(current,'restore')}>Restaurer la version {current.previousVersion}</button>{/if}
     <button class="text-action" disabled={busy} onclick={()=>confirming=true}>Désinstaller</button>
    {:else}<button class="secondary" disabled={busy||safeMode} onclick={()=>current&&change(current,'install')}>Installer la version fournie avec Mosaune</button>{/if}
   </div>
   {#if confirming&&current.installed}<div class="extension-warning"><strong>Désinstaller ce module ?</strong><p>Son programme installé sera retiré. {currentSlot.removeWarning} Vos fichiers et votre collection sont conservés.</p><div class="extension-actions"><button class="secondary" disabled={busy} onclick={()=>current&&change(current,'remove')}>Confirmer la désinstallation</button><button class="text-action" disabled={busy} onclick={()=>confirming=false}>Annuler</button></div></div>{/if}
  </div></article>
 {:else}<p role="status">Chargement du module…</p>{/if}
{:else if tab==='installed'}
 {#each visible as p (p.id)}{@const slot=slotFor(presentations,p.kind)}<ExtensionCard id={'recognition.'+p.id} name={p.name} family={slot.family} description={slot.unused||(p.factory?slot.summary:'Module externe · '+p.publisher+' (éditeur non vérifié)')} status={slot.unused?'Non utilisé':slotStatus(p,slot,safeMode)} enabled={p.enabled&&!safeMode} disabled={busy||safeMode&&!p.enabled} toggle={()=>change(p,p.enabled?'disable':'enable')} open={()=>select(p.id)}/>{/each}
{:else if visible.length}
 <section><h3>Modules fournis avec Mosaune</h3><p>Ces modules sont disponibles ici sans téléchargement. L’installation ne les active pas automatiquement.</p><div class="extension-grid">{#each visible as p (p.id)}{@const slot=slotFor(presentations,p.kind)}<ExtensionCard id={'recognition.'+p.kind} name={slot.name} family={slot.family} description={slot.offer} status="À installer" open={()=>select(p.kind)}/>{/each}</div></section>
{/if}
