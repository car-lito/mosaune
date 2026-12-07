export type ProviderManagement = {
 id:string; name:string; enabled:boolean; available:boolean; activation:boolean;
 packages:boolean; runtimeControl:boolean; configurationOwner?:string; runtime?:Record<string,boolean>;
};
export function providerStatus(p:ProviderManagement):string {
 if(p.runtime?.installed===false)return 'Non installé';
 if(!p.enabled)return 'Désactivé';
 if(p.runtime?.safeMode)return 'Mode de secours';
 if(p.runtime?.enabled===false)return 'Module en pause';
 if(p.runtime?.serviceAccess===false)return 'Accès en ligne retiré';
 // Per-source consent (E3 lot 3): the module works, but a declared source
 // (added or widened by an update, or refused) waits for consent.
 if(p.runtime?.sourceAccess===false)return 'Source en attente d’accord';
 return p.available?'Actif':'Indisponible';
}
// Network access of a module: the module switch (services and operations)
// and, for a package served by the generic adapter, the consent of each
// declared source (E3 lot 3).
export type AccessService={name:string;operations:string[]};
export type AccessSource={id:string;destinations:string[];granted:boolean};
export type ModuleAccess={revision:number;requested:AccessService[];granted:AccessService[];sources?:AccessSource[]};
export const sourceChoiceKey=(id:string)=>'source:'+id;
export function accessChoices(a:ModuleAccess):Record<string,boolean>{
 const choices:Record<string,boolean>={};
 for(const service of a.requested)for(const op of service.operations)choices[service.name+'/'+op]=a.granted.some(s=>s.name===service.name&&s.operations.includes(op));
 for(const source of a.sources??[])choices[sourceChoiceKey(source.id)]=source.granted;
 return choices;
}
// Turning the module switch on while no source is chosen proposes every
// source (checked on screen, saved only by the administrator); any other
// change applies as is.
export function chooseAccess(a:ModuleAccess,choices:Record<string,boolean>,key:string,value:boolean):Record<string,boolean>{
 const next={...choices,[key]:value};
 const sources=a.sources??[];
 if(value&&!key.startsWith('source:')&&sources.length&&!sources.some(s=>choices[sourceChoiceKey(s.id)]))for(const s of sources)next[sourceChoiceKey(s.id)]=true;
 return next;
}
// The request sent when saving access: explicit fields only. Sources are
// listed exactly when the module declares them; without the module switch
// no source is granted.
export function accessPatch(a:ModuleAccess,choices:Record<string,boolean>):{revision:number;granted:AccessService[];sources?:string[]}{
 const granted=a.requested.map(s=>({name:s.name,operations:s.operations.filter(op=>choices[s.name+'/'+op])})).filter(s=>s.operations.length);
 if(!a.sources)return {revision:a.revision,granted};
 return {revision:a.revision,granted,sources:granted.length?a.sources.filter(s=>choices[sourceChoiceKey(s.id)]).map(s=>s.id):[]};
}
// Which settings surface a provider gets. Forms come only from the schema the
// provider declares; no provider name selects a built-in form or guide.
export type ProviderSettingsView={kind:'declared';owner:string}|{kind:'missing'}|{kind:'none'};
export function providerSettingsView(p:{configurationOwner?:string;requiresCredential:boolean}):ProviderSettingsView{
 if(p.configurationOwner)return {kind:'declared',owner:p.configurationOwner};
 return p.requiresCredential?{kind:'missing'}:{kind:'none'};
}
// What an open settings form does when its settings changed elsewhere: its own
// save is already reloaded, unsaved edits are never overwritten silently.
// own: the notice comes from this form's own save (already reloaded). A notice
// from elsewhere (another form, a package installation) while this form is
// busy is deferred until it is idle, never dropped (#21). dirty covers every
// unsaved edit, settings values and access checkboxes alike.
export function outsideSettingsChange(s:{busy:boolean;dirty:boolean;own?:boolean}):'ignore'|'defer'|'warn'|'reload'{
 return s.own?'ignore':s.busy?'defer':s.dirty?'warn':'reload';
}
// Provider forms still mounted elsewhere (Métadonnées, cards) reload their
// schema, services and access after an installation, by repository or import.
export const PROVIDER_SETTINGS_EVENT='mosaune-provider-settings';
export function providerSettingsChanged(){window.dispatchEvent(new Event(PROVIDER_SETTINGS_EVENT));}
// What a reload does when its response arrives. An automatic reload started on
// a clean form, but the administrator may have typed while it was in flight:
// those edits win, and the form only warns. An explicit reload replaces them.
export function arrivingSettings(s:{automatic:boolean;dirty:boolean}):'apply'|'warn'{
 return s.automatic&&s.dirty?'warn':'apply';
}
// A provider's attribution logo, shown only when it is a file served by Mosaune
// itself: an external address is never loaded (same rule as the server).
export function attributionLogo(p:{attributionLogo?:string}):string{
 const path=p.attributionLogo??'';
 return /^\/[a-z0-9][a-z0-9.-]{0,78}\.(svg|png)$/.test(path)&&!path.includes('..')?path:'';
}
export function providerRoute(id:string, action:'state'|'runtime'):string {
 return 'metadata/providers/'+encodeURIComponent(id)+'/'+action;
}
export function providerPackageRoute(id:string, action?:'preview'|'install'|'rollback'):string {
 return 'provider-packages/'+encodeURIComponent(id)+(action?'/'+action:'');
}
// What a verified provider package preview announces. Activation, a previous
// package and network consent are separate facts reported by the server:
// none is inferred from another (#19). activeAfterInstall is absent when the
// server cannot tell; then no state is promised.
export type ProviderPackagePreviewFacts={previousVersion?:string;consentNeeded?:boolean;activeAfterInstall?:boolean;pendingSources?:string[]};
export function providerPackagePreviewText(p:ProviderPackagePreviewFacts):{activation:string;consent:string;restore:string}{
 const update=!!p.previousVersion;
 const activation=p.activeAfterInstall===true?(update?'Le fournisseur est actif et le restera après cette mise à jour.':'Le fournisseur restera actif après l’installation, avec ses choix actuels.')
  :p.activeAfterInstall===false?(update?'Le fournisseur est désactivé et le restera après cette mise à jour. Vous pourrez l’activer depuis sa fiche.':'Le fournisseur sera installé désactivé. Vous pourrez l’activer depuis sa fiche.')
  :(update?'Une mise à jour conserve l’état actif ou désactivé du fournisseur.':'L’état du fournisseur après installation sera indiqué sur sa fiche.');
 // Per-source consent (E3 lot 3): an update that adds or widens sources
 // names them; the module switch and the other sources keep their consent.
 const pending=p.pendingSources??[];
 const consent=!p.consentNeeded?'':pending.length?'Cette mise à jour ajoute ou élargit '+(pending.length>1?'les sources réseau ':'la source réseau ')+pending.map(s=>'« '+s+' »').join(', ')+', pas encore '+(pending.length>1?'autorisées':'autorisée')+'. Après l’installation, '+(pending.length>1?'elles resteront':'elle restera')+' sans accès jusqu’à votre accord dans ses réglages, rubrique « Accès du module » ; les autres sources continuent de fonctionner.':'Ce paquet demande un accès en ligne qui n’est pas encore autorisé. Après l’installation, le fournisseur restera sans consultation en ligne jusqu’à votre accord dans ses réglages, rubrique « Accès du module ».';
 const restore=update?'Si le nouveau module ne démarre pas, la version actuelle reste en place. Après réussite, elle reste disponible pour restauration.':'';
 return {activation,consent,restore};
}
// A provider unknown to the server: its signed package names it (generic adapter).
export const NEW_PROVIDER='';
export function newProviderPackageRoute(action:'preview'|'install'):string {
 return 'provider-package-installs/'+action;
}
