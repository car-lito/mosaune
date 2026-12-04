<script lang="ts">
 import {providerPackageRoute,newProviderPackageRoute,NEW_PROVIDER,type ProviderManagement} from './provider-management';
 export let token:string;export let managers:ProviderManagement[];export let installed:(id:string)=>Promise<void>;
 let providerId=NEW_PROVIDER;
 $: if(providerId!==NEW_PROVIDER&&!managers.some(p=>p.id===providerId)){providerId=NEW_PROVIDER;preview=null;file=null;if(input)input.value='';}
 function changeProvider(){preview=null;file=null;error='';if(input)input.value='';}

 let input:HTMLInputElement;let file:File|null=null;let busy=false;let error='';
 type Preview={package:{manifest:{name:string;description:string;minCore:string;module:{version:string}};checksum:string};provider:string;previousVersion:string;previousChecksum:string;signer:string;services:{label:string;description:string}[];consentNeeded?:boolean};
 let preview:Preview|null=null;
 function route(action:'preview'|'install'){return providerId===NEW_PROVIDER?newProviderPackageRoute(action):providerPackageRoute(providerId,action)}
 async function upload(action:'preview'|'install'){if(!file)throw Error('Choisissez un paquet.');const r=await fetch('/api/v1/'+route(action),{method:'POST',headers:{'Content-Type':'application/zip','X-Mosaune-Token':token,'X-Mosaune-Package-Checksum':preview?.package.checksum??'','X-Mosaune-Previous-Checksum':preview?.previousChecksum??''},body:file});const data=await r.json();if(!r.ok)throw Error(data.error||'Paquet non accepté.');return data;}
 async function inspect(){file=input.files?.[0]??null;preview=null;error='';if(!file)return;if(file.size>9*1024*1024){error='Le paquet doit faire moins de 9 Mio.';file=null;return}busy=true;try{preview=await upload('preview')}catch(e){error=e instanceof Error?e.message:'Vérification impossible.'}finally{busy=false}}
 async function install(){if(busy||!preview)return;busy=true;error='';try{const id=providerId===NEW_PROVIDER?preview.provider:providerId;await upload('install');preview=null;file=null;input.value='';await installed(id)}catch(e){error=e instanceof Error?e.message:'Installation impossible.'}finally{busy=false}}
</script>
<section class="extension-import provider-package-import" aria-busy={busy}>
 <span class="eyebrow">LES FOURNISSEURS</span><h3>Installer un fournisseur</h3>
 <label>Fournisseur<select bind:value={providerId} disabled={busy} onchange={changeProvider}><option value={NEW_PROVIDER}>Nouveau fournisseur</option>{#each managers as manager}<option value={manager.id}>{manager.name}</option>{/each}</select></label><p>{providerId===NEW_PROVIDER?'Le paquet signé indique lui-même son fournisseur. Mosaune vérifie sa signature et son format avant toute installation.':'Le fournisseur sélectionné vérifie la signature et la compatibilité du paquet avant toute installation.'}</p>
 <label class="extension-file">Paquet fournisseur à vérifier<input bind:this={input} type="file" accept=".zip,application/zip" disabled={busy} onchange={inspect}/></label>
 <small>Seuls les formats et signatures reconnus par Mosaune sont acceptés. Un nouveau fournisseur s’installe en pause, sans accès en ligne tant que vous ne l’autorisez pas.</small>
 {#if preview}{@const m=preview.package.manifest}{@const declared=preview.provider}<div class="extension-preview"><span class="extension-tag">Signature et compatibilité vérifiées</span><h3>{m.name} · {preview.previousVersion?preview.previousVersion+' → ':''}{m.module.version}</h3><p>{m.description}</p><dl><dt>Signature reconnue</dt><dd>{preview.signer}</dd><dt>Compatibilité</dt><dd>Mosaune {m.minCore} ou plus</dd><dt>Fournisseur</dt><dd>{managers.find(p=>p.id===(providerId||declared))?.name??declared}</dd><dt>Empreinte</dt><dd class="extension-hash">{preview.package.checksum}</dd></dl>
 {#each preview.services as service}<strong>{service.label}</strong><p>{service.description}</p>{/each}
 {#if preview.previousVersion&&preview.consentNeeded}<p class="extension-warning" role="note">Cette version demande un accès en ligne qui n’est pas encore autorisé. Après l’installation, le fournisseur restera sans consultation en ligne jusqu’à votre accord dans ses réglages, rubrique « Accès du module ».</p>{/if}
 <p>{preview.previousVersion?'Si le nouveau module ne démarre pas, la version actuelle reste en place. Après réussite, elle reste disponible pour restauration. Une mise à jour conserve l’état actif ou désactivé du module.':'Le paquet sera installé désactivé. Vous pourrez ensuite l’activer depuis sa carte fournisseur.'}</p>
 <div class="extension-actions"><button class="primary" disabled={busy} onclick={install}>{busy?'Vérification du module…':preview.previousVersion?'Installer cette mise à jour':'Installer ce fournisseur'}</button><button class="text-action" disabled={busy} onclick={()=>{preview=null;file=null;input.value=''}}>Annuler</button></div></div>{/if}
 {#if error}<p class="form-error" role="alert">{error}</p>{/if}
</section>
