<script lang="ts">
 import {slotEvent,unknownSlot,type Slot} from './extension-slots';
 export let token:string;
 export let installed:()=>void;
 let file:File|undefined;
 let bytes:ArrayBuffer|undefined;
 let preview:any=null;
 let busy=false;
 let error='';
 let notice='';
 // The access summary comes from the host's description of the target slot.
 $: slot=preview?(preview.presentation as Slot|undefined)??unknownSlot:unknownSlot;
 async function upload(path:string,headers:Record<string,string>={}) {
  const response=await fetch('/api/v1/recognition-packages/'+path,{method:'POST',headers:{'Content-Type':'application/zip','X-Mosaune-Token':token,...headers},body:bytes});
  const data=await response.json();if(!response.ok)throw Error(data.error||'Import indisponible.');return data;
 }
 async function inspect(event:Event) {
  const input=event.target as HTMLInputElement;file=input.files?.[0];input.value='';preview=null;bytes=undefined;error='';notice='';if(!file)return;
  busy=true;
  try{if(file.size>9*1024*1024)throw Error('Le fichier dépasse 9 Mio.');bytes=await file.arrayBuffer();preview=await upload('preview');}
  catch(e){error=e instanceof Error?e.message:'Fichier illisible.';}finally{busy=false;}
 }
 async function install() {
  if(!preview||busy)return;busy=true;error='';
  try{await upload('import',{'X-Mosaune-Package-Checksum':preview.package.checksum,'X-Mosaune-Registry-Revision':String(preview.revision)});notice='Paquet installé. Retrouvez sa carte sur le serveur pour l’activer et le choisir depuis sa fiche.';const event=slotEvent(slot);if(event)window.dispatchEvent(new Event(event));preview=null;bytes=undefined;installed();}
  catch(e){error=e instanceof Error?e.message:'Installation indisponible.';preview=null;bytes=undefined;}finally{busy=false;}
 }
</script>
<section class="extension-import">
 <h3>Importer un module d’analyse</h3>
 <p>Installez une présentation de fiche, un module de catalogue, un reconnaisseur de noms ou un lecteur des informations intégrées aux fichiers musicaux.</p>
 <label class="extension-file">Paquet à vérifier<input type="file" accept=".zip,application/zip" disabled={busy} onchange={inspect}/></label>
 <p>Import local : l’identité de l’éditeur n’est pas vérifiée. Les accès nécessaires sont affichés après vérification, avant votre confirmation.</p>
 {#if error}<p class="form-error" role="alert">{error} Sélectionnez de nouveau le fichier pour refaire la vérification.</p>{/if}
 {#if notice}<p class="extension-notice" role="status">{notice}</p>{/if}
 {#if busy}<p role="status">Vérification en cours…</p>{/if}
 {#if preview}
  <article class="extension-detail"><div class="extension-card-body">
   <h4>{preview.package.manifest.name} · {preview.package.manifest.module.version}</h4>
   <p>{preview.package.manifest.description}</p>
   <p>Éditeur déclaré : {preview.package.manifest.publisher} · Source locale non vérifiée</p>
   <p>{slot.access}</p>
   <p>{slot.name} · Mosaune {preview.package.manifest.minCore} minimum</p>
   <p>Une nouvelle installation est désactivée. Une mise à jour conserve votre activation et votre choix ; la version précédente reste restaurable.</p>
   <button class="primary" disabled={busy} onclick={install}>Confirmer l’installation de ce fichier</button>
  </div></article>
 {/if}
</section>
